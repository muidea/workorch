package netproxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http/httpproxy"
)

const (
	osProxyCacheTTL   = 10 * time.Second
	pacCacheTTL       = 10 * time.Second
	pacCacheMaxSize   = 128
	proxyProbeTimeout = 2 * time.Second
	defaultProbeURL   = "https://api.openai.com/v1"
)

type osProxyConfig struct {
	Source        string
	Manual        *httpproxy.Config
	AutoConfigURL string
	NoProxy       string
}

type pacCacheEntry struct {
	accessType uint32
	proxyStr   string
	bypassStr  string
	ok         bool
	expiresAt  time.Time
}

type pacTTLCache struct {
	mu         sync.Mutex
	entries    map[string]pacCacheEntry
	ttl        time.Duration
	maxEntries int
	now        func() time.Time
}

func newPACCache(ttl time.Duration, maxEntries int) *pacTTLCache {
	return &pacTTLCache{
		entries:    make(map[string]pacCacheEntry),
		ttl:        ttl,
		maxEntries: maxEntries,
		now:        time.Now,
	}
}

func (c *pacTTLCache) get(key string) (pacCacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ent, ok := c.entries[key]
	if !ok {
		return pacCacheEntry{}, false
	}
	if !c.now().Before(ent.expiresAt) {
		delete(c.entries, key)
		return pacCacheEntry{}, false
	}
	return ent, true
}

func (c *pacTTLCache) set(key string, ent pacCacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.maxEntries > 0 && len(c.entries) >= c.maxEntries {
		clear(c.entries)
	}
	ent.expiresAt = c.now().Add(c.ttl)
	c.entries[key] = ent
}

func (c *pacTTLCache) reset() {
	c.mu.Lock()
	clear(c.entries)
	c.mu.Unlock()
}

var (
	defaultTransportOnce sync.Once
	defaultTransport     *http.Transport

	pacCache = newPACCache(pacCacheTTL, pacCacheMaxSize)

	osCacheMu        sync.Mutex
	osCacheConfig    *osProxyConfig
	osCacheExpiresAt time.Time
	osCacheNow       = time.Now

	// Injectable seams for deterministic cross-platform unit tests.
	windowsProxyResolver func(ctx context.Context, target *url.URL, envNo string) (*url.URL, string, error)
	osProxyDetector      func(ctx context.Context) *osProxyConfig
	lookPathProxyFn      = func() string {
		p, err := exec.LookPath("proxy")
		if err != nil {
			return ""
		}
		return p
	}
	runLibProxyFn = func(ctx context.Context, bin, targetURL string) (string, error) {
		return runProbeCommand(ctx, bin, targetURL)
	}
)

func resetCachesForTest() {
	pacCache.reset()
	osCacheMu.Lock()
	osCacheConfig = nil
	osCacheExpiresAt = time.Time{}
	osCacheMu.Unlock()
}

// DefaultTransport returns a shared cloned http.DefaultTransport configured
// with WorkOrch's dynamic cross-platform ProxyFunc.
func DefaultTransport() *http.Transport {
	defaultTransportOnce.Do(func() {
		defaultTransport = NewTransport()
	})
	return defaultTransport
}

// NewTransport returns a fresh cloned http.DefaultTransport configured with
// WorkOrch's dynamic cross-platform ProxyFunc.
func NewTransport() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = ProxyFunc()
	return tr
}

// NewHTTPClient constructs an *http.Client backed by DefaultTransport and timeout.
func NewHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: DefaultTransport(),
		Timeout:   timeout,
	}
}

// ProxyFunc returns a dynamic per-request proxy resolver supporting:
//  1. Loopback short-circuit (localhost, 127.0.0.1, ::1)
//  2. Environment variables (HTTP_PROXY, HTTPS_PROXY, ALL_PROXY, NO_PROXY)
//  3. Windows WinHTTP PAC/WPAD/static settings (with registry fallback)
//  4. Linux GNOME/KDE and macOS scutil manual & PAC settings (with libproxy helper)
func ProxyFunc() func(*http.Request) (*url.URL, error) {
	return func(req *http.Request) (*url.URL, error) {
		if req == nil || req.URL == nil {
			return nil, nil
		}
		u, _, _, err := resolveProxyWithSource(req.Context(), req.URL)
		if err != nil && strings.Contains(err.Error(), "@") {
			return nil, errors.New(redactProxyError(err))
		}
		return u, err
	}
}

