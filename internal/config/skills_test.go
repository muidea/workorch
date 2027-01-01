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

	// Valid symlinked skill dir inside explicit allowed global subtree (~/.skill-hub/repositories) with cycle.
	repoSkillDir := filepath.Join(shHome, "repositories", "skills-repo", "skills", "linked-skill")
	writeSkillFile(t, repoSkillDir, "---\nname: linked-skill\ndescription: Via allowed repo symlink\n---\nbody\n")
	// Arbitrary external dir outside workspace and global skill subtrees MUST be rejected.
	writeSkillFile(t, externalSkill, "---\nname: untrusted-external-skill\ndescription: Outside allowed roots\n---\nbody\n")
	// Overly deep nesting (> maxSkillWalkDepth) MUST be skipped.
	deepDir := filepath.Join(repo, ".agents", "skills")
	for i := 0; i < maxSkillWalkDepth+2; i++ {
		deepDir = filepath.Join(deepDir, "lvl")
	}
	writeSkillFile(t, deepDir, "---\nname: too-deep-skill\ndescription: Exceeds depth cap\n---\nbody\n")

	// Outside non-SKILL.md secret file.
	outsideSecretDir := filepath.Join(tmp, "outside-secret")
	if err := os.MkdirAll(outsideSecretDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideSecretFile := filepath.Join(outsideSecretDir, "id_rsa")
	if err := os.WriteFile(outsideSecretFile, []byte("PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Sibling SKILL.md inside repo to test escaping out of current skill dir.
	otherSkillFile := writeSkillFile(t, filepath.Join(repo, ".agents", "skills", "other-skill"), "---\nname: other-skill\n---\nbody\n")

	if runtime.GOOS != "windows" {
		subSkills := filepath.Join(sub, ".agents", "skills")
		if err := os.MkdirAll(subSkills, 0o755); err != nil {
			t.Fatal(err)
		}
		// Allowed symlinked dir into ~/.skill-hub/repositories with self-cycle.
		if err := os.Symlink(repoSkillDir, filepath.Join(subSkills, "linked-skill")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(repoSkillDir, filepath.Join(repoSkillDir, "loop")); err != nil {
			t.Fatal(err)
		}
		// Disallowed symlinked dir pointing to arbitrary external directory.
		if err := os.Symlink(externalSkill, filepath.Join(subSkills, "untrusted-external")); err != nil {
			t.Fatal(err)
		}
		// Disallowed symlinked dir pointing to denied path.
		if err := os.Symlink(filepath.Join(deniedDir, "secret-skill"), filepath.Join(subSkills, "denied-link")); err != nil {
			t.Fatal(err)
		}
		// Disallowed symlinked SKILL.md pointing to non-SKILL.md host secret file.
		badFileSkillDir := filepath.Join(subSkills, "secret-file-link")
		if err := os.MkdirAll(badFileSkillDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideSecretFile, filepath.Join(badFileSkillDir, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
		// Disallowed symlinked SKILL.md escaping current skill dir to sibling SKILL.md.
		escapeSkillDir := filepath.Join(subSkills, "escape-skill-link")
		if err := os.MkdirAll(escapeSkillDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(otherSkillFile, filepath.Join(escapeSkillDir, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
		// Allowed in-skill-dir symlinked SKILL.md pointing to nested SKILL.md inside the same skill dir.
		inDirSkill := filepath.Join(subSkills, "in-dir-link")
		inDirTarget := writeSkillFile(t, filepath.Join(inDirSkill, "inner"), "---\nname: in-dir-link\ndescription: Safe in-dir symlink\n---\nbody\n")
		if err := os.Symlink(inDirTarget, filepath.Join(inDirSkill, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
		// Disallowed symlinked .agents/skills root pointing to $HOME, shHome, and arbitrary external dir.
		for name, target := range map[string]string{
			"root-to-shhome":   shHome,
			"root-to-external": externalSkill,
		} {
			rootWS := filepath.Join(tmp, name)
			if err := os.MkdirAll(filepath.Join(rootWS, ".agents"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(rootWS, ".agents", "skills")); err != nil {
				t.Fatal(err)
			}
			got := DiscoverSkillsWithRoots(rootWS, nil, nil)
			for _, sk := range got {
				if sk.Scope == SkillScopeProject {
					t.Fatalf("symlinked .agents/skills root %s -> %s must be rejected, got %+v", name, target, got)
				}
			}
		}
		if userHome, herr := os.UserHomeDir(); herr == nil && userHome != "" {
			rootWS := filepath.Join(tmp, "root-to-home")
			if err := os.MkdirAll(filepath.Join(rootWS, ".agents"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(userHome, filepath.Join(rootWS, ".agents", "skills")); err != nil {
				t.Fatal(err)
			}
			got := DiscoverSkillsWithRoots(rootWS, nil, nil)
			for _, sk := range got {
				if sk.Scope == SkillScopeProject {
					t.Fatalf("symlinked .agents/skills root -> $HOME must be rejected, got %+v", got)
				}
			}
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
	if _, ok := byName["untrusted-external-skill"]; ok {
		t.Fatalf("untrusted external symlinked skill dir must be rejected: %+v", skills)
	}
	if _, ok := byName["too-deep-skill"]; ok {
		t.Fatalf("skill exceeding maxSkillWalkDepth must be skipped: %+v", skills)
	}
	if runtime.GOOS != "windows" {
		if sk, ok := byName["linked-skill"]; !ok || sk.Scope != SkillScopeProject {
			t.Fatalf("expected symlinked dir inside ~/.skill-hub/repositories discovered, got %+v", sk)
		}
		if sk, ok := byName["in-dir-link"]; !ok || sk.Scope != SkillScopeProject {
			t.Fatalf("expected in-skill-dir symlinked SKILL.md allowed, got %+v", sk)
		}
		if _, ok := byName["secret-file-link"]; ok {
			t.Fatalf("symlinked SKILL.md to non-SKILL.md file must be rejected: %+v", skills)
		}
		if _, ok := byName["escape-skill-link"]; ok {
			t.Fatalf("symlinked SKILL.md escaping current skill dir must be rejected: %+v", skills)
		}
	}

	// Read-only roots must only contain each skill's Dir, never /, $HOME, WORKORCH_HOME, SKILL_HUB_HOME, or non-SKILL.md entries.
	userHome, _ := os.UserHomeDir()
	injected := append([]Skill{
		{Name: "bad-non-skill", Path: outsideSecretFile, Dir: outsideSecretDir},
		{Name: "bad-root", Path: "/SKILL.md", Dir: "/"},
		{Name: "bad-whome", Path: filepath.Join(home, "SKILL.md"), Dir: home},
		{Name: "bad-shhome", Path: filepath.Join(shHome, "SKILL.md"), Dir: shHome},
	}, skills...)
	if userHome != "" {
		injected = append(injected, Skill{Name: "bad-home", Path: filepath.Join(userHome, "SKILL.md"), Dir: userHome})
	}
	roRoots := SkillReadOnlyRoots(injected)
	forbidden := map[string]struct{}{
		filepath.Clean("/"):              {},
		filepath.Clean(home):             {},
		filepath.Clean(shHome):           {},
		filepath.Clean(outsideSecretDir): {},
	}
	if realSHHome, err := filepath.EvalSymlinks(shHome); err == nil {
		forbidden[filepath.Clean(realSHHome)] = struct{}{}
	}
	if realHome, err := filepath.EvalSymlinks(home); err == nil {
		forbidden[filepath.Clean(realHome)] = struct{}{}
	}
	if userHome != "" {
		forbidden[filepath.Clean(userHome)] = struct{}{}
		if realUserHome, err := filepath.EvalSymlinks(userHome); err == nil {
			forbidden[filepath.Clean(realUserHome)] = struct{}{}
		}
	}
	for _, r := range roRoots {
		if _, bad := forbidden[filepath.Clean(r)]; bad {
			t.Fatalf("unsafe dir %s must NEVER be added to readOnlyRoots: %v", r, roRoots)
		}
	}
}

func TestDiscoverSkillsNonGitWorkspaceDoesNotEscapeUpward(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("WORKORCH_HOME", filepath.Join(tmp, "w-home"))
	t.Setenv("SKILL_HUB_HOME", filepath.Join(tmp, "sh-home"))

	parent := filepath.Join(tmp, "parent")
	work := filepath.Join(parent, "sandbox", "work")
	writeSkillFile(t, filepath.Join(parent, ".agents", "skills", "parent-skill"), "---\nname: parent-skill\n---\nbody\n")
	writeSkillFile(t, filepath.Join(work, ".agents", "skills", "local-skill"), "---\nname: local-skill\n---\nbody\n")

	skills := DiscoverSkillsWithRoots(work, nil, nil)
	if len(skills) != 1 || skills[0].Name != "local-skill" {
		t.Fatalf("expected non-Git workspace to discover ONLY local-skill, got %+v", skills)
	}
}

func TestIsDeniedResolvedWindowsCaseInsensitive(t *testing.T) {
	prefix := filepath.VolumeName(t.TempDir()) + string(filepath.Separator)
	denied := []string{filepath.Join(prefix, "Repo", "Runtime")}
	if !isDeniedResolvedOS("windows", filepath.Join(strings.ToLower(prefix), "repo", "runtime"), denied) {
		t.Fatal("expected exact Windows case-insensitive match (rel == '.') to be denied")
	}
	if !isDeniedResolvedOS("windows", filepath.Join(strings.ToUpper(prefix), "REPO", "RUNTIME", "ssh", "id_rsa"), denied) {
		t.Fatal("expected descendant Windows case-insensitive match to be denied")
	}
	if isDeniedResolvedOS("windows", filepath.Join(strings.ToLower(prefix), "repo", "runtime2", "ok"), denied) {
		t.Fatal("expected sibling prefix runtime2 NOT to be denied")
	}
	// Go's filepath.Rel is always case-insensitive on Windows hosts regardless of goos.
	if runtime.GOOS != "windows" {
		if isDeniedResolvedOS("linux", filepath.Join(prefix, "repo", "runtime", "ssh"), denied) {
			t.Fatal("expected Linux matching to remain case-sensitive")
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

func TestSkillHubClientPropagatesContextCanceled(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stdout []byte
		stderr []byte
		syncOp bool
	}{
		{
			name:   "status-stderr-killed",
			stderr: []byte("boom stderr"),
		},
		{
			name:   "status-project-not-found-killed",
			stdout: []byte(`{"command_error":{"code":"PROJECT_NOT_FOUND","message":"not found"}}`),
		},
		{
			name:   "sync-project-not-found-killed",
			stdout: []byte(`{"command_error":{"code":"PROJECT_NOT_FOUND","message":"not found"}}`),
			syncOp: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			client := &SkillHubClient{
				BinaryPath: "/fake/skill-hub",
				RunCmd: func(_ context.Context, _, _ string, _ ...string) ([]byte, []byte, error) {
					cancel()
					return tc.stdout, tc.stderr, errors.New("signal: killed")
				},
			}
			var err error
			if tc.syncOp {
				_, err = client.Sync(ctx, false)
			} else {
				_, err = client.Status(ctx, false)
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context.Canceled, got %v", err)
			}
		})
	}
}
