//go:build windows

package netproxy

import (
	"context"
	"net/url"
	"strconv"
	"sync"
	"syscall"
	"time"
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

	winRegCacheMu        sync.Mutex
	winRegCacheCfg       *httpproxy.Config
	winRegCacheExpiresAt time.Time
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

func getCachedWindowsRegProxy(ctx context.Context) *httpproxy.Config {
	winRegCacheMu.Lock()
	if time.Now().Before(winRegCacheExpiresAt) {
		cfg := winRegCacheCfg
		winRegCacheMu.Unlock()
		return cfg
	}
	winRegCacheMu.Unlock()

	if ctx != nil && ctx.Err() != nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	probeCtx, cancel := context.WithTimeout(ctx, proxyProbeTimeout)
	cfg := detectWindowsProxy(probeCtx)
	probeErr := probeCtx.Err()
	cancel()

	if ctx.Err() == nil && probeErr == nil {
		winRegCacheMu.Lock()
		winRegCacheCfg = cfg
		winRegCacheExpiresAt = time.Now().Add(osProxyCacheTTL)
		winRegCacheMu.Unlock()
	}
	return cfg
}

func detectWindowsProxyForRequest(ctx context.Context, target *url.URL, envNo string) (*url.URL, string, error) {
	if target == nil {
		return nil, "direct", nil
	}
	fallbackReg := func() (*url.URL, string, error) {
		regCfg := getCachedWindowsRegProxy(ctx)
		if regCfg == nil {
			return nil, "direct", nil
		}
		copied := *regCfg
		copied.NoProxy = mergeNoProxy(copied.NoProxy, envNo)
		u, err := copied.ProxyFunc()(target)
		return u, "windows-registry", err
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
		cacheKey := pacTargetKey(target) + "|" + autoConfigURL + "|" + strconv.FormatBool(autoDetect)
		ent, hit := pacCache.get(cacheKey)
		if !hit {
			at, p, b, ok := resolveWinHTTPPAC(sanitizeURLForPAC(target), autoConfigURL, autoDetect)
			ent = pacCacheEntry{
				accessType: at,
				proxyStr:   p,
				bypassStr:  b,
				ok:         ok,
			}
			pacCache.set(cacheKey, ent)
		}
		if ent.ok {
			switch ent.accessType {
			case winHTTPAccessTypeNoProxy:
				return nil, "windows-pac", nil
			case winHTTPAccessTypeNamedProxy:
				u, err := selectWindowsProxyForURL(target, ent.proxyStr, ent.bypassStr, envNo)
				return u, "windows-pac", err
			}
		}
		if staticCfg != nil {
			u, err := staticCfg.ProxyFunc()(target)
			return u, "windows-static", err
		}
		return nil, "direct", nil
	}

	if staticCfg != nil {
		u, err := staticCfg.ProxyFunc()(target)
		return u, "windows-static", err
	}
	return nil, "direct", nil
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
		if autoConfigURL != "" {
			// Allow slightly longer resolve/receive timeouts for explicit PAC scripts that call dnsResolve.
			_, _, _ = procWinHTTPSetTimeouts.Call(session, 5000, 3000, 3000, 5000)
		} else {
			// Keep WPAD-only probing capped at 2s so dead auto-discovery never stalls requests.
			_, _, _ = procWinHTTPSetTimeouts.Call(session, 2000, 2000, 2000, 2000)
		}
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
