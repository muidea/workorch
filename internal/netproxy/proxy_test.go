package netproxy

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/http/httpproxy"
)

func clearProxyEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	resetCachesForTest()
}

func TestProxyParsers(t *testing.T) {
	// Real-world GNOME output where mode='manual' and deprecated http.enabled=false.
	gnomeOut := `
org.gnome.system.proxy autoconfig-url ''
org.gnome.system.proxy ignore-hosts ['localhost', '127.0.0.0/8', '::1', 'intranet.example.test', '192.168.0.0/16']
org.gnome.system.proxy mode 'manual'
org.gnome.system.proxy use-same-proxy true
org.gnome.system.proxy.http enabled false
org.gnome.system.proxy.http host '127.0.0.1'
org.gnome.system.proxy.http port 10809
org.gnome.system.proxy.http use-authentication false
org.gnome.system.proxy.https host '127.0.0.1'
org.gnome.system.proxy.https port 10809
org.gnome.system.proxy.socks host '127.0.0.1'
org.gnome.system.proxy.socks port 10808
`
	gCfg := parseGNOMEProxyOutput(gnomeOut)
	if gCfg == nil || gCfg.Source != "gnome" || gCfg.Manual == nil ||
		gCfg.Manual.HTTPProxy != "http://127.0.0.1:10809" || gCfg.Manual.HTTPSProxy != "http://127.0.0.1:10809" {
		t.Fatalf("unexpected GNOME proxy config: %+v", gCfg)
	}
	if !strings.Contains(gCfg.NoProxy, "intranet.example.test") || !strings.Contains(gCfg.NoProxy, "192.168.0.0/16") {
		t.Fatalf("expected ignore-hosts preserved in NoProxy, got %q", gCfg.NoProxy)
	}
	fn := gCfg.Manual.ProxyFunc()
	for _, bypass := range []string{"https://intranet.example.test/v1", "http://192.168.1.10:8080/api"} {
		u, _ := url.Parse(bypass)
		if p, err := fn(u); err != nil || p != nil {
			t.Fatalf("expected %s bypassed by GNOME ignore-hosts, got p=%v err=%v", bypass, p, err)
		}
	}

	// GNOME with use-same-proxy + auth overrides stale https settings.
	gnomeAuth := `
org.gnome.system.proxy mode 'manual'
org.gnome.system.proxy use-same-proxy true
org.gnome.system.proxy.http host 'proxy.corp'
org.gnome.system.proxy.http port 8080
org.gnome.system.proxy.http use-authentication true
org.gnome.system.proxy.http authentication-user 'alice'
org.gnome.system.proxy.http authentication-password 'secret'
org.gnome.system.proxy.https host 'stale.corp'
org.gnome.system.proxy.https port 9999
`
	gaCfg := parseGNOMEProxyOutput(gnomeAuth)
	if gaCfg == nil || gaCfg.Manual == nil || gaCfg.Manual.HTTPProxy != "http://alice:secret@proxy.corp:8080" || gaCfg.Manual.HTTPSProxy != gaCfg.Manual.HTTPProxy {
		t.Fatalf("unexpected GNOME auth proxy config: %+v", gaCfg)
	}

	// GNOME SOCKS-only fallback.
	gnomeSocks := `
org.gnome.system.proxy mode 'manual'
org.gnome.system.proxy.http host ''
org.gnome.system.proxy.http port 0
org.gnome.system.proxy.https host ''
org.gnome.system.proxy.https port 0
org.gnome.system.proxy.socks host '127.0.0.1'
org.gnome.system.proxy.socks port 10808
`
	gsCfg := parseGNOMEProxyOutput(gnomeSocks)
	if gsCfg == nil || gsCfg.Manual == nil || gsCfg.Manual.HTTPProxy != "socks5://127.0.0.1:10808" || gsCfg.Manual.HTTPSProxy != "socks5://127.0.0.1:10808" {
		t.Fatalf("unexpected GNOME socks fallback config: %+v", gsCfg)
	}

	// GNOME PAC mode ('auto').
	gnomePAC := `
org.gnome.system.proxy mode 'auto'
org.gnome.system.proxy autoconfig-url 'http://pac.corp.local/proxy.pac'
org.gnome.system.proxy ignore-hosts ['localhost', '*.internal']
`
	gpCfg := parseGNOMEProxyOutput(gnomePAC)
	if gpCfg == nil || gpCfg.Source != "gnome-pac" || gpCfg.AutoConfigURL != "http://pac.corp.local/proxy.pac" || !strings.Contains(gpCfg.NoProxy, "*.internal") {
		t.Fatalf("unexpected GNOME PAC config: %+v", gpCfg)
	}

	// Scheme-prefixed host with explicit port preserves port.
	if got := buildProxyURL("http", "http://127.0.0.1", 7890, "", ""); got != "http://127.0.0.1:7890" {
		t.Fatalf("expected scheme-prefixed host to keep port, got %q", got)
	}

	// KDE kioslaverc manual and PAC modes.
	kdeCfg := parseKDEProxyConfig("[Proxy Settings]\nProxyType=1\nhttpProxy=http://127.0.0.1 7890\nhttpsProxy=127.0.0.1 7890\nNoProxyFor=localhost,corp.local\n")
	if kdeCfg == nil || kdeCfg.Source != "kde" || kdeCfg.Manual == nil ||
		kdeCfg.Manual.HTTPProxy != "http://127.0.0.1:7890" || kdeCfg.Manual.HTTPSProxy != "http://127.0.0.1:7890" || !strings.Contains(kdeCfg.NoProxy, "corp.local") {
		t.Fatalf("unexpected KDE manual proxy config: %+v", kdeCfg)
	}
	kdePAC := parseKDEProxyConfig("[Proxy Settings]\nProxyType=2\nProxy Config Script=http://pac.kde.local/wpad.dat\nNoProxyFor=internal.local\n")
	if kdePAC == nil || kdePAC.Source != "kde-pac" || kdePAC.AutoConfigURL != "http://pac.kde.local/wpad.dat" || !strings.Contains(kdePAC.NoProxy, "internal.local") {
		t.Fatalf("unexpected KDE PAC proxy config: %+v", kdePAC)
	}

	// macOS scutil --proxy manual and PAC modes.
	darwinOut := `
<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 169.254/16
  }
  HTTPEnable : 1
  HTTPPort : 6152
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 6152
  HTTPSProxy : 127.0.0.1
  ProxyAutoConfigEnable : 1
  ProxyAutoConfigURLString : http://pac.mac.local/proxy.pac
}
`
	dCfg := parseDarwinScutilProxy(darwinOut)
	if dCfg == nil || dCfg.Manual == nil || dCfg.Manual.HTTPProxy != "http://127.0.0.1:6152" ||
		dCfg.AutoConfigURL != "http://pac.mac.local/proxy.pac" || !strings.Contains(dCfg.NoProxy, "*.local") {
		t.Fatalf("unexpected Darwin proxy config: %+v", dCfg)
	}

	// Windows Registry single host:port and per-protocol syntax with <local>.
	winSingle := `
HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Internet Settings
    ProxyEnable    REG_DWORD    0x1
    ProxyServer    REG_SZ       127.0.0.1:7890
    ProxyOverride  REG_SZ       *.corp;<local>
`
	wsCfg := parseWindowsRegProxy(winSingle)
	if wsCfg == nil || wsCfg.HTTPProxy != "http://127.0.0.1:7890" || wsCfg.HTTPSProxy != "http://127.0.0.1:7890" ||
		!strings.Contains(wsCfg.NoProxy, "localhost") || !strings.Contains(wsCfg.NoProxy, "*.corp") {
		t.Fatalf("unexpected Windows single proxy config: %+v", wsCfg)
	}
	winMulti := `
HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Internet Settings
    ProxyEnable    REG_DWORD    0x1
    ProxyServer    REG_SZ       http=127.0.0.1:8080;https=127.0.0.1:8443;socks=127.0.0.1:1080
`
	wmCfg := parseWindowsRegProxy(winMulti)
	if wmCfg == nil || wmCfg.HTTPProxy != "http://127.0.0.1:8080" || wmCfg.HTTPSProxy != "http://127.0.0.1:8443" {
		t.Fatalf("unexpected Windows multi proxy config: %+v", wmCfg)
	}
}