// Describe reports the effective proxy URL (credentials redacted) and its source
// for targetURL. It returns warning=true when OS PAC configuration is detected
// without a usable runtime helper (e.g. libproxy's `proxy` CLI on Linux).
func Describe(ctx context.Context, targetURL string) (summary string, warning bool) {
	target, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil || target.Scheme == "" || target.Host == "" {
		target, _ = url.Parse(defaultProbeURL)
	}
	targetDisplay := target.Scheme + "://" + target.Host
	if isLoopbackURL(target) {
		return fmt.Sprintf("direct (loopback bypass, target=%s)", targetDisplay), false
	}
	proxyURL, source, warn, rerr := resolveProxyWithSource(ctx, target)
	if rerr != nil {
		return fmt.Sprintf("direct (error: %s, target=%s)", redactProxyError(rerr), targetDisplay), true
	}
	if warn {
		return fmt.Sprintf("%s (target=%s)", source, targetDisplay), true
	}
	if proxyURL == nil {
		if source != "" && source != "direct" {
			return fmt.Sprintf("direct (source=%s, target=%s)", source, targetDisplay), false
		}
		return fmt.Sprintf("direct (target=%s)", targetDisplay), false
	}
	return fmt.Sprintf("%s (source=%s, target=%s)", proxyURL.Redacted(), source, targetDisplay), false
}

