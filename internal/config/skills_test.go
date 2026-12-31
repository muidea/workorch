package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func writeSkillFile(t *testing.T, dir, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiscoverSkillsPrioritySymlinkMultiRootAndDenied(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "workorch-home")
	shHome := filepath.Join(tmp, "skill-hub-home")
	t.Setenv("WORKORCH_HOME", home)
	t.Setenv("SKILL_HUB_HOME", shHome)

	repo := filepath.Join(tmp, "repo")
	sub := filepath.Join(repo, "sub")
	dataRepo := filepath.Join(tmp, "data-repo")
	deniedDir := filepath.Join(tmp, "denied-skills")
	externalSkill := filepath.Join(tmp, "external-skill")
	for _, d := range []string{filepath.Join(repo, ".git"), sub, filepath.Join(dataRepo, ".git"), deniedDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Global skills (lowest priority: skill-hub < workorch < project).
	writeSkillFile(t, filepath.Join(shHome, "global", "skills", "shared-skill"), "---\nname: shared-skill\ndescription: From skill-hub global\nmetadata:\n  version: \"1.0.0\"\n---\nbody\n")
	writeSkillFile(t, filepath.Join(shHome, "global", "skills", "hub-only"), "---\nname: hub-only\ndescription: Hub global only\nmetadata:\n  version: \"2.3.4\"\n---\nbody\n")
	// Secret config file inside ~/.skill-hub MUST never enter read-only roots.
	if err := os.WriteFile(filepath.Join(shHome, "config.yaml"), []byte("git_token: secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Hidden and backup dirs must be skipped.
	writeSkillFile(t, filepath.Join(shHome, "global", "skills", ".hidden-skill"), "---\nname: hidden-skill\n---\nbody\n")
	writeSkillFile(t, filepath.Join(shHome, "global", "skills", "hub-only.skill-hub-backup.20260803"), "---\nname: backup-skill\n---\nbody\n")

	// WorkOrch global skill overrides skill-hub global.
	writeSkillFile(t, filepath.Join(home, "skills", "shared-skill"), "---\nname: shared-skill\ndescription: From workorch global\n---\nbody\n")

	// Repo root skill overrides global.
	writeSkillFile(t, filepath.Join(repo, ".agents", "skills", "shared-skill"), "---\nname: shared-skill\ndescription: From repo root\n---\nbody\n")
	// Allowed root skill discovered.
	writeSkillFile(t, filepath.Join(dataRepo, ".agents", "skills", "data-skill"), "---\nname: data-skill\ndescription: From data repo\n---\nbody\n")
	// Denied skill excluded.
	writeSkillFile(t, filepath.Join(deniedDir, "secret-skill"), "---\nname: secret-skill\n---\nbody\n")

	// Symlinked skill dir with a cycle back to itself (non-Windows).
	writeSkillFile(t, externalSkill, "---\nname: linked-skill\ndescription: Via symlink dir\n---\nbody\n")
	if runtime.GOOS != "windows" {
		if err := os.Symlink(externalSkill, filepath.Join(sub, ".agents", "skills", "linked-skill")); err != nil {
			// Parent directory doesn't exist yet; create it first.
			if merr := os.MkdirAll(filepath.Join(sub, ".agents", "skills"), 0o755); merr != nil {
				t.Fatal(merr)
			}
			if serr := os.Symlink(externalSkill, filepath.Join(sub, ".agents", "skills", "linked-skill")); serr != nil {
				t.Fatal(serr)
			}
		}
		if err := os.Symlink(externalSkill, filepath.Join(externalSkill, "loop")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(deniedDir, "secret-skill"), filepath.Join(sub, ".agents", "skills", "denied-link")); err != nil {
			t.Fatal(err)
		}
	}

	skills := DiscoverSkillsWithRoots(sub, []string{dataRepo}, []string{deniedDir})
	byName := make(map[string]Skill, len(skills))
	for _, sk := range skills {
		byName[sk.Name] = sk
	}

	if sk, ok := byName["shared-skill"]; !ok || sk.Scope != SkillScopeProject || sk.Description != "From repo root" {
		t.Fatalf("expected repo root shared-skill to win, got %+v (all=%+v)", sk, skills)
	}
	if sk, ok := byName["hub-only"]; !ok || sk.Scope != SkillScopeGlobal || sk.Version != "2.3.4" {
		t.Fatalf("expected hub-only global v2.3.4, got %+v", sk)
	}
	if sk, ok := byName["data-skill"]; !ok || sk.Scope != SkillScopeProject {
		t.Fatalf("expected data-skill from allowedRoots, got %+v", sk)
	}
	if _, ok := byName["hidden-skill"]; ok {
		t.Fatalf("hidden skill must be skipped: %+v", skills)
	}
	if _, ok := byName["backup-skill"]; ok {
		t.Fatalf("skill-hub backup dir must be skipped: %+v", skills)
	}
	if _, ok := byName["secret-skill"]; ok {
		t.Fatalf("denied skill must be skipped: %+v", skills)
	}
	if runtime.GOOS != "windows" {
		if sk, ok := byName["linked-skill"]; !ok || sk.Scope != SkillScopeProject {
			t.Fatalf("expected symlinked dir skill discovered, got %+v", sk)
		}
	}

	// Read-only roots must only contain each skill's Dir, never shHome root.
	roRoots := SkillReadOnlyRoots(skills)
	realSHHome, _ := filepath.EvalSymlinks(shHome)
	if realSHHome == "" {
		realSHHome = filepath.Clean(shHome)
	}
	for _, r := range roRoots {
		if filepath.Clean(r) == filepath.Clean(realSHHome) || filepath.Clean(r) == filepath.Clean(shHome) {
			t.Fatalf("skill-hub root %s must NEVER be added to readOnlyRoots: %v", r, roRoots)
		}
	}
}

func TestParseSkillHeaderMultilineYAMLVersionAndBOM(t *testing.T) {
	tmp := t.TempDir()

	pFolded := writeSkillFile(t, filepath.Join(tmp, "folded-skill"), "\uFEFF---\nname: \"folded-skill\"\ndescription: >-\n  First line of description\n  and second line.\nmetadata:\n  version: \"1.4.2\"\n  author: tester\n---\nBody\n")
	sk, ok := parseSkillHeader(pFolded)
	if !ok || sk.Name != "folded-skill" || sk.Version != "1.4.2" || sk.Description != "First line of description and second line." {
		t.Fatalf("unexpected folded skill header: ok=%v sk=%+v", ok, sk)
	}

	pLiteral := writeSkillFile(t, filepath.Join(tmp, "literal-skill"), "---\ndescription: |\n  Line A\n  Line B\nversion: '3.0.1'\n---\nBody\n")
	sk2, ok := parseSkillHeader(pLiteral)
	if !ok || sk2.Name != "literal-skill" || sk2.Version != "3.0.1" || sk2.Description != "Line A Line B" {
		t.Fatalf("unexpected literal skill header: ok=%v sk=%+v", ok, sk2)
	}

	pQuoted := writeSkillFile(t, filepath.Join(tmp, "quoted-skill"), "---\nname: 'quoted-skill'\ndescription: \"Has \\\"quotes\\\" inside\"\n---\nBody\n")
	sk3, ok := parseSkillHeader(pQuoted)
	if !ok || sk3.Name != "quoted-skill" || sk3.Description != `Has "quotes" inside` {
		t.Fatalf("unexpected quoted skill header: ok=%v sk=%+v", ok, sk3)
	}
}

func TestSkillHubClientCommandsAndErrorHandling(t *testing.T) {
	var calls [][]string
	c := &SkillHubClient{
		BinaryPath: "/usr/local/bin/skill-hub",
		CWD:        "/ws",
		RunCmd: func(_ context.Context, _ string, _ string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, append([]string(nil), args...))
			key := strings.Join(args, " ")
			switch {
			case key == "--version":
				return []byte("skill-hub version 0.14.2\nextra\n"), nil, nil
			case key == "status --json":
				return []byte(`{"command_error":{"code":"PROJECT_NOT_FOUND","message":"not found"}}`), nil, errors.New("exit 1")
			case key == "status --global --json":
				return []byte(`{"global_path":"/h/.skill-hub/global/skills","agents":[{"name":"claude"}],"items":[{"skill_id":"demo","agent":"claude","status":"synced","version":"1.2.0","source_repository":"skills-repo"}]}`), nil, nil
			case key == "list --pattern=go* --json":
				return []byte(`{"items":[{"id":"go-dev","version":"2.0.0","repository":"skills-repo","description":"Go patterns"}]}`), nil, nil
			case key == "use demo --non-interactive --json" || key == "apply --pattern=demo --json":
				return []byte(`{}`), nil, nil
			case key == "remove demo --yes --json --global":
				return []byte(`{}`), nil, nil
			case key == "repo sync --json":
				return []byte(`{}`), nil, nil
			case key == "apply --json":
				return []byte(`{"command_error":{"code":"PROJECT_NOT_FOUND","message":"not registered"}}`), nil, errors.New("exit 1")
			default:
				return nil, []byte("unexpected args: " + key), errors.New("unexpected")
			}
		},
	}

	ctx := context.Background()
	if v, err := c.Version(ctx); err != nil || v != "skill-hub version 0.14.2" {
		t.Fatalf("unexpected version: %q err=%v", v, err)
	}
	if s, err := c.Status(ctx, false); err != nil || !strings.Contains(s, "skill-hub init") {
		t.Fatalf("expected PROJECT_NOT_FOUND hint, got %q err=%v", s, err)
	}
	if s, err := c.Status(ctx, true); err != nil || !strings.Contains(s, "demo [synced v1.2.0") {
		t.Fatalf("unexpected global status: %q err=%v", s, err)
	}
	if s, err := c.ListAvailable(ctx, "go*"); err != nil || !strings.Contains(s, "go-dev [v2.0.0, skills-repo]") {
		t.Fatalf("unexpected list output: %q err=%v", s, err)
	}
	if s, err := c.UseAndApply(ctx, "demo", false); err != nil || !strings.Contains(s, "Enabled and applied") {
		t.Fatalf("unexpected use+apply output: %q err=%v", s, err)
	}
	if s, err := c.Remove(ctx, "demo", true); err != nil || !strings.Contains(s, "Removed skill") {
		t.Fatalf("unexpected remove output: %q err=%v", s, err)
	}
	if s, err := c.Sync(ctx, false); err != nil || !strings.Contains(s, "Synced skill-hub repositories") {
		t.Fatalf("unexpected sync output: %q err=%v", s, err)
	}

	// Guard against flag injection / traversal and never run push.
	for _, bad := range []string{"", "--force", "../evil", "a b"} {
		if _, err := c.UseAndApply(ctx, bad, false); err == nil {
			t.Fatalf("expected invalid skill ID %q rejected", bad)
		}
		if _, err := c.Remove(ctx, bad, false); err == nil {
			t.Fatalf("expected invalid skill ID %q rejected", bad)
		}
	}
	for _, argv := range calls {
		for _, tok := range argv {
			if tok == "push" || tok == "--force" {
				t.Fatalf("bridge must never pass push or --force: %v", calls)
			}
		}
	}
	wantUse := []string{"use", "demo", "--non-interactive", "--json"}
	if !reflect.DeepEqual(calls[4], wantUse) {
		t.Fatalf("unexpected use args: got %v want %v", calls[4], wantUse)
	}

	// Missing binary returns actionable install URL.
	missing := &SkillHubClient{BinaryPath: ""}
	if _, err := missing.Status(ctx, false); err == nil || !strings.Contains(err.Error(), SkillHubRepoURL) {
		t.Fatalf("expected missing binary hint with repo URL, got %v", err)
	}
}