func TestProxyEnvPrecedenceAllProxyAndSocksNormalization(t *testing.T) {
	clearProxyEnv(t)
	proxyFn := ProxyFunc()

	t.Setenv("ALL_PROXY", "socks://127.0.0.1:10808")
	t.Setenv("NO_PROXY", "internal.test,127.0.0.1")

	extReq, _ := http.NewRequest(http.MethodGet, "https://api.openai.com/v1/responses", nil)
	if u, err := proxyFn(extReq); err != nil || u == nil || u.String() != "socks5://127.0.0.1:10808" {
		t.Fatalf("expected socks:// normalized to socks5:// via ALL_PROXY, got u=%v err=%v", u, err)
	}

	bypassReq, _ := http.NewRequest(http.MethodGet, "https://internal.test/health", nil)
	if u, err := proxyFn(bypassReq); err != nil || u != nil {
		t.Fatalf("expected NO_PROXY bypass for internal.test, got u=%v err=%v", u, err)
	}

	// Dynamic switch on same ProxyFunc: HTTPS_PROXY overrides ALL_PROXY, socks5h:// preserved.
	t.Setenv("HTTPS_PROXY", "socks5h://127.0.0.1:10809")
	if u, err := proxyFn(extReq); err != nil || u == nil || u.String() != "socks5h://127.0.0.1:10809" {
		t.Fatalf("expected socks5h:// HTTPS_PROXY override, got u=%v err=%v", u, err)
	}

	// Loopback URLs always short-circuit even with HTTP_PROXY set.
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:10809")
	for _, raw := range []string{"http://127.0.0.1:11434/v1", "http://localhost:8080/a", "http://[::1]:8080/a"} {
		r, _ := http.NewRequest(http.MethodGet, raw, nil)
		if u, err := proxyFn(r); err != nil || u != nil {
			t.Fatalf("expected loopback %s bypassed, got u=%v err=%v", raw, u, err)
		}
	}
}

