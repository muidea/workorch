package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/muidea/workorch/internal/netproxy"
)

const (
	defaultUpgradeRepo    = "muidea/workorch"
	defaultAPIBaseURL     = "https://api.github.com"
	defaultWebBaseURL     = "https://github.com"
	maxUpgradeBinaryBytes = 200 * 1024 * 1024
)

type upgradeConfig struct {
	Repo            string
	TargetVersion   string
	FromDir         string
	CheckOnly       bool
	Force           bool
	CurrentVersion  string
	TargetPath      string
	GOOS            string
	GOARCH          string
	APIBaseURL      string
	WebBaseURL      string
	DownloadBaseURL string
	HTTPClient      *http.Client
	Out             io.Writer
}

func newUpgradeCmd() *cobra.Command {
	var (
		targetVer string
		checkOnly bool
		force     bool
		repo      string
		fromDir   string
	)
	cmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Check for updates or upgrade workorch to the latest release",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(repo) == "" {
				repo = strings.TrimSpace(os.Getenv("WORKORCH_REPO"))
			}
			return runUpgrade(cmd.Context(), upgradeConfig{
				Repo:           repo,
				TargetVersion:  targetVer,
				FromDir:        fromDir,
				CheckOnly:      checkOnly,
				Force:          force,
				CurrentVersion: version,
				Out:            cmd.OutOrStdout(),
			})
		},
	}
	cmd.Flags().StringVar(&targetVer, "version", "", "Install or upgrade/downgrade to a specific release tag (e.g. v0.2.0)")
	cmd.Flags().BoolVar(&checkOnly, "check", false, "Check for a newer release without modifying the binary")
	cmd.Flags().BoolVar(&force, "force", false, "Reinstall even if the current version matches the target version")
	cmd.Flags().StringVar(&repo, "repo", "", "GitHub repository owner/name (defaults to WORKORCH_REPO or muidea/workorch)")
	cmd.Flags().StringVar(&fromDir, "from-dir", "", "Upgrade from a local release directory containing archives and SHA256SUMS")
	return cmd
}

func cleanupOldWindowsBinary() {
	if runtime.GOOS != "windows" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	target := exe
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		target = resolved
	}
	_ = os.Remove(target + ".old")
}

func normalizeReleaseTag(tag string) string {
	t := strings.TrimSpace(tag)
	t = strings.TrimPrefix(t, "refs/tags/")
	if t != "" && !strings.HasPrefix(t, "v") {
		t = "v" + t
	}
	return t
}

func stripV(tag string) string {
	return strings.TrimPrefix(strings.TrimSpace(tag), "v")
}

func platformArchiveSpec(goos, goarch string) (ext string, binName string, err error) {
	switch goos {
	case "linux", "darwin":
		ext = "tar.gz"
		binName = "workorch"
	case "windows":
		ext = "zip"
		binName = "workorch.exe"
	default:
		return "", "", fmt.Errorf("unsupported operating system: %s", goos)
	}
	switch goarch {
	case "amd64", "arm64":
	default:
		return "", "", fmt.Errorf("unsupported architecture: %s", goarch)
	}
	return ext, binName, nil
}

