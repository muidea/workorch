package main

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/http/httpproxy"
)

const proxyProbeTimeout = 2 * time.Second

func newUpgradeHTTPClient(ctx context.Context) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = resolveUpgradeProxyFunc(ctx)
	return &http.Client{
		Transport: tr,
		Timeout:   2 * time.Minute,
	}
}

func resolveUpgradeProxyFunc(ctx context.Context) func(*http.Request) (*url.URL, error) {
	envHTTP := firstNonEmptyEnv("HTTP_PROXY", "http_proxy")
	envHTTPS := firstNonEmptyEnv("HTTPS_PROXY", "https_proxy")
	envAll := firstNonEmptyEnv("ALL_PROXY", "all_proxy")
	envNo := mergeNoProxy(os.Getenv("NO_PROXY"), os.Getenv("no_proxy"))
	if envHTTP == "" && envHTTPS == "" && envAll == "" && runtime.GOOS == "windows" {
		if fn := detectWindowsProxyFunc(ctx, envNo); fn != nil {
			return fn
		}
		return http.ProxyFromEnvironment
	}
	cfg := resolveProxyConfig(ctx)
	if cfg == nil || (cfg.HTTPProxy == "" && cfg.HTTPSProxy == "") {
		return http.ProxyFromEnvironment
	}
	proxyFn := cfg.ProxyFunc()
	return func(req *http.Request) (*url.URL, error) {
		if req == nil || req.URL == nil {
			return nil, nil
		}
		return proxyFn(req.URL)
	}
}

func firstNonEmptyEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func resolveProxyConfig(ctx context.Context) *httpproxy.Config {
	envHTTP := firstNonEmptyEnv("HTTP_PROXY", "http_proxy")
	envHTTPS := firstNonEmptyEnv("HTTPS_PROXY", "https_proxy")
	envAll := firstNonEmptyEnv("ALL_PROXY", "all_proxy")
	envNo := mergeNoProxy(os.Getenv("NO_PROXY"), os.Getenv("no_proxy"))

	if envHTTP != "" || envHTTPS != "" || envAll != "" {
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

	probeCtx, cancel := context.WithTimeout(ctx, proxyProbeTimeout)
	defer cancel()

	var osCfg *httpproxy.Config
	switch runtime.GOOS {
	case "linux":
		if osCfg = detectGNOMEProxy(probeCtx); osCfg == nil {
			osCfg = detectKDEProxy()
		}
	case "darwin":
		osCfg = detectDarwinProxy(probeCtx)
	}
	if osCfg == nil || (osCfg.HTTPProxy == "" && osCfg.HTTPSProxy == "") {
		return nil
	}
	osCfg.NoProxy = mergeNoProxy(osCfg.NoProxy, envNo)
	return osCfg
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
		s = defaultScheme + "://" + s
	}
	return s
}

func buildProxyURL(scheme, host string, port int, user, pass string) string {
	host = strings.TrimSpace(host)
	if host == "" || port <= 0 || port > 65535 {
		return ""
	}
	if strings.Contains(host, "://") {
		if u, err := url.Parse(host); err == nil {
			if user != "" && u.User == nil {
				u.User = url.UserPassword(user, pass)
			}
			return u.String()
		}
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

func detectGNOMEProxy(ctx context.Context) *httpproxy.Config {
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
// It intentionally checks `mode == 'manual'` without gating on the deprecated `http.enabled` key.
func parseGNOMEProxyOutput(out string) *httpproxy.Config {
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
	if !strings.EqualFold(parseGVariantString(kv["org.gnome.system.proxy mode"]), "manual") {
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
	ignore := parseGVariantStringList(kv["org.gnome.system.proxy ignore-hosts"])
	return &httpproxy.Config{
		HTTPProxy:  httpURL,
		HTTPSProxy: httpsURL,
		NoProxy:    mergeNoProxy(strings.Join(ignore, ",")),
	}
}

func detectKDEProxy() *httpproxy.Config {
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
				if u, perr := url.Parse(parts[0]); perr == nil && u.Host != "" {
					u.Host = net.JoinHostPort(u.Hostname(), strconv.Itoa(port))
					return u.String()
				}
			}
		}
		return s
	}
	if parts := strings.Fields(s); len(parts) == 2 {
		if port, err := strconv.Atoi(parts[1]); err == nil && port > 0 {
			return buildProxyURL(defaultScheme, parts[0], port, "", "")
		}
	}
	return normalizeProxyURL(s, defaultScheme)
}

func parseKDEProxyConfig(content string) *httpproxy.Config {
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
	if kv["ProxyType"] != "1" {
		return nil
	}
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
	return &httpproxy.Config{
		HTTPProxy:  httpURL,
		HTTPSProxy: httpsURL,
		NoProxy:    mergeNoProxy(kv["NoProxyFor"]),
	}
}

func detectDarwinProxy(ctx context.Context) *httpproxy.Config {
	out, err := runProbeCommand(ctx, "scutil", "--proxy")
	if err != nil {
		return nil
	}
	return parseDarwinScutilProxy(out)
}

func parseDarwinScutilProxy(out string) *httpproxy.Config {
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
	if httpURL == "" && httpsURL == "" {
		return nil
	}
	return &httpproxy.Config{
		HTTPProxy:  httpURL,
		HTTPSProxy: httpsURL,
		NoProxy:    mergeNoProxy(strings.Join(exceptions, ",")),
	}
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