func TestWindowsPACProxyListParsing(t *testing.T) {
	c1 := parseWindowsProxyList("PROXY 127.0.0.1:7890; PROXY 127.0.0.1:7891; DIRECT", "<local>;*.corp")
	if c1 == nil || c1.HTTPProxy != "http://127.0.0.1:7890" || c1.HTTPSProxy != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected PAC multi-entry config: %+v", c1)
	}
	c2 := parseWindowsProxyList("127.0.0.1:7890;127.0.0.1:7891", "")
	if c2 == nil || c2.HTTPProxy != "http://127.0.0.1:7890" || c2.HTTPSProxy != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected plain multi-entry config: %+v", c2)
	}
	if c3 := parseWindowsProxyList("DIRECT; PROXY 127.0.0.1:7890", ""); c3 != nil {
		t.Fatalf("expected nil config for leading DIRECT, got %+v", c3)
	}
	c4 := parseWindowsProxyList("SOCKS 127.0.0.1:1080", "")
	if c4 == nil || c4.HTTPProxy != "socks5://127.0.0.1:1080" || c4.HTTPSProxy != "socks5://127.0.0.1:1080" {
		t.Fatalf("unexpected SOCKS PAC config: %+v", c4)
	}
	c5 := parseWindowsProxyList("HTTPS proxy.corp:8443", "")
	if c5 == nil || c5.HTTPSProxy != "https://proxy.corp:8443" {
		t.Fatalf("unexpected HTTPS PAC config: %+v", c5)
	}
	c6 := parseWindowsProxyList("http=127.0.0.1:8080;https=127.0.0.1:8443", "")
	if c6 == nil || c6.HTTPProxy != "http://127.0.0.1:8080" || c6.HTTPSProxy != "http://127.0.0.1:8443" {
		t.Fatalf("unexpected protocol-keyed config: %+v", c6)
	}
	c7 := parseWindowsProxyList("127.0.0.1:7890 127.0.0.1:7891", "")
	if c7 == nil || c7.HTTPProxy != "http://127.0.0.1:7890" || c7.HTTPSProxy != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected space-separated proxy config: %+v", c7)
	}
	c8 := parseWindowsProxyList("HTTP 127.0.0.1:7890; SOCKS5 127.0.0.1:1080", "")
	if c8 == nil || c8.HTTPProxy != "http://127.0.0.1:7890" || c8.HTTPSProxy != "socks5://127.0.0.1:1080" {
		t.Fatalf("unexpected partial HTTP+SOCKS fallback config: %+v", c8)
	}

	ghURL, _ := url.Parse("https://api.github.com/repos/muidea/workorch/releases/latest")
	if u, err := selectWindowsProxyForURL(ghURL, "PROXY 127.0.0.1:7890; DIRECT", "<local>;*.corp", "envbypass.test"); err != nil || u == nil || u.String() != "http://127.0.0.1:7890" {
		t.Fatalf("expected github routed via PAC proxy, got u=%v err=%v", u, err)
	}
	corpURL, _ := url.Parse("https://git.corp/release")
	if u, err := selectWindowsProxyForURL(corpURL, "PROXY 127.0.0.1:7890; DIRECT", "<local>;*.corp", ""); err != nil || u != nil {
		t.Fatalf("expected *.corp bypassed, got u=%v err=%v", u, err)
	}
	envBypassURL, _ := url.Parse("https://envbypass.test/x")
	if u, err := selectWindowsProxyForURL(envBypassURL, "PROXY 127.0.0.1:7890", "", "envbypass.test"); err != nil || u != nil {
		t.Fatalf("expected env NO_PROXY bypassed, got u=%v err=%v", u, err)
	}
}