func runUpgrade(ctx context.Context, cfg upgradeConfig) error {
	if cfg.Repo == "" {
		cfg.Repo = defaultUpgradeRepo
	}
	if cfg.GOOS == "" {
		cfg.GOOS = runtime.GOOS
	}
	if cfg.GOARCH == "" {
		cfg.GOARCH = runtime.GOARCH
	}
	if cfg.APIBaseURL == "" {
		cfg.APIBaseURL = defaultAPIBaseURL
	}
	if cfg.WebBaseURL == "" {
		cfg.WebBaseURL = defaultWebBaseURL
	}
	if cfg.DownloadBaseURL == "" {
		cfg.DownloadBaseURL = defaultWebBaseURL
	}
	if cfg.Out == nil {
		cfg.Out = os.Stdout
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = netproxy.NewHTTPClient(2 * time.Minute)
	}

	ext, binName, err := platformArchiveSpec(cfg.GOOS, cfg.GOARCH)
	if err != nil {
		return err
	}

	var targetTag string
	switch {
	case strings.TrimSpace(cfg.TargetVersion) != "":
		targetTag = normalizeReleaseTag(cfg.TargetVersion)
	case strings.TrimSpace(cfg.FromDir) != "":
		targetTag, err = resolveLatestFromDir(cfg.FromDir, cfg.GOOS, cfg.GOARCH, ext)
		if err != nil {
			return err
		}
	default:
		targetTag, err = resolveLatestReleaseTag(ctx, cfg)
		if err != nil {
			return err
		}
	}

	curNorm := stripV(cfg.CurrentVersion)
	targetNorm := stripV(targetTag)
	sameVersion := curNorm != "" && curNorm == targetNorm

	if cfg.CheckOnly {
		if sameVersion {
			fmt.Fprintf(cfg.Out, "workorch %s is up to date.\n", targetTag)
		} else {
			fmt.Fprintf(cfg.Out, "Update available: %s -> %s (run 'workorch upgrade' to install)\n", cfg.CurrentVersion, targetTag)
		}
		return nil
	}

	if sameVersion && !cfg.Force {
		fmt.Fprintf(cfg.Out, "workorch %s is already up to date.\n", targetTag)
		return nil
	}

	targetPath := strings.TrimSpace(cfg.TargetPath)
	if targetPath == "" {
		exe, eerr := os.Executable()
		if eerr != nil {
			return fmt.Errorf("locate current executable: %w", eerr)
		}
		if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			targetPath = resolved
		} else {
			targetPath = exe
		}
	}

	archiveName := fmt.Sprintf("workorch_%s_%s_%s.%s", targetTag, cfg.GOOS, cfg.GOARCH, ext)
	tmpDir, err := os.MkdirTemp("", "workorch-upgrade-*")
	if err != nil {
		return fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, archiveName)
	sumsPath := filepath.Join(tmpDir, "SHA256SUMS")

	if sameVersion {
		fmt.Fprintf(cfg.Out, "Reinstalling workorch %s (%s/%s)...\n", targetTag, cfg.GOOS, cfg.GOARCH)
	} else {
		fmt.Fprintf(cfg.Out, "Upgrading workorch %s -> %s (%s/%s)...\n", cfg.CurrentVersion, targetTag, cfg.GOOS, cfg.GOARCH)
	}

	if strings.TrimSpace(cfg.FromDir) != "" {
		if err := copyFile(filepath.Join(cfg.FromDir, archiveName), archivePath); err != nil {
			return fmt.Errorf("read local archive: %w", err)
		}
		if err := copyFile(filepath.Join(cfg.FromDir, "SHA256SUMS"), sumsPath); err != nil {
			return fmt.Errorf("read local SHA256SUMS: %w", err)
		}
	} else {
		baseURL := fmt.Sprintf("%s/%s/releases/download/%s", strings.TrimRight(cfg.DownloadBaseURL, "/"), cfg.Repo, targetTag)
		if err := downloadToFile(ctx, cfg.HTTPClient, baseURL+"/"+archiveName, archivePath, cfg.CurrentVersion); err != nil {
			return fmt.Errorf("download %s: %w", archiveName, err)
		}
		if err := downloadToFile(ctx, cfg.HTTPClient, baseURL+"/SHA256SUMS", sumsPath, cfg.CurrentVersion); err != nil {
			return fmt.Errorf("download SHA256SUMS: %w", err)
		}
	}

	expectedSum, err := parseChecksumForFile(sumsPath, archiveName)
	if err != nil {
		return err
	}
	actualSum, err := fileSHA256(archivePath)
	if err != nil {
		return err
	}
	if expectedSum != actualSum {
		return fmt.Errorf("SHA-256 mismatch for %s: expected %s, got %s", archiveName, expectedSum, actualSum)
	}

	extractedPath := filepath.Join(tmpDir, binName)
	if ext == "zip" {
		err = extractBinaryFromZip(archivePath, binName, extractedPath)
	} else {
		err = extractBinaryFromTarGz(archivePath, binName, extractedPath)
	}
	if err != nil {
		return fmt.Errorf("extract %s from %s: %w", binName, archiveName, err)
	}

	if err := replaceExecutable(targetPath, extractedPath, cfg.GOOS); err != nil {
		return fmt.Errorf("replace executable %s: %w", targetPath, err)
	}

	if sameVersion {
		fmt.Fprintf(cfg.Out, "Reinstalled workorch %s at %s\n", targetTag, targetPath)
	} else {
		fmt.Fprintf(cfg.Out, "Upgraded workorch (%s -> %s) at %s\n", cfg.CurrentVersion, targetTag, targetPath)
	}
	return nil
}

func resolveLatestReleaseTag(ctx context.Context, cfg upgradeConfig) (string, error) {
	apiURL := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(cfg.APIBaseURL, "/"), cfg.Repo)
	tag, apiErr := fetchLatestTagFromAPI(ctx, cfg.HTTPClient, apiURL, cfg.CurrentVersion)
	if apiErr == nil && tag != "" {
		return normalizeReleaseTag(tag), nil
	}
	webURL := fmt.Sprintf("%s/%s/releases/latest", strings.TrimRight(cfg.WebBaseURL, "/"), cfg.Repo)
	tag, webErr := fetchLatestTagFromRedirect(ctx, cfg.HTTPClient, webURL, cfg.CurrentVersion)
	if webErr == nil && tag != "" {
		return normalizeReleaseTag(tag), nil
	}
	return "", fmt.Errorf("failed to resolve latest release tag for %s (api: %v; redirect: %v; pass --version <vX.Y.Z> explicitly)", cfg.Repo, apiErr, webErr)
}

func fetchLatestTagFromAPI(ctx context.Context, client *http.Client, apiURL, curVer string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "workorch/"+stripV(curVer))
	req.Header.Set("Accept", "application/vnd.github+json")
	if strings.HasPrefix(apiURL, defaultAPIBaseURL+"/") {
		if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var payload struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", err
	}
	return strings.TrimSpace(payload.TagName), nil
}