func resolveProxyWithSource(ctx context.Context, target *url.URL) (*url.URL, string, bool, error) {
	if target == nil {
		return nil, "direct", false, nil
	}
	if isLoopbackURL(target) {
		return nil, "direct", false, nil
	}
	envHTTP := firstNonEmptyEnv("HTTP_PROXY", "http_proxy")
	envHTTPS := firstNonEmptyEnv("HTTPS_PROXY", "https_proxy")
	envAll := firstNonEmptyEnv("ALL_PROXY", "all_proxy")
	envNo := mergeNoProxy(os.Getenv("NO_PROXY"), os.Getenv("no_proxy"))

	if envHTTP != "" || envHTTPS != "" || envAll != "" {
		cfg := buildEnvProxyConfig(envHTTP, envHTTPS, envAll, envNo)
		u, err := cfg.ProxyFunc()(target)
		return u, "env", false, err
	}
	if envNo != "" && isBypassedByNoProxy(target, envNo) {
		return nil, "env-no-proxy", false, nil
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if windowsProxyResolver != nil {
		u, src, err := windowsProxyResolver(ctx, target, envNo)
		if src == "" {
			src = "windows-pac"
		}
		return u, src, false, err
	}
	if osProxyDetector != nil {
		return resolveOSProxyForRequest(ctx, target, envNo)
	}
	if runtime.GOOS == "windows" {
		u, src, err := detectWindowsProxyForRequest(ctx, target, envNo)
		if src == "" {
			src = "direct"
		}
		return u, src, false, err
	}
	return resolveOSProxyForRequest(ctx, target, envNo)
}

func firstNonEmptyEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func buildEnvProxyConfig(envHTTP, envHTTPS, envAll, envNo string) *httpproxy.Config {
	hp := envHTTP
	hsp := envHTTPS
	if hp == "" && envAll != "" {
		hp = envAll
	}
	if hsp == "" && envAll != "" {
		hsp = envAll
	}
	return &httpproxy.Config{
		HTTPProxy:  normalizeProxyURL(hp, "http"),
		HTTPSProxy: normalizeProxyURL(hsp, "http"),
		NoProxy:    envNo,
	}
}

func getCachedOSProxyConfig(ctx context.Context) *osProxyConfig {
	osCacheMu.Lock()
	if osCacheNow().Before(osCacheExpiresAt) {
		cfg := osCacheConfig
		osCacheMu.Unlock()
		return cfg
	}
	osCacheMu.Unlock()

	if ctx != nil && ctx.Err() != nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	probeCtx, cancel := context.WithTimeout(ctx, proxyProbeTimeout)
	var cfg *osProxyConfig
	if osProxyDetector != nil {
		cfg = osProxyDetector(probeCtx)
	} else {
		cfg = detectOSProxyConfig(probeCtx)
	}
	probeErr := probeCtx.Err()
	cancel()

	if ctx.Err() == nil && probeErr == nil {
		osCacheMu.Lock()
		osCacheConfig = cfg
		osCacheExpiresAt = osCacheNow().Add(osProxyCacheTTL)
		osCacheMu.Unlock()
	}
	return cfg
}

func detectOSProxyConfig(ctx context.Context) *osProxyConfig {
	if ctx != nil && ctx.Err() != nil {
		return nil
	}
	switch runtime.GOOS {
	case "linux":
		if cfg := detectGNOMEProxy(ctx); cfg != nil {
			return cfg
		}
		if ctx != nil && ctx.Err() != nil {
			return nil
		}
		return detectKDEProxy()
	case "darwin":
		return detectDarwinProxy(ctx)
	default:
		return nil
	}
}

func resolveOSProxyForRequest(ctx context.Context, target *url.URL, envNo string) (*url.URL, string, bool, error) {
	osCfg := getCachedOSProxyConfig(ctx)
	if osCfg == nil {
		return nil, "direct", false, nil
	}
	combinedNo := mergeNoProxy(osCfg.NoProxy, envNo)
	if combinedNo != "" && isBypassedByNoProxy(target, combinedNo) {
		src := osCfg.Source
		if src == "" {
			src = "direct"
		}
		return nil, src, false, nil
	}

	// Prefer PAC when explicitly configured (mode='auto', ProxyType=2, ProxyAutoConfigEnable=1).
	if osCfg.AutoConfigURL != "" {
		bin := lookPathProxyFn()
		if bin != "" {
			cacheKey := pacTargetKey(target) + "|" + osCfg.AutoConfigURL
			if ent, ok := pacCache.get(cacheKey); ok && ent.ok {
				if ent.proxyStr == "" {
					return nil, osCfg.Source, false, nil
				}
				u, err := url.Parse(ent.proxyStr)
				if err != nil {
					return nil, osCfg.Source, false, formatInvalidProxyURLError(osCfg.Source, ent.proxyStr, err)
				}
				return u, osCfg.Source, false, nil
			}
			probeCtx, cancel := context.WithTimeout(ctx, proxyProbeTimeout)
			out, err := runLibProxyFn(probeCtx, bin, sanitizeURLForPAC(target))
			cancel()
			if err == nil {
				resolved := parseLibProxyOutput(out)
				if resolved == "" {
					pacCache.set(cacheKey, pacCacheEntry{proxyStr: "", ok: true})
					return nil, osCfg.Source, false, nil
				}
				u, perr := url.Parse(resolved)
				if perr != nil {
					return nil, osCfg.Source, false, formatInvalidProxyURLError(osCfg.Source, resolved, perr)
				}
				pacCache.set(cacheKey, pacCacheEntry{proxyStr: resolved, ok: true})
				return u, osCfg.Source, false, nil
			}
		}
		if osCfg.Manual != nil && (osCfg.Manual.HTTPProxy != "" || osCfg.Manual.HTTPSProxy != "") {
			m := *osCfg.Manual
			m.NoProxy = combinedNo
			u, err := m.ProxyFunc()(target)
			return u, osCfg.Source, false, err
		}
		msg := fmt.Sprintf("PAC configured (%s) but 'proxy' helper (libproxy-tools) not found; set HTTP_PROXY/HTTPS_PROXY or install libproxy-tools",
			redactURLString(osCfg.AutoConfigURL))
		return nil, msg, true, nil
	}

	if osCfg.Manual != nil && (osCfg.Manual.HTTPProxy != "" || osCfg.Manual.HTTPSProxy != "") {
		m := *osCfg.Manual
		m.NoProxy = combinedNo
		u, err := m.ProxyFunc()(target)
		return u, osCfg.Source, false, err
	}
	return nil, "direct", false, nil
}

func pacTargetKey(u *url.URL) string {
	if u == nil {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + u.Path
}

func sanitizeURLForPAC(u *url.URL) string {
	if u == nil {
		return ""
	}
	path := u.Path
	if path == "" {
		path = "/"
	}
	clean := &url.URL{
		Scheme: u.Scheme,
		Host:   u.Host,
		Path:   path,
	}
	return clean.String()
}

func formatInvalidProxyURLError(source, rawURL string, err error) error {
	redacted := redactURLString(rawURL)
	if strings.Contains(rawURL, "@") {
		return fmt.Errorf("invalid proxy URL %q from %s", redacted, source)
	}
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return fmt.Errorf("invalid proxy URL %q from %s: %v", redacted, source, ue.Err)
	}
	return fmt.Errorf("invalid proxy URL %q from %s", redacted, source)
}

func redactURLString(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if u, err := url.Parse(s); err == nil {
		if u.User == nil && (strings.Contains(u.Opaque, "@") || (u.Scheme == "" && u.Host == "" && strings.Contains(u.Path, "@"))) {
			return "<redacted-invalid-url>"
		}
		return u.Redacted()
	}
	if schemeIdx := strings.Index(s, "://"); schemeIdx > 0 {
		rest := s[schemeIdx+3:]
		auth, suffix := rest, ""
		if cut := strings.IndexAny(rest, "/?#"); cut >= 0 {
			auth = rest[:cut]
			suffix = rest[cut:]
		}
		atIdx := strings.LastIndex(auth, "@")
		if atIdx >= 0 && !strings.Contains(suffix, "@") {
			hostPart := auth[atIdx+1:]
			if hostPart != "" && !strings.ContainsAny(hostPart, " \t\r\n") {
				return s[:schemeIdx+3] + "xxxxx@" + hostPart + suffix
			}
		}
	}
	if strings.Contains(s, "@") {
		return "<redacted-invalid-url>"
	}
	return s
}

func redactQuotedCredentials(msg string) (string, bool) {
	var b strings.Builder
	b.Grow(len(msg))
	redacted := false
	for i := 0; i < len(msg); {
		if msg[i] != '"' {
			b.WriteByte(msg[i])
			i++
			continue
		}
		j := i + 1
		escaped := false
		for j < len(msg) {
			if escaped {
				escaped = false
				j++
				continue
			}
			if msg[j] == '\\' {
				escaped = true
				j++
				continue
			}
			if msg[j] == '"' {
				break
			}
			j++
		}
		if j >= len(msg) {
			raw := msg[i:]
			if strings.Contains(raw, "@") {
				b.WriteString(`"<redacted-invalid-url>"`)
				redacted = true
			} else {
				b.WriteString(raw)
			}
			break
		}
		quoted := msg[i : j+1]
		if strings.Contains(quoted, "@") {
			redacted = true
			if unquoted, err := strconv.Unquote(quoted); err == nil {
				b.WriteString(strconv.Quote(redactURLString(unquoted)))
			} else {
				b.WriteString(`"<redacted-invalid-url>"`)
			}
		} else {
			b.WriteString(quoted)
		}
		i = j + 1
	}
	return b.String(), redacted
}

func redactProxyError(err error) string {
	if err == nil {
		return ""
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		redacted := redactURLString(ue.URL)
		if strings.Contains(ue.URL, "@") {
			return fmt.Sprintf("%s %q: invalid URL", ue.Op, redacted)
		}
		return fmt.Sprintf("%s %q: %v", ue.Op, redacted, ue.Err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "@") {
		return msg
	}
	msg, redacted := redactQuotedCredentials(msg)
	if strings.Contains(msg, "@") {
		var b strings.Builder
		b.Grow(len(msg))
		for i := 0; i < len(msg); {
			if msg[i] == ' ' || msg[i] == '\t' || msg[i] == '\r' || msg[i] == '\n' {
				b.WriteByte(msg[i])
				i++
				continue
			}
			j := i
			for j < len(msg) && msg[j] != ' ' && msg[j] != '\t' && msg[j] != '\r' && msg[j] != '\n' {
				j++
			}
			tok := msg[i:j]
			if strings.Contains(tok, "@") {
				lead := 0
				for lead < len(tok) && strings.ContainsRune(`"'([`, rune(tok[lead])) {
					lead++
				}
				trail := len(tok)
				for trail > lead && strings.ContainsRune(`"')].,;:`, rune(tok[trail-1])) {
					trail--
				}
				core := tok[lead:trail]
				if strings.Contains(core, "@") {
					r := redactURLString(core)
					if r != core {
						redacted = true
					}
					b.WriteString(tok[:lead])
					b.WriteString(r)
					b.WriteString(tok[trail:])
				} else {
					b.WriteString(tok)
				}
			} else {
				b.WriteString(tok)
			}
			i = j
		}
		msg = b.String()
	}
	if redacted {
		if idx := strings.Index(msg, "invalid URL escape"); idx >= 0 {
			msg = msg[:idx] + "invalid URL"
		}
	}
	return msg
}

func normalizeProxyURL(raw, defaultScheme string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		if defaultScheme == "" {
			defaultScheme = "http"
		}
		return defaultScheme + "://" + s
	}
	// Go's net/http.Transport supports http, https, socks5, and socks5h (not bare socks://).
	if len(s) >= 8 && strings.EqualFold(s[:8], "socks://") {
		return "socks5://" + s[8:]
	}
	return s
}

func buildProxyURL(scheme, host string, port int, user, pass string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if strings.Contains(host, "://") {
		u, err := url.Parse(normalizeProxyURL(host, scheme))
		if err != nil {
			return ""
		}
		if u.Port() == "" && port > 0 && port <= 65535 && u.Hostname() != "" {
			u.Host = net.JoinHostPort(u.Hostname(), strconv.Itoa(port))
		}
		if user != "" && u.User == nil {
			u.User = url.UserPassword(user, pass)
		}
		return u.String()
	}
	if port <= 0 || port > 65535 {
		return ""
	}
	u := &url.URL{
		Scheme: scheme,
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
	}
	if user != "" {
		u.User = url.UserPassword(user, pass)
	}
	return u.String()
}

func mergeNoProxy(parts ...string) string {
	var out []string
	seen := make(map[string]struct{})
	for _, p := range parts {
		for _, tok := range strings.Split(p, ",") {
			item := strings.TrimSpace(tok)
			if item == "" {
				continue
			}
			key := strings.ToLower(item)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, item)
		}
	}
	return strings.Join(out, ",")
}