func TestPACCacheInvalidationOnConfigSwitch(t *testing.T) {
	c := newPACCache(10*time.Second, 2)
	target, _ := url.Parse("http://api.example.invalid/v1/responses")
	k1 := pacTargetKey(target) + "|http://pac1/a.pac|false"
	k2 := pacTargetKey(target) + "|http://pac2/b.pac|false"
	k3 := pacTargetKey(target) + "|http://pac3/c.pac|false"

	c.set(k1, pacCacheEntry{proxyStr: "PROXY 127.0.0.1:7890", ok: true})
	if ent, ok := c.get(k1); !ok || ent.proxyStr != "PROXY 127.0.0.1:7890" {
		t.Fatalf("expected cache hit for k1, got ok=%v ent=%+v", ok, ent)
	}
	if _, ok := c.get(k2); ok {
		t.Fatal("expected cache miss when PAC URL changed to k2")
	}
	c.set(k2, pacCacheEntry{proxyStr: "PROXY 127.0.0.1:7891", ok: true})
	// Adding k3 exceeds maxEntries=2 and evicts previous entries cleanly.
	c.set(k3, pacCacheEntry{proxyStr: "PROXY 127.0.0.1:7892", ok: true})
	if _, ok := c.get(k1); ok {
		t.Fatal("expected bounded eviction to drop k1")
	}
	if ent, ok := c.get(k3); !ok || ent.proxyStr != "PROXY 127.0.0.1:7892" {
		t.Fatalf("expected k3 retained, got ok=%v ent=%+v", ok, ent)
	}
}

