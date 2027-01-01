package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	// SkillHubRepoURL is the upstream repository for skill-hub.
	SkillHubRepoURL = "https://github.com/muidea/skill-hub"
	// SkillHubInstallHint provides the official installer command.
	SkillHubInstallHint = "curl -s https://raw.githubusercontent.com/muidea/skill-hub/master/scripts/install-latest.sh | bash"

	defaultSkillHubTimeout = 30 * time.Second
)

// FindSkillHubBinary locates the skill-hub executable using WORKORCH_SKILL_HUB_BIN,
// PATH, and standard user install locations.
func FindSkillHubBinary() string {
	if override := strings.TrimSpace(os.Getenv("WORKORCH_SKILL_HUB_BIN")); override != "" {
		if isExecutableFile(override) {
			return override
		}
		return ""
	}
	if p, err := exec.LookPath("skill-hub"); err == nil && p != "" {
		return p
	}
	var candidates []string
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		if runtime.GOOS == "windows" {
			candidates = append(candidates, filepath.Join(home, ".local", "bin", "skill-hub.exe"))
		} else {
			candidates = append(candidates, filepath.Join(home, ".local", "bin", "skill-hub"))
		}
	}
	if runtime.GOOS == "windows" {
		if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
			candidates = append(candidates, filepath.Join(localAppData, "Programs", "skill-hub", "skill-hub.exe"))
		}
	}
	for _, c := range candidates {
		if isExecutableFile(c) {
			return c
		}
	}
	return ""
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode().Perm()&0o111 != 0
}

// SkillHubClient is a lightweight CLI bridge to skill-hub. It never executes
// remote push commands automatically.
type SkillHubClient struct {
	BinaryPath string
	CWD        string
	Timeout    time.Duration
	RunCmd     func(ctx context.Context, bin, dir string, args ...string) (stdout, stderr []byte, err error)
}

// NewSkillHubClient creates a client rooted at cwd using the discovered skill-hub binary.
func NewSkillHubClient(cwd string) *SkillHubClient {
	return &SkillHubClient{
		BinaryPath: FindSkillHubBinary(),
		CWD:        cwd,
		Timeout:    defaultSkillHubTimeout,
		RunCmd:     defaultSkillHubRunner,
	}
}

// Available reports whether a skill-hub executable was found.
func (c *SkillHubClient) Available() bool {
	return c != nil && strings.TrimSpace(c.BinaryPath) != ""
}

func (c *SkillHubClient) notFoundError() error {
	return fmt.Errorf("skill-hub is not installed or not found in PATH.\nInstall from %s:\n  %s\nOr set WORKORCH_SKILL_HUB_BIN to the executable path",
		SkillHubRepoURL, SkillHubInstallHint)
}

