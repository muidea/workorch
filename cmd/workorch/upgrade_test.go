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
	"sync/atomic"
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

func clearProxyEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
}

func TestUpgradeRoutesThroughProxyEndToEnd(t *testing.T) {
	var sawTarget atomic.Value
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawTarget.Store(r.RequestURI)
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
	clearProxyEnv(t)
	t.Setenv("HTTP_PROXY", pu.String())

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
	if got, _ := sawTarget.Load().(string); !strings.Contains(got, "http://upgrade.example.test/repos/muidea/workorch/releases/latest") {
		t.Fatalf("expected request routed via HTTP proxy, saw RequestURI=%q", got)
	}
	if !strings.Contains(out.String(), "Update available: v0.3.0 -> v0.9.9") {
		t.Fatalf("unexpected output: %q", out.String())
	}
}