func TestWindowsPACHookRoutesUnresolvableHostThroughProxy(t *testing.T) {
	clearProxyEnv(t)
	var sawURI atomic.Value
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawURI.Store(r.RequestURI)
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "pac-ok")
	}))
	defer proxySrv.Close()
	pu, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatal(err)
	}

	orig := windowsProxyResolver
	windowsProxyResolver = func(_ context.Context, target *url.URL, _ string) (*url.URL, string, error) {
		if target.Hostname() == "api.example.invalid" {
			return pu, "windows-pac", nil
		}
		return nil, "windows-pac", nil
	}
	t.Cleanup(func() { windowsProxyResolver = orig })

	desc, warn := Describe(context.Background(), "http://api.example.invalid/v1/responses")
	if warn || !strings.Contains(desc, "source=windows-pac") || !strings.Contains(desc, pu.Host) {
		t.Fatalf("unexpected Describe output: desc=%q warn=%v", desc, warn)
	}

	client := NewHTTPClient(5 * time.Second)
	resp, err := client.Post("http://api.example.invalid/v1/responses", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("expected unresolvable host routed via Windows PAC hook, got err=%v", err)
	}
	_ = resp.Body.Close()
	if got, _ := sawURI.Load().(string); !strings.Contains(got, "http://api.example.invalid/v1/responses") {
		t.Fatalf("expected proxy to receive full target URI, got %q", got)
	}
}

func TestLinuxPACResolutionAndDoctorWarning(t *testing.T) {
	clearProxyEnv(t)

	if got := parseLibProxyOutput("direct://\n"); got != "" {
		t.Fatalf("expected empty proxy for direct://, got %q", got)
	}
	if got := parseLibProxyOutput("socks://127.0.0.1:10808\n"); got != "socks5://127.0.0.1:10808" {
		t.Fatalf("expected socks:// normalized to socks5://, got %q", got)
	}
	if got := parseLibProxyOutput("http://127.0.0.1:7890 direct://\n"); got != "http://127.0.0.1:7890" {
		t.Fatalf("expected first URL from space-separated libproxy output, got %q", got)
	}
	if got := parseLibProxyOutput("direct:// http://127.0.0.1:7890\n"); got != "" {
		t.Fatalf("expected leading direct:// to return empty, got %q", got)
	}
	if got := parseLibProxyOutput("http://127.0.0.1:7890\n"); got != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected http libproxy output: %q", got)
	}

	var sawURI atomic.Value
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawURI.Store(r.RequestURI)
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "linux-pac-ok")
	}))
	defer proxySrv.Close()

	origDet, origLook, origRun := osProxyDetector, lookPathProxyFn, runLibProxyFn
	t.Cleanup(func() {
		osProxyDetector = origDet
		lookPathProxyFn = origLook
		runLibProxyFn = origRun
		resetCachesForTest()
	})
	osProxyDetector = func(context.Context) *osProxyConfig {
		return &osProxyConfig{
			Source:        "gnome-pac",
			AutoConfigURL: "http://alice:pacsecret@pac.corp.local/proxy.pac",
			NoProxy:       "corp.internal",
		}
	}

	// 1. Missing libproxy helper produces warning with redacted PAC URL.
	lookPathProxyFn = func() string { return "" }
	resetCachesForTest()
	desc, warn := Describe(context.Background(), "http://api.example.invalid/v1/responses")
	if !warn || !strings.Contains(desc, "libproxy-tools") || strings.Contains(desc, "pacsecret") {
		t.Fatalf("expected warning with redacted PAC URL, got desc=%q warn=%v", desc, warn)
	}

	// 2. With libproxy helper available, routes unresolvable host via PAC proxy and bypasses ignore-hosts.
	lookPathProxyFn = func() string { return "/usr/bin/proxy" }
	runLibProxyFn = func(_ context.Context, _, targetURL string) (string, error) {
		if strings.Contains(targetURL, "api.example.invalid") {
			return proxySrv.URL + "\n", nil
		}
		return "direct://\n", nil
	}
	resetCachesForTest()

	bypassReq, _ := http.NewRequest(http.MethodGet, "https://corp.internal/api", nil)
	if u, err := ProxyFunc()(bypassReq); err != nil || u != nil {
		t.Fatalf("expected corp.internal bypassed by GNOME ignore-hosts, got u=%v err=%v", u, err)
	}

	client := NewHTTPClient(5 * time.Second)
	resp, err := client.Post("http://api.example.invalid/v1/responses", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("expected Linux PAC routing to succeed, got %v", err)
	}
	_ = resp.Body.Close()
	if got, _ := sawURI.Load().(string); !strings.Contains(got, "http://api.example.invalid/v1/responses") {
		t.Fatalf("expected proxy to receive full target URI, got %q", got)
	}
}