func fetchLatestTagFromRedirect(ctx context.Context, baseClient *http.Client, webURL, curVer string) (string, error) {
	noRedirect := *baseClient
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, webURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "workorch/"+stripV(curVer))
	resp, err := noRedirect.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	loc := resp.Header.Get("Location")
	if idx := strings.Index(loc, "/releases/tag/"); idx >= 0 {
		tag := loc[idx+len("/releases/tag/"):]
		if cut := strings.IndexAny(tag, "?#/"); cut >= 0 {
			tag = tag[:cut]
		}
		return strings.TrimSpace(tag), nil
	}
	return "", fmt.Errorf("no release tag in redirect Location %q (HTTP %d)", loc, resp.StatusCode)
}

func resolveLatestFromDir(dir, goos, goarch, ext string) (string, error) {
	sumsPath := filepath.Join(dir, "SHA256SUMS")
	f, err := os.Open(sumsPath)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", sumsPath, err)
	}
	defer f.Close()

	suffix := fmt.Sprintf("_%s_%s.%s", goos, goarch, ext)
	var versions []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		if strings.HasPrefix(name, "workorch_") && strings.HasSuffix(name, suffix) {
			ver := strings.TrimSuffix(strings.TrimPrefix(name, "workorch_"), suffix)
			if ver != "" {
				versions = append(versions, ver)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	if len(versions) == 0 {
		return "", fmt.Errorf("no archive for %s/%s found in %s", goos, goarch, sumsPath)
	}
	sort.Slice(versions, func(i, j int) bool {
		return compareSemver(versions[i], versions[j]) < 0
	})
	return normalizeReleaseTag(versions[len(versions)-1]), nil
}

func compareSemver(a, b string) int {
	pa := parseVersionNums(a)
	pb := parseVersionNums(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return strings.Compare(a, b)
}

func parseVersionNums(v string) [3]int {
	var out [3]int
	clean := stripV(v)
	if cut := strings.IndexAny(clean, "-+"); cut >= 0 {
		clean = clean[:cut]
	}
	parts := strings.Split(clean, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		if n, err := strconv.Atoi(parts[i]); err == nil {
			out[i] = n
		}
	}
	return out
}

func downloadToFile(ctx context.Context, client *http.Client, url, destPath, curVer string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "workorch/"+stripV(curVer))
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	return writeLimitedFile(destPath, resp.Body, 0o600)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func parseChecksumForFile(sumsPath, targetName string) (string, error) {
	f, err := os.Open(sumsPath)
	if err != nil {
		return "", fmt.Errorf("open SHA256SUMS: %w", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		if name == targetName {
			return strings.ToLower(fields[0]), nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("no checksum entry found for %s in SHA256SUMS", targetName)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extractBinaryFromTarGz(archivePath, binName, destPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Base(filepath.Clean(hdr.Name)) == binName && !strings.Contains(hdr.Name, "..") {
			return writeLimitedFile(destPath, tr, 0o755)
		}
	}
	return fmt.Errorf("%s not found in archive", binName)
}

func extractBinaryFromZip(archivePath, binName, destPath string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if !zf.Mode().IsRegular() {
			continue
		}
		if filepath.Base(filepath.Clean(zf.Name)) == binName && !strings.Contains(zf.Name, "..") {
			rc, err := zf.Open()
			if err != nil {
				return err
			}
			werr := writeLimitedFile(destPath, rc, 0o755)
			_ = rc.Close()
			return werr
		}
	}
	return fmt.Errorf("%s not found in archive", binName)
}

func writeLimitedFile(destPath string, r io.Reader, perm os.FileMode) error {
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(r, maxUpgradeBinaryBytes+1))
	if err != nil {
		_ = out.Close()
		return err
	}
	if n > maxUpgradeBinaryBytes {
		_ = out.Close()
		return fmt.Errorf("file exceeds %d byte limit", maxUpgradeBinaryBytes)
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func replaceExecutable(targetPath, extractedPath, goos string) error {
	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".workorch-upgrade-*")
	if err != nil {
		return fmt.Errorf("create staging file in %s (check permissions or run with sudo): %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	src, err := os.Open(extractedPath)
	if err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := io.Copy(tmp, src); err != nil {
		_ = src.Close()
		_ = tmp.Close()
		return err
	}
	_ = src.Close()
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	if goos == "windows" {
		oldPath := targetPath + ".old"
		_ = os.Remove(oldPath)
		hadExisting := false
		if _, err := os.Stat(targetPath); err == nil {
			if err := os.Rename(targetPath, oldPath); err != nil {
				return err
			}
			hadExisting = true
		}
		if err := os.Rename(tmpPath, targetPath); err != nil {
			if hadExisting {
				_ = os.Rename(oldPath, targetPath)
			}
			return err
		}
		cleanupTmp = false
		_ = os.Remove(oldPath)
		return nil
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		return err
	}
	cleanupTmp = false
	return nil
}
