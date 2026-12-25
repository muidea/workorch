package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestTarGz(t *testing.T, binName string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	if err := tw.WriteHeader(&tar.Header{Name: binName, Mode: 0o755, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildTestZip(t *testing.T, binName string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(binName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func TestUpgradeCheckAndUpToDate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/muidea/workorch/releases/latest" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"tag_name":"v0.2.0"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	var out bytes.Buffer
	err := runUpgrade(context.Background(), upgradeConfig{
		CurrentVersion: "v0.1.0",
		GOOS:           "linux",
		GOARCH:         "amd64",
		APIBaseURL:     srv.URL,
		WebBaseURL:     srv.URL,
		CheckOnly:      true,
		Out:            &out,
	})
	if err != nil || !strings.Contains(out.String(), "Update available: v0.1.0 -> v0.2.0") {
		t.Fatalf("unexpected check output: %q err=%v", out.String(), err)
	}

	out.Reset()
	err = runUpgrade(context.Background(), upgradeConfig{
		CurrentVersion: "v0.2.0",
		GOOS:           "linux",
		GOARCH:         "amd64",
		APIBaseURL:     srv.URL,
		WebBaseURL:     srv.URL,
		CheckOnly:      true,
		Out:            &out,
	})
	if err != nil || !strings.Contains(out.String(), "up to date") {
		t.Fatalf("expected up to date output, got %q err=%v", out.String(), err)
	}

	out.Reset()
	err = runUpgrade(context.Background(), upgradeConfig{
		CurrentVersion: "v0.2.0",
		GOOS:           "linux",
		GOARCH:         "amd64",
		APIBaseURL:     srv.URL,
		WebBaseURL:     srv.URL,
		TargetPath:     filepath.Join(t.TempDir(), "workorch"),
		Out:            &out,
	})
	if err != nil || !strings.Contains(out.String(), "already up to date") {
		t.Fatalf("expected idempotent skip, got %q err=%v", out.String(), err)
	}
}

func TestUpgradeTarGzDownloadVerifyAndReplace(t *testing.T) {
	newBin := []byte("#!/bin/sh\necho workorch v0.2.0\n")
	archiveData := buildTestTarGz(t, "workorch", newBin)
	archiveName := "workorch_v0.2.0_linux_amd64.tar.gz"
	sums := fmt.Sprintf("%s  %s\n", sha256Hex(archiveData), archiveName)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/muidea/workorch/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"tag_name":"v0.2.0"}`)
		case "/muidea/workorch/releases/download/v0.2.0/" + archiveName:
			_, _ = w.Write(archiveData)
		case "/muidea/workorch/releases/download/v0.2.0/SHA256SUMS":
			_, _ = w.Write([]byte(sums))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "workorch")
	if err := os.WriteFile(target, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := runUpgrade(context.Background(), upgradeConfig{
		CurrentVersion:  "v0.1.0",
		TargetPath:      target,
		GOOS:            "linux",
		GOARCH:          "amd64",
		APIBaseURL:      srv.URL,
		WebBaseURL:      srv.URL,
		DownloadBaseURL: srv.URL,
		Out:             &out,
	})
	if err != nil {
		t.Fatalf("upgrade failed: %v\noutput:\n%s", err, out.String())
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, newBin) {
		t.Fatalf("binary not replaced cleanly: got=%q err=%v", string(got), err)
	}
	if !strings.Contains(out.String(), "Upgraded workorch (v0.1.0 -> v0.2.0)") {
		t.Fatalf("unexpected output: %s", out.String())
	}

	// Reinstall same version with Force=true.
	out.Reset()
	err = runUpgrade(context.Background(), upgradeConfig{
		CurrentVersion:  "v0.2.0",
		TargetPath:      target,
		GOOS:            "linux",
		GOARCH:          "amd64",
		Force:           true,
		APIBaseURL:      srv.URL,
		WebBaseURL:      srv.URL,
		DownloadBaseURL: srv.URL,
		Out:             &out,
	})
	if err != nil || !strings.Contains(out.String(), "Reinstalled workorch v0.2.0") {
		t.Fatalf("force reinstall failed: out=%q err=%v", out.String(), err)
	}
}

func TestUpgradeZipWindowsSwap(t *testing.T) {
	newBin := []byte("MZ-new-workorch-v0.3.0")
	zipData := buildTestZip(t, "workorch.exe", newBin)
	archiveName := "workorch_v0.3.0_windows_amd64.zip"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, archiveName), zipData, 0o600); err != nil {
		t.Fatal(err)
	}
	sums := fmt.Sprintf("%s *%s\n", sha256Hex(zipData), archiveName)
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums), 0o600); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(t.TempDir(), "workorch.exe")
	if err := os.WriteFile(target, []byte("MZ-old"), 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := runUpgrade(context.Background(), upgradeConfig{
		CurrentVersion: "v0.1.0",
		TargetPath:     target,
		FromDir:        dir,
		GOOS:           "windows",
		GOARCH:         "amd64",
		Out:            &out,
	})
	if err != nil {
		t.Fatalf("windows zip upgrade failed: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, newBin) {
		t.Fatalf("windows exe not replaced: got=%q err=%v", string(got), err)
	}
	if _, err := os.Stat(target + ".old"); !os.IsNotExist(err) {
		t.Fatalf("expected stale .old removed when unlocked, stat err=%v", err)
	}
}

func TestUpgradeRedirectFallbackWhenAPIRateLimited(t *testing.T) {
	newBin := []byte("v0.2.0-via-redirect")
	archiveData := buildTestTarGz(t, "workorch", newBin)
	archiveName := "workorch_v0.2.0_linux_amd64.tar.gz"
	sums := fmt.Sprintf("%s  %s\n", sha256Hex(archiveData), archiveName)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/muidea/workorch/releases/latest":
			w.WriteHeader(http.StatusForbidden)
		case "/muidea/workorch/releases/latest":
			w.Header().Set("Location", "https://github.com/muidea/workorch/releases/tag/v0.2.0")
			w.WriteHeader(http.StatusFound)
		case "/muidea/workorch/releases/download/v0.2.0/" + archiveName:
			_, _ = w.Write(archiveData)
		case "/muidea/workorch/releases/download/v0.2.0/SHA256SUMS":
			_, _ = w.Write([]byte(sums))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "workorch")
	var out bytes.Buffer
	err := runUpgrade(context.Background(), upgradeConfig{
		CurrentVersion:  "v0.1.0",
		TargetPath:      target,
		GOOS:            "linux",
		GOARCH:          "amd64",
		APIBaseURL:      srv.URL,
		WebBaseURL:      srv.URL,
		DownloadBaseURL: srv.URL,
		Out:             &out,
	})
	if err != nil {
		t.Fatalf("redirect fallback upgrade failed: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, newBin) {
		t.Fatalf("unexpected binary after redirect fallback: %q err=%v", string(got), err)
	}
}

func TestUpgradeRejectsTamperedChecksum(t *testing.T) {
	dir := t.TempDir()
	archiveName := "workorch_v0.2.0_linux_amd64.tar.gz"
	if err := os.WriteFile(filepath.Join(dir, archiveName), buildTestTarGz(t, "workorch", []byte("evil")), 0o600); err != nil {
		t.Fatal(err)
	}
	badSums := strings.Repeat("0", 64) + "  " + archiveName + "\n"
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(badSums), 0o600); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(t.TempDir(), "workorch")
	if err := os.WriteFile(target, []byte("original"), 0o755); err != nil {
		t.Fatal(err)
	}

	err := runUpgrade(context.Background(), upgradeConfig{
		CurrentVersion: "v0.1.0",
		TargetVersion:  "v0.2.0",
		TargetPath:     target,
		FromDir:        dir,
		GOOS:           "linux",
		GOARCH:         "amd64",
		Out:            &bytes.Buffer{},
	})
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected SHA-256 mismatch error, got %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "original" {
		t.Fatalf("original binary must remain untouched on checksum failure, got %q", string(got))
	}
}

func TestUpgradeFromDirSelectsHighestSemver(t *testing.T) {
	dir := t.TempDir()
	a9 := buildTestTarGz(t, "workorch", []byte("bin-0.9.0"))
	a10 := buildTestTarGz(t, "workorch", []byte("bin-0.10.0"))
	n9 := "workorch_v0.9.0_linux_amd64.tar.gz"
	n10 := "workorch_v0.10.0_linux_amd64.tar.gz"
	if err := os.WriteFile(filepath.Join(dir, n9), a9, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, n10), a10, 0o600); err != nil {
		t.Fatal(err)
	}
	sums := fmt.Sprintf("%s  %s\n%s  %s\n", sha256Hex(a10), n10, sha256Hex(a9), n9)
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums), 0o600); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(t.TempDir(), "workorch")
	err := runUpgrade(context.Background(), upgradeConfig{
		CurrentVersion: "v0.1.0",
		TargetPath:     target,
		FromDir:        dir,
		GOOS:           "linux",
		GOARCH:         "amd64",
		Out:            &bytes.Buffer{},
	})
	if err != nil {
		t.Fatalf("from-dir upgrade failed: %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "bin-0.10.0" {
		t.Fatalf("expected v0.10.0 selected over v0.9.0, got %q", string(got))
	}
}

func TestUpgradeProxyParsers(t *testing.T) {
	// Real-world GNOME output where mode='manual' and deprecated http.enabled=false.
	gnomeOut := `
org.gnome.system.proxy autoconfig-url ''
org.gnome.system.proxy ignore-hosts ['localhost', '127.0.0.0/8', '::1', 'internal.local']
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
	if gCfg == nil || gCfg.HTTPProxy != "http://127.0.0.1:10809" || gCfg.HTTPSProxy != "http://127.0.0.1:10809" {
		t.Fatalf("unexpected GNOME proxy config: %+v", gCfg)
	}
	if !strings.Contains(gCfg.NoProxy, "internal.local") {
		t.Fatalf("expected ignore-hosts preserved in NoProxy, got %q", gCfg.NoProxy)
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
	if gaCfg == nil || gaCfg.HTTPProxy != "http://alice:secret@proxy.corp:8080" || gaCfg.HTTPSProxy != gaCfg.HTTPProxy {
		t.Fatalf("unexpected GNOME auth proxy config (use-same-proxy must override stale https): %+v", gaCfg)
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
	if gsCfg == nil || gsCfg.HTTPProxy != "socks5://127.0.0.1:10808" || gsCfg.HTTPSProxy != "socks5://127.0.0.1:10808" {
		t.Fatalf("unexpected GNOME socks fallback config: %+v", gsCfg)
	}

	// KDE kioslaverc space-separated host port format.
	kdeCfg := parseKDEProxyConfig("[Proxy Settings]\nProxyType=1\nhttpProxy=http://127.0.0.1 7890\nhttpsProxy=127.0.0.1 7890\nNoProxyFor=localhost,corp.local\n")
	if kdeCfg == nil || kdeCfg.HTTPProxy != "http://127.0.0.1:7890" || kdeCfg.HTTPSProxy != "http://127.0.0.1:7890" || !strings.Contains(kdeCfg.NoProxy, "corp.local") {
		t.Fatalf("unexpected KDE proxy config: %+v", kdeCfg)
	}

	// macOS scutil --proxy.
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
}
`
	dCfg := parseDarwinScutilProxy(darwinOut)
	if dCfg == nil || dCfg.HTTPProxy != "http://127.0.0.1:6152" || dCfg.HTTPSProxy != "http://127.0.0.1:6152" || !strings.Contains(dCfg.NoProxy, "*.local") {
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
	if wsCfg == nil || wsCfg.HTTPProxy != "http://127.0.0.1:7890" || wsCfg.HTTPSProxy != "http://127.0.0.1:7890" || !strings.Contains(wsCfg.NoProxy, "localhost") || !strings.Contains(wsCfg.NoProxy, "*.corp") {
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

func TestUpgradeProxyEnvPrecedenceAndAllProxy(t *testing.T) {
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("http_proxy", "")
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("https_proxy", "")
	t.Setenv("ALL_PROXY", "socks5://127.0.0.1:10808")
	t.Setenv("NO_PROXY", "internal.test,127.0.0.1")
	t.Setenv("no_proxy", "")

	proxyFn := resolveUpgradeProxyFunc(context.Background())
	ghReq, _ := http.NewRequest(http.MethodGet, "https://api.github.com/repos/muidea/workorch/releases/latest", nil)
	if u, err := proxyFn(ghReq); err != nil || u == nil || u.String() != "socks5://127.0.0.1:10808" {
		t.Fatalf("expected ALL_PROXY for github, got u=%v err=%v", u, err)
	}
	bypassReq, _ := http.NewRequest(http.MethodGet, "https://internal.test/health", nil)
	if u, err := proxyFn(bypassReq); err != nil || u != nil {
		t.Fatalf("expected NO_PROXY bypass for internal.test, got u=%v err=%v", u, err)
	}

	// Explicit HTTPS_PROXY overrides ALL_PROXY.
	t.Setenv("HTTPS_PROXY", "127.0.0.1:10809")
	proxyFn = resolveUpgradeProxyFunc(context.Background())
	if u, err := proxyFn(ghReq); err != nil || u == nil || u.String() != "http://127.0.0.1:10809" {
		t.Fatalf("expected HTTPS_PROXY override normalized with http://, got u=%v err=%v", u, err)
	}
}

func TestUpgradeRoutesThroughProxyEndToEnd(t *testing.T) {
	var sawTarget string
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawTarget = r.RequestURI
		if r.URL.Host == "upgrade.example.test" && r.URL.Path == "/repos/muidea/workorch/releases/latest" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"tag_name":"v0.9.9"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer proxySrv.Close()

	pu, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HTTP_PROXY", pu.String())
	t.Setenv("http_proxy", "")
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("https_proxy", "")
	t.Setenv("ALL_PROXY", "")
	t.Setenv("all_proxy", "")
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	var out bytes.Buffer
	err = runUpgrade(context.Background(), upgradeConfig{
		CurrentVersion: "v0.3.0",
		GOOS:           "linux",
		GOARCH:         "amd64",
		APIBaseURL:     "http://upgrade.example.test",
		WebBaseURL:     "http://upgrade.example.test",
		CheckOnly:      true,
		Out:            &out,
	})
	if err != nil {
		t.Fatalf("upgrade through proxy failed: %v", err)
	}
	if !strings.Contains(sawTarget, "http://upgrade.example.test/repos/muidea/workorch/releases/latest") {
		t.Fatalf("expected request routed via HTTP proxy, saw RequestURI=%q", sawTarget)
	}
	if !strings.Contains(out.String(), "Update available: v0.3.0 -> v0.9.9") {
		t.Fatalf("unexpected output: %q", out.String())
	}
}

func TestUpgradeWindowsPACProxyListParsing(t *testing.T) {
	// Multi-entry PAC result prefers the first proxy before DIRECT.
	c1 := parseWindowsProxyList("PROXY 127.0.0.1:7890; PROXY 127.0.0.1:7891; DIRECT", "<local>;*.corp")
	if c1 == nil || c1.HTTPProxy != "http://127.0.0.1:7890" || c1.HTTPSProxy != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected PAC multi-entry config: %+v", c1)
	}
	// Plain semicolon-separated host:port list.
	c2 := parseWindowsProxyList("127.0.0.1:7890;127.0.0.1:7891", "")
	if c2 == nil || c2.HTTPProxy != "http://127.0.0.1:7890" || c2.HTTPSProxy != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected plain multi-entry config: %+v", c2)
	}
	// Leading DIRECT means no proxy.
	if c3 := parseWindowsProxyList("DIRECT; PROXY 127.0.0.1:7890", ""); c3 != nil {
		t.Fatalf("expected nil config for leading DIRECT, got %+v", c3)
	}
	// SOCKS keyword fallback.
	c4 := parseWindowsProxyList("SOCKS 127.0.0.1:1080", "")
	if c4 == nil || c4.HTTPProxy != "socks5://127.0.0.1:1080" || c4.HTTPSProxy != "socks5://127.0.0.1:1080" {
		t.Fatalf("unexpected SOCKS PAC config: %+v", c4)
	}
	// HTTPS keyword proxy.
	c5 := parseWindowsProxyList("HTTPS proxy.corp:8443", "")
	if c5 == nil || c5.HTTPSProxy != "https://proxy.corp:8443" {
		t.Fatalf("unexpected HTTPS PAC config: %+v", c5)
	}
	// Protocol-keyed entries.
	c6 := parseWindowsProxyList("http=127.0.0.1:8080;https=127.0.0.1:8443", "")
	if c6 == nil || c6.HTTPProxy != "http://127.0.0.1:8080" || c6.HTTPSProxy != "http://127.0.0.1:8443" {
		t.Fatalf("unexpected protocol-keyed config: %+v", c6)
	}
	// Space-separated WinHTTP list picks first valid proxy without spaces in URL.
	c7 := parseWindowsProxyList("127.0.0.1:7890 127.0.0.1:7891", "")
	if c7 == nil || c7.HTTPProxy != "http://127.0.0.1:7890" || c7.HTTPSProxy != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected space-separated proxy config: %+v", c7)
	}
	// Partial HTTP + SOCKS fills missing HTTPS with SOCKS fallback.
	c8 := parseWindowsProxyList("HTTP 127.0.0.1:7890; SOCKS5 127.0.0.1:1080", "")
	if c8 == nil || c8.HTTPProxy != "http://127.0.0.1:7890" || c8.HTTPSProxy != "socks5://127.0.0.1:1080" {
		t.Fatalf("unexpected partial HTTP+SOCKS fallback config: %+v", c8)
	}

	// isLoopbackURL short-circuits local endpoints so WPAD never stalls on localhost/127.0.0.1/::1.
	for _, raw := range []string{"http://127.0.0.1:8080/a", "http://localhost:8080/a", "http://[::1]:8080/a"} {
		u, _ := url.Parse(raw)
		if !isLoopbackURL(u) {
			t.Fatalf("expected %s detected as loopback", raw)
		}
	}
	if gh, _ := url.Parse("https://api.github.com/repos/muidea/workorch/releases/latest"); isLoopbackURL(gh) {
		t.Fatalf("api.github.com must not be treated as loopback")
	}

	// selectWindowsProxyForURL honors both PAC bypass list and env NO_PROXY.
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