func runProbeCommand(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func parseLibProxyOutput(out string) string {
	for _, tok := range strings.Fields(out) {
		lower := strings.ToLower(tok)
		if strings.HasPrefix(lower, "direct://") || lower == "direct" {
			return ""
		}
		for _, pfx := range []string{"http://", "https://", "socks5://", "socks5h://", "socks://"} {
			if strings.HasPrefix(lower, pfx) {
				return normalizeProxyURL(tok, "http")
			}
		}
	}
	return ""
}

func detectGNOMEProxy(ctx context.Context) *osProxyConfig {
	out, err := runProbeCommand(ctx, "gsettings", "list-recursively", "org.gnome.system.proxy")
	if err != nil {
		return nil
	}
	return parseGNOMEProxyOutput(out)
}

func parseGVariantString(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && ((s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"')) {
		return s[1 : len(s)-1]
	}
	return s
}

func parseGVariantStringList(raw string) []string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, "["); idx >= 0 {
		s = s[idx+1:]
	} else {
		return nil
	}
	if idx := strings.LastIndex(s, "]"); idx >= 0 {
		s = s[:idx]
	} else {
		return nil
	}
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var items []string
	for _, part := range strings.Split(s, ",") {
		if v := strings.TrimSpace(parseGVariantString(part)); v != "" {
			items = append(items, v)
		}
	}
	return items
}