func defaultSkillHubRunner(ctx context.Context, bin, dir string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	if strings.TrimSpace(dir) != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func (c *SkillHubClient) exec(ctx context.Context, args ...string) ([]byte, []byte, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if !c.Available() {
		return nil, nil, c.notFoundError()
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultSkillHubTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	runner := c.RunCmd
	if runner == nil {
		runner = defaultSkillHubRunner
	}
	stdout, stderr, err := runner(runCtx, c.BinaryPath, c.CWD, args...)
	if err != nil && ctx != nil && ctx.Err() != nil {
		return stdout, stderr, ctx.Err()
	}
	return stdout, stderr, err
}

type skillHubCommandError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type skillHubErrorEnvelope struct {
	CommandError *skillHubCommandError `json:"command_error"`
}

func extractSkillHubError(stdout []byte) *skillHubCommandError {
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	var env skillHubErrorEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil
	}
	return env.CommandError
}

func formatExecFailure(action string, stdout, stderr []byte, err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if cerr := extractSkillHubError(stdout); cerr != nil {
		if cerr.Code != "" {
			return fmt.Errorf("skill-hub %s failed [%s]: %s", action, cerr.Code, cerr.Message)
		}
		return fmt.Errorf("skill-hub %s failed: %s", action, cerr.Message)
	}
	detail := strings.TrimSpace(string(stderr))
	if detail == "" {
		detail = strings.TrimSpace(string(stdout))
	}
	if detail != "" {
		return fmt.Errorf("skill-hub %s failed: %s", action, detail)
	}
	return fmt.Errorf("skill-hub %s failed: %w", action, err)
}

func validateSkillID(id string) error {
	s := strings.TrimSpace(id)
	if s == "" {
		return fmt.Errorf("skill ID must not be empty")
	}
	if strings.HasPrefix(s, "-") {
		return fmt.Errorf("invalid skill ID %q: must not start with '-'", id)
	}
	if strings.HasPrefix(s, "/") || strings.Contains(s, `\`) || strings.Contains(s, "..") {
		return fmt.Errorf("invalid skill ID %q: path traversal is not allowed", id)
	}
	if strings.ContainsAny(s, " \t\r\n\x00") {
		return fmt.Errorf("invalid skill ID %q: whitespace or control characters are not allowed", id)
	}
	return nil
}

// Version returns the first line of `skill-hub --version`.
func (c *SkillHubClient) Version(ctx context.Context) (string, error) {
	stdout, stderr, err := c.exec(ctx, "--version")
	if err != nil {
		return "", formatExecFailure("--version", stdout, stderr, err)
	}
	out := strings.TrimSpace(string(stdout))
	if out == "" {
		out = strings.TrimSpace(string(stderr))
	}
	if line, _, ok := strings.Cut(out, "\n"); ok {
		out = strings.TrimSpace(line)
	}
	return out, nil
}

type skillHubStatusResponse struct {
	Scope      string `json:"scope"`
	GlobalPath string `json:"global_path"`
	Agents     []struct {
		Name      string `json:"name"`
		SkillsDir string `json:"skills_dir"`
		Detected  bool   `json:"detected"`
	} `json:"agents"`
	Items []struct {
		SkillID          string `json:"skill_id"`
		ID               string `json:"id"`
		Agent            string `json:"agent"`
		Status           string `json:"status"`
		Version          string `json:"version"`
		SourceRepository string `json:"source_repository"`
		Reason           string `json:"reason"`
	} `json:"items"`
	CommandError *skillHubCommandError `json:"command_error"`
}

// Status invokes `skill-hub status [--global] --json` and formats a concise summary.
func (c *SkillHubClient) Status(ctx context.Context, global bool) (string, error) {
	args := []string{"status"}
	if global {
		args = append(args, "--global")
	}
	args = append(args, "--json")

	stdout, stderr, err := c.exec(ctx, args...)
	if errors.Is(err, context.Canceled) {
		return "", context.Canceled
	}
	if cerr := extractSkillHubError(stdout); cerr != nil {
		if !global && cerr.Code == "PROJECT_NOT_FOUND" {
			return "Project is not registered in skill-hub yet.\nRun `skill-hub init` in this workspace to manage project skills, or use `/skills status --global`.", nil
		}
		return "", formatExecFailure("status", stdout, stderr, err)
	}
	if err != nil {
		return "", formatExecFailure("status", stdout, stderr, err)
	}
	var resp skillHubStatusResponse
	if jerr := json.Unmarshal(bytes.TrimSpace(stdout), &resp); jerr != nil {
		return strings.TrimSpace(string(stdout)), nil
	}
	if resp.CommandError != nil {
		if !global && resp.CommandError.Code == "PROJECT_NOT_FOUND" {
			return "Project is not registered in skill-hub yet.\nRun `skill-hub init` in this workspace to manage project skills, or use `/skills status --global`.", nil
		}
		return "", fmt.Errorf("skill-hub status failed [%s]: %s", resp.CommandError.Code, resp.CommandError.Message)
	}

	scopeLabel := "project"
	if global {
		scopeLabel = "global"
	}
	var lines []string
	header := fmt.Sprintf("skill-hub status (%s):", scopeLabel)
	if global && resp.GlobalPath != "" {
		header += " " + resp.GlobalPath
	}
	lines = append(lines, header)
	if global && len(resp.Agents) > 0 {
		var agents []string
		for _, a := range resp.Agents {
			agents = append(agents, a.Name)
		}
		lines = append(lines, "  agents: "+strings.Join(agents, ", "))
	}
	if len(resp.Items) == 0 {
		lines = append(lines, "  (no enabled skills)")
		return strings.Join(lines, "\n"), nil
	}
	for _, it := range resp.Items {
		id := it.SkillID
		if id == "" {
			id = it.ID
		}
		meta := it.Status
		if it.Version != "" {
			meta += " v" + it.Version
		}
		if it.Agent != "" {
			meta += " agent=" + it.Agent
		}
		if it.SourceRepository != "" {
			meta += " repo=" + it.SourceRepository
		}
		lines = append(lines, fmt.Sprintf("  - %s [%s]", id, meta))
	}
	return strings.Join(lines, "\n"), nil
}

type skillHubListResponse struct {
	Items []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
		Repository  string `json:"repository"`
	} `json:"items"`
	CommandError *skillHubCommandError `json:"command_error"`
}

// ListAvailable invokes `skill-hub list [--pattern=<pattern>] --json`.
func (c *SkillHubClient) ListAvailable(ctx context.Context, pattern string) (string, error) {
	args := []string{"list"}
	if p := strings.TrimSpace(pattern); p != "" {
		if strings.ContainsAny(p, "\r\n\x00") {
			return "", fmt.Errorf("invalid pattern %q", pattern)
		}
		args = append(args, "--pattern="+p)
	}
	args = append(args, "--json")

	stdout, stderr, err := c.exec(ctx, args...)
	if err != nil {
		return "", formatExecFailure("list", stdout, stderr, err)
	}
	if cerr := extractSkillHubError(stdout); cerr != nil {
		return "", formatExecFailure("list", stdout, stderr, err)
	}
	var resp skillHubListResponse
	if jerr := json.Unmarshal(bytes.TrimSpace(stdout), &resp); jerr != nil {
		return strings.TrimSpace(string(stdout)), nil
	}
	if len(resp.Items) == 0 {
		if strings.TrimSpace(pattern) != "" {
			return fmt.Sprintf("No skills matched pattern %q in skill-hub repositories.", pattern), nil
		}
		return "No skills found in skill-hub repositories.", nil
	}
	lines := make([]string, 0, len(resp.Items)+1)
	lines = append(lines, fmt.Sprintf("Available skills in skill-hub (%d):", len(resp.Items)))
	for _, it := range resp.Items {
		id := it.ID
		if id == "" {
			id = it.Name
		}
		var meta []string
		if it.Version != "" {
			meta = append(meta, "v"+it.Version)
		}
		if it.Repository != "" {
			meta = append(meta, it.Repository)
		}
		head := id
		if len(meta) > 0 {
			head += " [" + strings.Join(meta, ", ") + "]"
		}
		desc := strings.Join(strings.Fields(it.Description), " ")
		if runes := []rune(desc); len(runes) > 100 {
			desc = string(runes[:97]) + "..."
		}
		if desc != "" {
			lines = append(lines, fmt.Sprintf("  - %s: %s", head, desc))
		} else {
			lines = append(lines, fmt.Sprintf("  - %s", head))
		}
	}
	return strings.Join(lines, "\n"), nil
}

// UseAndApply enables a skill via `skill-hub use` and materializes it via `skill-hub apply`.
func (c *SkillHubClient) UseAndApply(ctx context.Context, id string, global bool) (string, error) {
	if err := validateSkillID(id); err != nil {
		return "", err
	}
	useArgs := []string{"use", id, "--non-interactive", "--json"}
	if global {
		useArgs = append(useArgs, "--global")
	}
	stdout, stderr, err := c.exec(ctx, useArgs...)
	if errors.Is(err, context.Canceled) {
		return "", context.Canceled
	}
	if cerr := extractSkillHubError(stdout); cerr != nil {
		return "", formatExecFailure("use", stdout, stderr, err)
	}
	if err != nil {
		return "", formatExecFailure("use", stdout, stderr, err)
	}

	applyArgs := []string{"apply", "--pattern=" + id, "--json"}
	if global {
		applyArgs = append(applyArgs, "--global")
	}
	stdout, stderr, err = c.exec(ctx, applyArgs...)
	if errors.Is(err, context.Canceled) {
		return "", context.Canceled
	}
	if cerr := extractSkillHubError(stdout); cerr != nil {
		return "", formatExecFailure("apply", stdout, stderr, err)
	}
	if err != nil {
		return "", formatExecFailure("apply", stdout, stderr, err)
	}

	scopeLabel := "project (.agents/skills)"
	if global {
		scopeLabel = "global (~/.skill-hub/global/skills)"
	}
	return fmt.Sprintf("Enabled and applied skill %q (%s).", id, scopeLabel), nil
}

// Remove disables and deletes a skill-hub-managed skill using `skill-hub remove --yes`.
// It intentionally never passes --force.
func (c *SkillHubClient) Remove(ctx context.Context, id string, global bool) (string, error) {
	if err := validateSkillID(id); err != nil {
		return "", err
	}
	args := []string{"remove", id, "--yes", "--json"}
	if global {
		args = append(args, "--global")
	}
	stdout, stderr, err := c.exec(ctx, args...)
	if errors.Is(err, context.Canceled) {
		return "", context.Canceled
	}
	if cerr := extractSkillHubError(stdout); cerr != nil {
		return "", formatExecFailure("remove", stdout, stderr, err)
	}
	if err != nil {
		return "", formatExecFailure("remove", stdout, stderr, err)
	}
	scopeLabel := "project"
	if global {
		scopeLabel = "global"
	}
	return fmt.Sprintf("Removed skill %q (%s).", id, scopeLabel), nil
}

// Sync runs `skill-hub repo sync --json` and then refreshes applied copies via
// `skill-hub apply [--global] --json`. It never pushes to remotes.
func (c *SkillHubClient) Sync(ctx context.Context, global bool) (string, error) {
	stdout, stderr, err := c.exec(ctx, "repo", "sync", "--json")
	if errors.Is(err, context.Canceled) {
		return "", context.Canceled
	}
	if cerr := extractSkillHubError(stdout); cerr != nil {
		return "", formatExecFailure("repo sync", stdout, stderr, err)
	}
	if err != nil {
		return "", formatExecFailure("repo sync", stdout, stderr, err)
	}

	applyArgs := []string{"apply", "--json"}
	if global {
		applyArgs = []string{"apply", "--global", "--json"}
	}
	stdout, stderr, err = c.exec(ctx, applyArgs...)
	if errors.Is(err, context.Canceled) {
		return "", context.Canceled
	}
	if cerr := extractSkillHubError(stdout); cerr != nil {
		if !global && cerr.Code == "PROJECT_NOT_FOUND" {
			return "Synced skill-hub repositories. Project is not registered in skill-hub yet (skipped project apply).", nil
		}
		return "", formatExecFailure("apply", stdout, stderr, err)
	}
	if err != nil {
		return "", formatExecFailure("apply", stdout, stderr, err)
	}
	scopeLabel := "project"
	if global {
		scopeLabel = "global"
	}
	return fmt.Sprintf("Synced skill-hub repositories and refreshed %s skills.", scopeLabel), nil
}