func TestDescribeRedactsProxyCredentials(t *testing.T) {
	clearProxyEnv(t)
	t.Setenv("HTTPS_PROXY", "http://alice:supersecret@proxy.corp:8080")
	desc, warn := Describe(context.Background(), "https://api.openai.com/v1")
	if warn {
		t.Fatalf("unexpected warning: %q", desc)
	}
	if strings.Contains(desc, "supersecret") {
		t.Fatalf("Describe leaked proxy password: %q", desc)
	}
	if !strings.Contains(desc, "source=env") || !strings.Contains(desc, "proxy.corp:8080") {
		t.Fatalf("unexpected Describe output: %q", desc)
	}
}

func TestCancelledContextDoesNotPoisonOSProxyCache(t *testing.T) {
	clearProxyEnv(t)
	origDet := osProxyDetector
	t.Cleanup(func() {
		osProxyDetector = origDet
		resetCachesForTest()
	})

	var calls atomic.Int32
	goodCfg := &osProxyConfig{
		Source: "gnome",
		Manual: &httpproxy.Config{
			HTTPProxy:  "http://127.0.0.1:7890",
			HTTPSProxy: "http://127.0.0.1:7890",
		},
	}
	osProxyDetector = func(context.Context) *osProxyConfig {
		calls.Add(1)
		return goodCfg
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	// Cold cache + already-cancelled ctx must not probe or poison cache.
	if cfg := getCachedOSProxyConfig(canceledCtx); cfg != nil {
		t.Fatalf("expected nil on cold cache with cancelled ctx, got %+v", cfg)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected detector not called for already-cancelled ctx, got %d calls", calls.Load())
	}

	// Follow-up healthy request probes and populates the cache.
	if cfg := getCachedOSProxyConfig(context.Background()); cfg == nil || cfg.Source != "gnome" {
		t.Fatalf("expected healthy call to return gnome config, got %+v", cfg)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 detector call after healthy request, got %d", calls.Load())
	}

	// Warm cache + already-cancelled ctx returns cached config without re-probing.
	if cfg := getCachedOSProxyConfig(canceledCtx); cfg == nil || cfg.Source != "gnome" {
		t.Fatalf("expected warm cache hit on cancelled ctx, got %+v", cfg)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected warm cache hit without re-probe, got %d calls", calls.Load())
	}

	// Mid-probe cancellation returning nil must not poison the cache for the next healthy call.
	resetCachesForTest()
	calls.Store(0)
	midCtx, midCancel := context.WithCancel(context.Background())
	osProxyDetector = func(context.Context) *osProxyConfig {
		if calls.Add(1) == 1 {
			midCancel()
			return nil
		}
		return goodCfg
	}
	if cfg := getCachedOSProxyConfig(midCtx); cfg != nil {
		t.Fatalf("expected nil on mid-probe cancellation, got %+v", cfg)
	}
	if cfg := getCachedOSProxyConfig(context.Background()); cfg == nil || cfg.Source != "gnome" {
		t.Fatalf("expected follow-up healthy call after mid-probe cancel to succeed, got %+v", cfg)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected detector called twice (cancelled probe not cached), got %d", calls.Load())
	}

	// Cancelled ctx on Linux must not fall back to KDE kioslaverc.
	if runtime.GOOS == "linux" {
		tmpHome := t.TempDir()
		cfgDir := filepath.Join(tmpHome, ".config")
		if err := os.MkdirAll(cfgDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cfgDir, "kioslaverc"), []byte("[Proxy Settings]\nProxyType=1\nhttpProxy=http://127.0.0.1 7890\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HOME", tmpHome)
		if cfg := detectOSProxyConfig(canceledCtx); cfg != nil {
			t.Fatalf("expected nil from detectOSProxyConfig with cancelled ctx (no KDE fallback), got %+v", cfg)
		}
	}
}

func TestSanitizeURLForPACAndMalformedCredentialRedaction(t *testing.T) {
	clearProxyEnv(t)

	uWithPath, _ := url.Parse("https://u:secretpass@api.example.invalid/v1/models/gemini:generateContent?key=AIzaSecret#frag")
	if got := sanitizeURLForPAC(uWithPath); got != "https://api.example.invalid/v1/models/gemini:generateContent" {
		t.Fatalf("unexpected sanitized URL with path: %q", got)
	}
	uNoPath, _ := url.Parse("https://u:secretpass@api.example.invalid?key=AIzaSecret#frag")
	if got := sanitizeURLForPAC(uNoPath); got != "https://api.example.invalid/" {
		t.Fatalf("unexpected sanitized URL without path: %q", got)
	}

	for _, tc := range []struct {
		raw       string
		forbidden []string
		wantSub   string
	}{
		{
			raw:       "http://alice:p%ss@pac.corp:badport/proxy.pac",
			forbidden: []string{"alice", "p%ss"},
			wantSub:   "pac.corp:badport/proxy.pac",
		},
		{
			raw:       "http://alice:p@ss%2@pac.corp:badport/proxy.pac",
			forbidden: []string{"alice", "p@ss%2"},
			wantSub:   "pac.corp:badport/proxy.pac",
		},
		{
			raw:       "http://alice:p/ss%2@pac.corp:8080/proxy.pac",
			forbidden: []string{"alice", "p/ss"},
			wantSub:   "<redacted-invalid-url>",
		},
		{
			raw:       "alice:p%ss@pac.corp:badport",
			forbidden: []string{"alice", "p%ss"},
			wantSub:   "<redacted-invalid-url>",
		},
	} {
		got := redactURLString(tc.raw)
		for _, f := range tc.forbidden {
			if strings.Contains(got, f) {
				t.Fatalf("redactURLString(%q) leaked %q in %q", tc.raw, f, got)
			}
		}
		if !strings.Contains(got, tc.wantSub) {
			t.Fatalf("redactURLString(%q) = %q, want substring %q", tc.raw, got, tc.wantSub)
		}
	}

	origDet, origLook, origRun := osProxyDetector, lookPathProxyFn, runLibProxyFn
	t.Cleanup(func() {
		osProxyDetector = origDet
		lookPathProxyFn = origLook
		runLibProxyFn = origRun
		resetCachesForTest()
	})

	// Malformed credentialed AutoConfigURL in missing-helper warning.
	osProxyDetector = func(context.Context) *osProxyConfig {
		return &osProxyConfig{
			Source:        "gnome-pac",
			AutoConfigURL: "http://alice:p%ss@pac.corp:badport/proxy.pac",
		}
	}
	lookPathProxyFn = func() string { return "" }
	resetCachesForTest()
	desc, warn := Describe(context.Background(), "https://api.example.invalid/v1/responses")
	if !warn || strings.Contains(desc, "alice") || strings.Contains(desc, "p%ss") {
		t.Fatalf("expected warning with redacted malformed PAC URL, got desc=%q warn=%v", desc, warn)
	}

	// Sanitized target passed to runLibProxyFn, and malformed libproxy output is redacted & NOT cached.
	lookPathProxyFn = func() string { return "/usr/bin/proxy" }
	var seenPACTarg atomic.Value
	var runCalls atomic.Int32
	runLibProxyFn = func(_ context.Context, _, targetURL string) (string, error) {
		seenPACTarg.Store(targetURL)
		if runCalls.Add(1) <= 2 {
			return "http://bob:p%ss@proxy.corp:badport\n", nil
		}
		return "http://127.0.0.1:7890\n", nil
	}
	resetCachesForTest()

	req, _ := http.NewRequest(http.MethodPost, "https://u:secretpass@api.example.invalid/v1/models/gemini:generateContent?key=AIzaSecret#frag", nil)
	if _, err := ProxyFunc()(req); err == nil {
		t.Fatal("expected error for malformed proxy URL from libproxy")
	} else if strings.Contains(err.Error(), "bob") || strings.Contains(err.Error(), "p%ss") || strings.Contains(err.Error(), "%ss") {
		t.Fatalf("ProxyFunc error leaked credentials: %v", err)
	}
	if got, _ := seenPACTarg.Load().(string); got != "https://api.example.invalid/v1/models/gemini:generateContent" {
		t.Fatalf("expected sanitized target URL passed to libproxy, got %q", got)
	}

	// Describe must also return warn=true without leaking credentials when libproxy returns malformed output.
	descBad, warnBad := Describe(context.Background(), "https://api.example.invalid/v1/models/gemini:generateContent")
	if !warnBad {
		t.Fatalf("expected warn=true from Describe for malformed libproxy output, got %q", descBad)
	}
	for _, f := range []string{"bob", "p%ss", "%ss"} {
		if strings.Contains(descBad, f) {
			t.Fatalf("Describe leaked %q from malformed libproxy output: %q", f, descBad)
		}
	}

	// Next call must invoke runLibProxyFn again because invalid entries were not cached.
	desc2, warn2 := Describe(context.Background(), "https://api.example.invalid/v1/models/gemini:generateContent")
	if warn2 || !strings.Contains(desc2, "http://127.0.0.1:7890") {
		t.Fatalf("expected invalid libproxy output not cached and third call to succeed, got desc=%q warn=%v", desc2, warn2)
	}
	if runCalls.Load() != 3 {
		t.Fatalf("expected 3 libproxy calls, got %d", runCalls.Load())
	}

	// Both *url.Error and formatted non-*url.Error containing malformed credentials
	// must be redacted by Describe and ProxyFunc without leaking user, password, or escape bytes.
	clearProxyEnv(t)
	osProxyDetector = nil
	origWin := windowsProxyResolver
	t.Cleanup(func() { windowsProxyResolver = origWin })

	_, rawParseErr := url.Parse("http://carol:my%secret@proxy.corp:badport")
	if rawParseErr == nil {
		t.Fatal("expected url.Parse error for malformed proxy URL")
	}
	errCases := []struct {
		name string
		err  error
	}{
		{name: "url.Error", err: rawParseErr},
		{
			name: "formatted",
			err:  errors.New(`invalid proxy address "http://carol:my%secret@proxy.corp:badport": parse "http://carol:my%secret@proxy.corp:badport": invalid URL escape "%se"`),
		},
	}
	for _, tc := range errCases {
		windowsProxyResolver = func(_ context.Context, _ *url.URL, _ string) (*url.URL, string, error) {
			return nil, "windows-pac", tc.err
		}
		desc3, warn3 := Describe(context.Background(), "https://api.openai.com/v1")
		if !warn3 || !strings.Contains(desc3, "proxy.corp:badport") {
			t.Fatalf("[%s] expected warning keeping host, got desc=%q warn=%v", tc.name, desc3, warn3)
		}
		for _, f := range []string{"carol", "my%secret", "%se"} {
			if strings.Contains(desc3, f) {
				t.Fatalf("[%s] Describe leaked %q: %q", tc.name, f, desc3)
			}
		}
		pfReq, _ := http.NewRequest(http.MethodGet, "https://api.openai.com/v1", nil)
		if _, err := ProxyFunc()(pfReq); err == nil {
			t.Fatalf("[%s] expected ProxyFunc error", tc.name)
		} else {
			for _, f := range []string{"carol", "my%secret", "%se"} {
				if strings.Contains(err.Error(), f) {
					t.Fatalf("[%s] ProxyFunc leaked %q: %v", tc.name, f, err)
				}
			}
		}
	}
}