// parseGNOMEProxyOutput parses `gsettings list-recursively org.gnome.system.proxy`.
// It intentionally checks `mode == 'manual'` without gating on the deprecated `http.enabled` key,
// and also captures `mode == 'auto'` PAC URLs.
func parseGNOMEProxyOutput(out string) *osProxyConfig {
	kv := make(map[string]string)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, " ", 3)
		if len(fields) < 3 {
			continue
		}
		kv[fields[0]+" "+fields[1]] = strings.TrimSpace(fields[2])
	}
	mode := strings.ToLower(parseGVariantString(kv["org.gnome.system.proxy mode"]))
	ignore := mergeNoProxy(strings.Join(parseGVariantStringList(kv["org.gnome.system.proxy ignore-hosts"]), ","))

	if mode == "auto" {
		pacURL := strings.TrimSpace(parseGVariantString(kv["org.gnome.system.proxy autoconfig-url"]))
		if pacURL == "" {
			return nil
		}
		return &osProxyConfig{
			Source:        "gnome-pac",
			AutoConfigURL: pacURL,
			NoProxy:       ignore,
		}
	}
	if mode != "manual" {
		return nil
	}

	useSame := strings.EqualFold(kv["org.gnome.system.proxy use-same-proxy"], "true")
	httpHost := parseGVariantString(kv["org.gnome.system.proxy.http host"])
	httpPort, _ := strconv.Atoi(kv["org.gnome.system.proxy.http port"])
	useAuth := strings.EqualFold(kv["org.gnome.system.proxy.http use-authentication"], "true")
	httpUser, httpPass := "", ""
	if useAuth {
		httpUser = parseGVariantString(kv["org.gnome.system.proxy.http authentication-user"])
		httpPass = parseGVariantString(kv["org.gnome.system.proxy.http authentication-password"])
	}
	httpsHost := parseGVariantString(kv["org.gnome.system.proxy.https host"])
	httpsPort, _ := strconv.Atoi(kv["org.gnome.system.proxy.https port"])
	socksHost := parseGVariantString(kv["org.gnome.system.proxy.socks host"])
	socksPort, _ := strconv.Atoi(kv["org.gnome.system.proxy.socks port"])

	httpURL := buildProxyURL("http", httpHost, httpPort, httpUser, httpPass)
	httpsURL := buildProxyURL("http", httpsHost, httpsPort, "", "")
	if useSame && httpURL != "" {
		httpsURL = httpURL
	}
	if socksURL := buildProxyURL("socks5", socksHost, socksPort, "", ""); socksURL != "" {
		if httpURL == "" {
			httpURL = socksURL
		}
		if httpsURL == "" {
			httpsURL = socksURL
		}
	}
	if httpURL == "" && httpsURL == "" {
		return nil
	}
	return &osProxyConfig{
		Source: "gnome",
		Manual: &httpproxy.Config{
			HTTPProxy:  httpURL,
			HTTPSProxy: httpsURL,
			NoProxy:    ignore,
		},
		NoProxy: ignore,
	}
}

