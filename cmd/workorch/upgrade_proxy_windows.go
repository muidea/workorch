//go:build windows

package main

import (
	"context"
	"net/http"
	"net/url"
	"syscall"
	"unsafe"

	"golang.org/x/net/http/httpproxy"
)

const (
	winHTTPAccessTypeNoProxy    = 1
	winHTTPAccessTypeNamedProxy = 3

	winHTTPAutoProxyAutoDetect = 0x00000001
	winHTTPAutoProxyConfigURL  = 0x00000002

	winHTTPAutoDetectTypeDHCP = 0x00000001
	winHTTPAutoDetectTypeDNSA = 0x00000002
)

var (
	winhttpDLL                             = syscall.NewLazyDLL("winhttp.dll")
	procWinHTTPGetIEProxyConfigCurrentUser = winhttpDLL.NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	procWinHTTPOpen                        = winhttpDLL.NewProc("WinHttpOpen")
	procWinHTTPSetTimeouts                 = winhttpDLL.NewProc("WinHttpSetTimeouts")
	procWinHTTPGetProxyForURL              = winhttpDLL.NewProc("WinHttpGetProxyForUrl")
	procWinHTTPCloseHandle                 = winhttpDLL.NewProc("WinHttpCloseHandle")
	kernel32DLL                            = syscall.NewLazyDLL("kernel32.dll")
	procGlobalFree                         = kernel32DLL.NewProc("GlobalFree")
)

type winHTTPCurrentUserIEProxyConfig struct {
	AutoDetect    int32
	AutoConfigURL *uint16
	Proxy         *uint16
	ProxyBypass   *uint16
}

type winHTTPAutoProxyOptions struct {
	Flags                 uint32
	AutoDetectFlags       uint32
	AutoConfigURL         *uint16
	ReservedPtr           uintptr
	Reserved              uint32
	AutoLogonIfChallenged int32
}

type winHTTPProxyInfo struct {
	AccessType  uint32
	Proxy       *uint16
	ProxyBypass *uint16
}

func globalFree(p *uint16) {
	if p != nil && procGlobalFree.Find() == nil {
		_, _, _ = procGlobalFree.Call(uintptr(unsafe.Pointer(p)))
	}
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	const maxLen = 8192
	slice := unsafe.Slice(p, maxLen)
	n := 0
	for n < maxLen && slice[n] != 0 {
		n++
	}
	return syscall.UTF16ToString(slice[:n])
}

func detectWindowsProxyFunc(ctx context.Context, envNo string) func(*http.Request) (*url.URL, error) {
	fallbackReg := func() func(*http.Request) (*url.URL, error) {
		regCfg := detectWindowsProxy(ctx)
		if regCfg == nil {
			return nil
		}
		regCfg.NoProxy = mergeNoProxy(regCfg.NoProxy, envNo)
		proxyFn := regCfg.ProxyFunc()
		return func(req *http.Request) (*url.URL, error) {
			if req == nil || req.URL == nil {
				return nil, nil
			}
			return proxyFn(req.URL)
		}
	}
	if procWinHTTPGetIEProxyConfigCurrentUser.Find() != nil {
		return fallbackReg()
	}
	var ieCfg winHTTPCurrentUserIEProxyConfig
	r1, _, _ := procWinHTTPGetIEProxyConfigCurrentUser.Call(uintptr(unsafe.Pointer(&ieCfg)))
	if r1 == 0 {
		return fallbackReg()
	}

	autoDetect := ieCfg.AutoDetect != 0
	autoConfigURL := utf16PtrToString(ieCfg.AutoConfigURL)
	staticProxy := utf16PtrToString(ieCfg.Proxy)
	staticBypass := utf16PtrToString(ieCfg.ProxyBypass)
	globalFree(ieCfg.AutoConfigURL)
	globalFree(ieCfg.Proxy)
	globalFree(ieCfg.ProxyBypass)

	var staticCfg *httpproxy.Config
	if staticProxy != "" {
		if c := parseWindowsProxyList(staticProxy, staticBypass); c != nil {
			c.NoProxy = mergeNoProxy(c.NoProxy, envNo)
			staticCfg = c
		}
	}

	if autoConfigURL != "" || autoDetect {
		var staticFn func(*url.URL) (*url.URL, error)
		if staticCfg != nil {
			staticFn = staticCfg.ProxyFunc()
		}
		return func(req *http.Request) (*url.URL, error) {
			if req == nil || req.URL == nil {
				return nil, nil
			}
			if isLoopbackURL(req.URL) {
				return nil, nil
			}
			if envNo != "" && isBypassedByNoProxy(req.URL, envNo) {
				return nil, nil
			}
			accessType, proxyStr, bypassStr, ok := resolveWinHTTPPAC(req.URL.String(), autoConfigURL, autoDetect)
			if ok {
				switch accessType {
				case winHTTPAccessTypeNoProxy:
					return nil, nil
				case winHTTPAccessTypeNamedProxy:
					return selectWindowsProxyForURL(req.URL, proxyStr, bypassStr, envNo)
				}
			}
			if staticFn != nil {
				return staticFn(req.URL)
			}
			return nil, nil
		}
	}

	if staticCfg != nil {
		proxyFn := staticCfg.ProxyFunc()
		return func(req *http.Request) (*url.URL, error) {
			if req == nil || req.URL == nil {
				return nil, nil
			}
			return proxyFn(req.URL)
		}
	}
	return nil
}