func detectKDEProxy() *osProxyConfig {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(home, ".config", "kioslaverc"))
	if err != nil {
		return nil
	}
	return parseKDEProxyConfig(string(data))
}

func parseKDEProxyEntry(raw, defaultScheme string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if parts := strings.Fields(s); len(parts) == 2 {
			if port, err := strconv.Atoi(parts[1]); err == nil && port > 0 {
				return buildProxyURL(defaultScheme, parts[0], port, "", "")
			}
		}
		return normalizeProxyURL(s, defaultScheme)
	}
	if parts := strings.Fields(s); len(parts) == 2 {
		if port, err := strconv.Atoi(parts[1]); err == nil && port > 0 {
			return buildProxyURL(defaultScheme, parts[0], port, "", "")
		}
	}
	return normalizeProxyURL(s, defaultScheme)
}

func parseKDEProxyConfig(content string) *osProxyConfig {
	inSection := false
	kv := make(map[string]string)
	for _, line := range strings.Split(content, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, ";") {
			continue
		}
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			inSection = t == "[Proxy Settings]"
			continue
		}
		if !inSection {
			continue
		}
		if k, v, ok := strings.Cut(t, "="); ok {
			kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	noProxy := mergeNoProxy(kv["NoProxyFor"])
	switch kv["ProxyType"] {
	case "2":
		pacURL := strings.TrimSpace(kv["Proxy Config Script"])
		if pacURL == "" {
			return nil
		}
		return &osProxyConfig{
			Source:        "kde-pac",
			AutoConfigURL: pacURL,
			NoProxy:       noProxy,
		}
	case "1":
		httpURL := parseKDEProxyEntry(kv["httpProxy"], "http")
		httpsURL := parseKDEProxyEntry(kv["httpsProxy"], "http")
		if socksURL := parseKDEProxyEntry(kv["socksProxy"], "socks5"); socksURL != "" {
			if httpURL == "" {
				httpURL = socksURL
			}
			if httpsURL == "" {
				httpsURL = socksURL
			}
		}
		if httpURL == "" && httpsURL == "" {
			return nil
		}
		return &osProxyConfig{
			Source: "kde",
			Manual: &httpproxy.Config{
				HTTPProxy:  httpURL,
				HTTPSProxy: httpsURL,
				NoProxy:    noProxy,
			},
			NoProxy: noProxy,
		}
	default:
		return nil
	}
}