func resolveWinHTTPPAC(targetURL, autoConfigURL string, autoDetect bool) (accessType uint32, proxyStr, bypassStr string, ok bool) {
	if procWinHTTPOpen.Find() != nil || procWinHTTPGetProxyForURL.Find() != nil || procWinHTTPCloseHandle.Find() != nil {
		return 0, "", "", false
	}
	ua, err := syscall.UTF16PtrFromString("workorch")
	if err != nil {
		return 0, "", "", false
	}
	session, _, _ := procWinHTTPOpen.Call(
		uintptr(unsafe.Pointer(ua)),
		winHTTPAccessTypeNoProxy,
		0,
		0,
		0,
	)
	if session == 0 {
		return 0, "", "", false
	}
	defer procWinHTTPCloseHandle.Call(session)
	if procWinHTTPSetTimeouts.Find() == nil {
		// Cap resolve/connect/send/receive timeouts to 2s so dead WPAD never stalls upgrade.
		_, _, _ = procWinHTTPSetTimeouts.Call(session, 2000, 2000, 2000, 2000)
	}

	targetPtr, err := syscall.UTF16PtrFromString(targetURL)
	if err != nil {
		return 0, "", "", false
	}

	tryOptions := func(opts *winHTTPAutoProxyOptions) (uint32, string, string, bool) {
		var info winHTTPProxyInfo
		r1, _, _ := procWinHTTPGetProxyForURL.Call(
			session,
			uintptr(unsafe.Pointer(targetPtr)),
			uintptr(unsafe.Pointer(opts)),
			uintptr(unsafe.Pointer(&info)),
		)
		if r1 == 0 {
			globalFree(info.Proxy)
			globalFree(info.ProxyBypass)
			return 0, "", "", false
		}
		p := utf16PtrToString(info.Proxy)
		b := utf16PtrToString(info.ProxyBypass)
		globalFree(info.Proxy)
		globalFree(info.ProxyBypass)
		return info.AccessType, p, b, true
	}

	if autoConfigURL != "" {
		pacPtr, perr := syscall.UTF16PtrFromString(autoConfigURL)
		if perr == nil {
			opts := winHTTPAutoProxyOptions{
				Flags:                 winHTTPAutoProxyConfigURL,
				AutoConfigURL:         pacPtr,
				AutoLogonIfChallenged: 1,
			}
			if at, p, b, hit := tryOptions(&opts); hit {
				return at, p, b, true
			}
		}
	}
	if autoDetect {
		opts := winHTTPAutoProxyOptions{
			Flags:                 winHTTPAutoProxyAutoDetect,
			AutoDetectFlags:       winHTTPAutoDetectTypeDHCP | winHTTPAutoDetectTypeDNSA,
			AutoLogonIfChallenged: 1,
		}
		if at, p, b, hit := tryOptions(&opts); hit {
			return at, p, b, true
		}
	}
	return 0, "", "", false
}