func detectDarwinProxy(ctx context.Context) *osProxyConfig {
	out, err := runProbeCommand(ctx, "scutil", "--proxy")
	if err != nil {
		return nil
	}
	return parseDarwinScutilProxy(out)
}

func parseDarwinScutilProxy(out string) *osProxyConfig {
	kv := make(map[string]string)
	var exceptions []string
	inExceptions := false
	for _, line := range strings.Split(out, "\n") {
		t := strings.TrimSpace(line)
		if inExceptions {
			if t == "}" {
				inExceptions = false
				continue
			}
			if _, v, ok := strings.Cut(t, ":"); ok {
				if item := strings.TrimSpace(v); item != "" {
					exceptions = append(exceptions, item)
				}
			}
			continue
		}
		if strings.HasPrefix(t, "ExceptionsList") && strings.Contains(t, "{") {
			inExceptions = true
			continue
		}
		if k, v, ok := strings.Cut(t, ":"); ok {
			kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	var httpURL, httpsURL string
	if kv["HTTPEnable"] == "1" {
		port, _ := strconv.Atoi(kv["HTTPPort"])
		httpURL = buildProxyURL("http", kv["HTTPProxy"], port, "", "")
	}
	if kv["HTTPSEnable"] == "1" {
		port, _ := strconv.Atoi(kv["HTTPSPort"])
		httpsURL = buildProxyURL("http", kv["HTTPSProxy"], port, "", "")
	}
	if kv["SOCKSEnable"] == "1" {
		port, _ := strconv.Atoi(kv["SOCKSPort"])
		if socksURL := buildProxyURL("socks5", kv["SOCKSProxy"], port, "", ""); socksURL != "" {
			if httpURL == "" {
				httpURL = socksURL
			}
			if httpsURL == "" {
				httpsURL = socksURL
			}
		}
	}
	pacURL := ""
	if kv["ProxyAutoConfigEnable"] == "1" {
		pacURL = strings.TrimSpace(kv["ProxyAutoConfigURLString"])
	}
	if httpURL == "" && httpsURL == "" && pacURL == "" {
		return nil
	}
	noProxy := mergeNoProxy(strings.Join(exceptions, ","))
	cfg := &osProxyConfig{
		Source:        "macos",
		AutoConfigURL: pacURL,
		NoProxy:       noProxy,
	}
	if pacURL != "" {
		cfg.Source = "macos-pac"
	}
	if httpURL != "" || httpsURL != "" {
		cfg.Manual = &httpproxy.Config{
			HTTPProxy:  httpURL,
			HTTPSProxy: httpsURL,
			NoProxy:    noProxy,
		}
	}
	return cfg
}

func detectWindowsProxy(ctx context.Context) *httpproxy.Config {
	out, err := runProbeCommand(ctx, "reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`)
	if err != nil {
		return nil
	}
	return parseWindowsRegProxy(out)
}

func isLoopbackURL(u *url.URL) bool {
	if u == nil {
		return true
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

func isBypassedByNoProxy(target *url.URL, noProxy string) bool {
	if target == nil {
		return true
	}
	if strings.TrimSpace(noProxy) == "" {
		return false
	}
	proxyFn := (&httpproxy.Config{
		HTTPProxy:  "http://127.0.0.1:1",
		HTTPSProxy: "http://127.0.0.1:1",
		NoProxy:    noProxy,
	}).ProxyFunc()
	u, err := proxyFn(target)
	return err == nil && u == nil
}

func selectWindowsProxyForURL(target *url.URL, proxyStr, bypassStr, envNo string) (*url.URL, error) {
	if target == nil {
		return nil, nil
	}
	cfg := parseWindowsProxyList(proxyStr, bypassStr)
	if cfg == nil {
		return nil, nil
	}
	cfg.NoProxy = mergeNoProxy(cfg.NoProxy, envNo)
	return cfg.ProxyFunc()(target)
}

// parseWindowsProxyList parses Windows manual ProxyServer strings (e.g. "127.0.0.1:7890"
// or "http=127.0.0.1:8080;https=127.0.0.1:8443") as well as WinHTTP PAC results
// (e.g. "PROXY 127.0.0.1:7890; DIRECT", "HTTPS p:8443", "SOCKS5 127.0.0.1:1080").
func parseWindowsProxyList(proxyStr, bypassStr string) *httpproxy.Config {
	server := strings.TrimSpace(proxyStr)
	if server == "" {
		return nil
	}

	var httpURL, httpsURL, socksURL string
	setIfEmpty := func(dst *string, val string) {
		if *dst == "" && val != "" {
			*dst = val
		}
	}

	for _, part := range strings.Split(server, ";") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		if strings.EqualFold(item, "DIRECT") {
			if httpURL == "" && httpsURL == "" && socksURL == "" {
				return nil
			}
			break
		}
		if k, v, ok := strings.Cut(item, "="); ok && !strings.Contains(k, "://") && !strings.Contains(k, " ") {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(k)) {
			case "http":
				setIfEmpty(&httpURL, normalizeProxyURL(v, "http"))
			case "https":
				setIfEmpty(&httpsURL, normalizeProxyURL(v, "http"))
			case "socks", "socks4", "socks5":
				setIfEmpty(&socksURL, normalizeProxyURL(v, "socks5"))
			}
			continue
		}
		if fields := strings.Fields(item); len(fields) == 2 {
			kw := strings.ToUpper(fields[0])
			addr := strings.TrimSpace(fields[1])
			switch kw {
			case "DIRECT":
				if httpURL == "" && httpsURL == "" && socksURL == "" {
					return nil
				}
				break
			case "PROXY":
				p := normalizeProxyURL(addr, "http")
				setIfEmpty(&httpURL, p)
				setIfEmpty(&httpsURL, p)
				continue
			case "HTTP":
				setIfEmpty(&httpURL, normalizeProxyURL(addr, "http"))
				continue
			case "HTTPS":
				p := normalizeProxyURL(addr, "https")
				setIfEmpty(&httpURL, p)
				setIfEmpty(&httpsURL, p)
				continue
			case "SOCKS", "SOCKS4", "SOCKS5":
				setIfEmpty(&socksURL, normalizeProxyURL(addr, "socks5"))
				continue
			}
			if kw == "DIRECT" {
				break
			}
		}
		stop := false
		for _, tok := range strings.Fields(item) {
			if strings.EqualFold(tok, "DIRECT") {
				if httpURL == "" && httpsURL == "" && socksURL == "" {
					return nil
				}
				stop = true
				break
			}
			if k, v, ok := strings.Cut(tok, "="); ok && !strings.Contains(k, "://") {
				v = strings.TrimSpace(v)
				if v == "" {
					continue
				}
				switch strings.ToLower(strings.TrimSpace(k)) {
				case "http":
					setIfEmpty(&httpURL, normalizeProxyURL(v, "http"))
				case "https":
					setIfEmpty(&httpsURL, normalizeProxyURL(v, "http"))
				case "socks", "socks4", "socks5":
					setIfEmpty(&socksURL, normalizeProxyURL(v, "socks5"))
				}
				continue
			}
			p := normalizeProxyURL(tok, "http")
			setIfEmpty(&httpURL, p)
			setIfEmpty(&httpsURL, p)
		}
		if stop {
			break
		}
	}

	if socksURL != "" {
		setIfEmpty(&httpURL, socksURL)
		setIfEmpty(&httpsURL, socksURL)
	}
	if httpURL == "" && httpsURL == "" {
		return nil
	}

	var bypass []string
	for _, part := range strings.Split(bypassStr, ";") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		if strings.EqualFold(item, "<local>") {
			bypass = append(bypass, "localhost", "127.0.0.1", "::1")
		} else {
			bypass = append(bypass, item)
		}
	}
	return &httpproxy.Config{
		HTTPProxy:  httpURL,
		HTTPSProxy: httpsURL,
		NoProxy:    mergeNoProxy(strings.Join(bypass, ",")),
	}
}

func parseWindowsRegProxy(out string) *httpproxy.Config {
	kv := make(map[string]string)
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		name := fields[0]
		switch name {
		case "ProxyEnable", "ProxyServer", "ProxyOverride":
			// Preserve full value after the REG_* type token.
			idx := strings.Index(line, fields[1])
			if idx >= 0 {
				kv[name] = strings.TrimSpace(line[idx+len(fields[1]):])
			}
		}
	}
	en := strings.ToLower(strings.TrimSpace(kv["ProxyEnable"]))
	if en != "0x1" && en != "1" {
		return nil
	}
	return parseWindowsProxyList(kv["ProxyServer"], kv["ProxyOverride"])
}
