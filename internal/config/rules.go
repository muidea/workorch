package config

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const maxSkillWalkDepth = 8

// RuleDoc represents a loaded AGENTS.md or CLAUDE.md instruction file.
type RuleDoc struct {
	Path    string
	Content string
}

// SkillScope distinguishes project-local skills from machine-global skills.
type SkillScope string

const (
	SkillScopeProject SkillScope = "project"
	SkillScopeGlobal  SkillScope = "global"
)

// Skill represents a discovered SKILL.md entry.
type Skill struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Version     string     `json:"version,omitempty"`
	Scope       SkillScope `json:"scope,omitempty"`
	Dir         string     `json:"dir,omitempty"`
	Path        string     `json:"path"`
}

// DefaultSkillHubHomeDir returns SKILL_HUB_HOME if set, otherwise ~/.skill-hub.
func DefaultSkillHubHomeDir() string {
	if v := strings.TrimSpace(os.Getenv("SKILL_HUB_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".skill-hub")
}

// DiscoverRules walks from cwd upward to the repository root (containing .git)
// and also checks ~/.workorch/{AGENTS,CLAUDE}.md. Symlinks pointing to the same
// real file are deduplicated, and the order is stable (global -> root -> cwd)
// to keep the LLM KV cache prefix stable.
func DiscoverRules(cwd string) []RuleDoc {
	var candidates []string
	if home := DefaultHomeDir(); home != "" {
		candidates = append(candidates,
			filepath.Join(home, "AGENTS.md"),
			filepath.Join(home, "CLAUDE.md"),
		)
	}

	absCwd, err := filepath.Abs(cwd)
	if err == nil && cwd != "" {
		var dirs []string
		dir := absCwd
		for {
			dirs = append(dirs, dir)
			if _, statErr := os.Stat(filepath.Join(dir, ".git")); statErr == nil {
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
		// Reverse so repo root comes before subdirectories.
		for i := len(dirs) - 1; i >= 0; i-- {
			candidates = append(candidates,
				filepath.Join(dirs[i], "AGENTS.md"),
				filepath.Join(dirs[i], "CLAUDE.md"),
			)
		}
	}

	seen := make(map[string]struct{}, len(candidates))
	var docs []RuleDoc
	for _, p := range candidates {
		realPath, err := filepath.EvalSymlinks(p)
		if err != nil {
			continue
		}
		info, err := os.Stat(realPath)
		if err != nil || info.IsDir() {
			continue
		}
		if _, dup := seen[realPath]; dup {
			continue
		}
		seen[realPath] = struct{}{}
		data, err := os.ReadFile(realPath)
		if err != nil {
			continue
		}
		content := strings.TrimSpace(string(data))
		if content == "" {
			continue
		}
		docs = append(docs, RuleDoc{Path: realPath, Content: content})
	}
	return docs
}

type skillRootSpec struct {
	dir   string
	scope SkillScope
}

// DiscoverSkills searches project (.agents/skills) and global skill directories
// for SKILL.md files without extra allowed/denied root policies.
func DiscoverSkills(cwd string) []Skill {
	return DiscoverSkillsWithRoots(cwd, nil, nil)
}

// DiscoverSkillsWithRoots searches skill directories in priority order:
//  1. Project .agents/skills (cwd upward to .git root, then allowedRoots upward to their .git root)
//  2. Global ~/.workorch/skills
//  3. Global ~/.skill-hub/global/skills (or $SKILL_HUB_HOME/global/skills)
//
// Higher-priority entries win on name collisions. Symlinked skill directories are
// followed with cycle protection, denied path prefixes are skipped, and the final
// slice is sorted by skill Name for KV-cache-stable prompt ordering.
func DiscoverSkillsWithRoots(cwd string, allowedRoots, deniedPaths []string) []Skill {
	baseRoot := ""
	if strings.TrimSpace(cwd) != "" {
		if abs, err := filepath.Abs(cwd); err == nil {
			baseRoot = abs
		}
	}
	denied := normalizeDeniedPaths(baseRoot, deniedPaths)

	var roots []skillRootSpec
	seenRoot := make(map[string]struct{})
	addRoot := func(dir string, scope SkillScope) {
		clean := filepath.Clean(dir)
		if _, dup := seenRoot[clean]; dup {
			return
		}
		seenRoot[clean] = struct{}{}
		roots = append(roots, skillRootSpec{dir: clean, scope: scope})
	}

	// 1. Project roots from cwd upward to nearest .git root (deepest first).
	// Non-Git workspaces only scan baseRoot/.agents/skills (never walk upward to $HOME or /).
	var projectAllowedBases []string
	if baseRoot != "" {
		baseDirs := dirsUpToGitRoot(baseRoot)
		for _, d := range baseDirs {
			addRoot(filepath.Join(d, ".agents", "skills"), SkillScopeProject)
		}
		if len(baseDirs) > 0 {
			projectAllowedBases = append(projectAllowedBases, baseDirs[len(baseDirs)-1])
		}
	}
	// Additional allowedRoots (each walks up to its own .git root if present, else itself only).
	for _, r := range allowedRoots {
		r = strings.TrimSpace(r)
		if r == "" || !filepath.IsAbs(r) {
			continue
		}
		rDirs := dirsUpToGitRoot(filepath.Clean(r))
		for _, d := range rDirs {
			addRoot(filepath.Join(d, ".agents", "skills"), SkillScopeProject)
		}
		if len(rDirs) > 0 {
			projectAllowedBases = append(projectAllowedBases, rDirs[len(rDirs)-1])
		}
	}

	// 2. Global roots and explicit global target allowlist.
	var globalSkillBases []string
	if home := DefaultHomeDir(); home != "" {
		globalSkillsDir := filepath.Join(home, "skills")
		addRoot(globalSkillsDir, SkillScopeGlobal)
		globalSkillBases = append(globalSkillBases, globalSkillsDir)
	}
	if shHome := DefaultSkillHubHomeDir(); shHome != "" {
		globalHubSkillsDir := filepath.Join(shHome, "global", "skills")
		addRoot(globalHubSkillsDir, SkillScopeGlobal)
		globalSkillBases = append(globalSkillBases,
			globalHubSkillsDir,
			filepath.Join(shHome, "repositories"),
		)
	}

	normProjectBases := normalizePathList(projectAllowedBases)
	normGlobalBases := normalizePathList(globalSkillBases)
	projectTargets := append(append([]string(nil), normProjectBases...), normGlobalBases...)
	globalTargets := normGlobalBases

	visitedDirs := make(map[string]struct{})
	seenPath := make(map[string]struct{})
	seenName := make(map[string]struct{})
	var skills []Skill

	for _, spec := range roots {
		realRoot, err := filepath.EvalSymlinks(spec.dir)
		if err != nil {
			continue
		}
		realRoot = filepath.Clean(realRoot)
		allowedTargets := globalTargets
		if spec.scope == SkillScopeProject {
			allowedTargets = projectTargets
		}
		if isDeniedResolved(realRoot, denied) || isUnsafeBroadDir(realRoot) || !isWithinAny(realRoot, allowedTargets) {
			continue
		}
		info, err := os.Stat(realRoot)
		if err != nil || !info.IsDir() {
			continue
		}
		walkSkillRoot(realRoot, spec.scope, denied, allowedTargets, 0, visitedDirs, seenPath, seenName, &skills)
	}

	sort.Slice(skills, func(i, j int) bool {
		return skills[i].Name < skills[j].Name
	})
	return skills
}

// SkillReadOnlyRoots returns deduplicated, sorted skill directories suitable for
// read-only PathFence whitelisting. Only each discovered skill's own directory
// (never /, $HOME, ~/.workorch, or ~/.skill-hub itself) is returned.
func SkillReadOnlyRoots(skills []Skill) []string {
	if len(skills) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(skills))
	var out []string
	for _, sk := range skills {
		if strings.TrimSpace(sk.Path) != "" && filepath.Base(sk.Path) != "SKILL.md" {
			continue
		}
		dir := strings.TrimSpace(sk.Dir)
		if dir == "" && strings.TrimSpace(sk.Path) != "" {
			dir = filepath.Dir(sk.Path)
		}
		if dir == "" {
			continue
		}
		dir = filepath.Clean(dir)
		if isUnsafeBroadDir(dir) {
			continue
		}
		if resolved, err := resolveExistingPathPrefix(dir); err == nil {
			if isUnsafeBroadDir(filepath.Clean(resolved)) {
				continue
			}
		}
		if _, dup := seen[dir]; dup {
			continue
		}
		seen[dir] = struct{}{}
		out = append(out, dir)
	}
	sort.Strings(out)
	return out
}

func normalizePathList(paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	var out []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		resolved, err := resolveExistingPathPrefix(filepath.Clean(p))
		if err != nil {
			resolved = filepath.Clean(p)
		} else {
			resolved = filepath.Clean(resolved)
		}
		if _, dup := seen[resolved]; dup {
			continue
		}
		seen[resolved] = struct{}{}
		out = append(out, resolved)
	}
	return out
}

func forbiddenBroadDirs() []string {
	var raw []string
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		raw = append(raw, home)
	}
	if wHome := DefaultHomeDir(); strings.TrimSpace(wHome) != "" {
		raw = append(raw, wHome)
	}
	if shHome := DefaultSkillHubHomeDir(); strings.TrimSpace(shHome) != "" {
		raw = append(raw, shHome)
	}
	seen := make(map[string]struct{}, len(raw)*2)
	var out []string
	add := func(p string) {
		p = filepath.Clean(strings.TrimSpace(p))
		if p == "" {
			return
		}
		key := p
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		out = append(out, p)
	}
	for _, p := range raw {
		add(p)
		if resolved, err := resolveExistingPathPrefix(filepath.Clean(p)); err == nil {
			add(resolved)
		}
	}
	return out
}

func isUnsafeBroadDir(dir string) bool {
	clean := filepath.Clean(strings.TrimSpace(dir))
	if clean == "" || clean == "." {
		return true
	}
	if clean == filepath.Dir(clean) {
		return true
	}
	cmp := clean
	if runtime.GOOS == "windows" {
		cmp = strings.ToLower(cmp)
	}
	for _, bad := range forbiddenBroadDirs() {
		badCmp := bad
		if runtime.GOOS == "windows" {
			badCmp = strings.ToLower(badCmp)
		}
		if cmp == badCmp {
			return true
		}
	}
	return false
}

func isPathWithin(root, target string) bool {
	return isPathWithinOS(runtime.GOOS, root, target)
}

func isPathWithinOS(goos, root, target string) bool {
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	if goos == "windows" {
		root = strings.ToLower(root)
		target = strings.ToLower(target)
	}
	if root == target {
		return true
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isWithinAny(target string, bases []string) bool {
	for _, b := range bases {
		if isPathWithin(b, target) {
			return true
		}
	}
	return false
}

func dirsUpToGitRoot(start string) []string {
	var dirs []string
	dir := filepath.Clean(start)
	foundGit := false
	for {
		dirs = append(dirs, dir)
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			foundGit = true
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if !foundGit {
		return []string{filepath.Clean(start)}
	}
	return dirs
}

func walkSkillRoot(
	dir string,
	scope SkillScope,
	denied []string,
	allowedTargets []string,
	depth int,
	visitedDirs map[string]struct{},
	seenPath map[string]struct{},
	seenName map[string]struct{},
	out *[]Skill,
) {
	if depth > maxSkillWalkDepth {
		return
	}
	if isDeniedResolved(dir, denied) || isUnsafeBroadDir(dir) || !isWithinAny(dir, allowedTargets) {
		return
	}
	if _, seen := visitedDirs[dir]; seen {
		return
	}
	visitedDirs[dir] = struct{}{}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.Contains(name, ".skill-hub-backup.") {
			continue
		}
		full := filepath.Join(dir, name)
		isSymlink := entry.Type()&fs.ModeSymlink != 0
		if isSymlink {
			realTarget, err := filepath.EvalSymlinks(full)
			if err != nil {
				continue
			}
			realTarget = filepath.Clean(realTarget)
			if isDeniedResolved(realTarget, denied) {
				continue
			}
			info, err := os.Stat(realTarget)
			if err != nil {
				continue
			}
			if info.IsDir() {
				if isUnsafeBroadDir(realTarget) || !isWithinAny(realTarget, allowedTargets) {
					continue
				}
				walkSkillRoot(realTarget, scope, denied, allowedTargets, depth+1, visitedDirs, seenPath, seenName, out)
				continue
			}
			if name == "SKILL.md" && info.Mode().IsRegular() {
				// Symlinked SKILL.md must resolve to a SKILL.md inside the current skill dir.
				if filepath.Base(realTarget) != "SKILL.md" || !isPathWithin(dir, realTarget) {
					continue
				}
				targetDir := filepath.Dir(realTarget)
				if isUnsafeBroadDir(targetDir) || !isWithinAny(targetDir, allowedTargets) {
					continue
				}
				addSkillFile(realTarget, scope, denied, seenPath, seenName, out)
			}
			continue
		}
		if entry.IsDir() {
			realDir, err := filepath.EvalSymlinks(full)
			if err != nil {
				realDir = filepath.Clean(full)
			}
			realDir = filepath.Clean(realDir)
			if isDeniedResolved(realDir, denied) || isUnsafeBroadDir(realDir) || !isWithinAny(realDir, allowedTargets) {
				continue
			}
			walkSkillRoot(realDir, scope, denied, allowedTargets, depth+1, visitedDirs, seenPath, seenName, out)
			continue
		}
		if name == "SKILL.md" {
			realFile, err := filepath.EvalSymlinks(full)
			if err != nil {
				continue
			}
			realFile = filepath.Clean(realFile)
			targetDir := filepath.Dir(realFile)
			if filepath.Base(realFile) != "SKILL.md" || isUnsafeBroadDir(targetDir) || !isWithinAny(targetDir, allowedTargets) {
				continue
			}
			addSkillFile(realFile, scope, denied, seenPath, seenName, out)
		}
	}
}

func addSkillFile(
	realPath string,
	scope SkillScope,
	denied []string,
	seenPath map[string]struct{},
	seenName map[string]struct{},
	out *[]Skill,
) {
	if filepath.Base(realPath) != "SKILL.md" || isUnsafeBroadDir(filepath.Dir(realPath)) {
		return
	}
	if isDeniedResolved(realPath, denied) {
		return
	}
	if _, dup := seenPath[realPath]; dup {
		return
	}
	seenPath[realPath] = struct{}{}
	sk, ok := parseSkillHeader(realPath)
	if !ok {
		return
	}
	if _, dup := seenName[sk.Name]; dup {
		return
	}
	seenName[sk.Name] = struct{}{}
	sk.Scope = scope
	sk.Dir = filepath.Dir(realPath)
	sk.Path = realPath
	*out = append(*out, sk)
}

func normalizeDeniedPaths(baseRoot string, deniedPaths []string) []string {
	if len(deniedPaths) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(deniedPaths))
	var out []string
	for _, d := range deniedPaths {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		if !filepath.IsAbs(d) && baseRoot != "" {
			d = filepath.Join(baseRoot, d)
		}
		resolved, err := resolveExistingPathPrefix(filepath.Clean(d))
		if err != nil {
			resolved = filepath.Clean(d)
		} else {
			resolved = filepath.Clean(resolved)
		}
		if _, dup := seen[resolved]; dup {
			continue
		}
		seen[resolved] = struct{}{}
		out = append(out, resolved)
	}
	return out
}

func resolveExistingPathPrefix(path string) (string, error) {
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var missing []string
	cur := path
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return path, nil
		}
		missing = append(missing, filepath.Base(cur))
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := make([]string, 0, len(missing)+1)
			parts = append(parts, resolved)
			for i := len(missing) - 1; i >= 0; i-- {
				parts = append(parts, missing[i])
			}
			return filepath.Join(parts...), nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
}

func isDeniedResolved(resolved string, denied []string) bool {
	return isDeniedResolvedOS(runtime.GOOS, resolved, denied)
}

func isDeniedResolvedOS(goos, resolved string, denied []string) bool {
	if len(denied) == 0 {
		return false
	}
	for _, d := range denied {
		if isPathWithinOS(goos, d, resolved) {
			return true
		}
	}
	return false
}

func parseSkillHeader(path string) (Skill, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Skill{}, false
	}
	defer f.Close()

	sk := Skill{
		Name: filepath.Base(filepath.Dir(path)),
		Path: path,
	}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
	if !scanner.Scan() {
		return Skill{}, false
	}
	first := strings.TrimPrefix(scanner.Text(), "\uFEFF")
	if strings.TrimSpace(first) == "---" {
		var lines []string
		for scanner.Scan() {
			line := scanner.Text()
			if strings.TrimSpace(line) == "---" {
				break
			}
			lines = append(lines, line)
		}
		applySkillFrontmatter(&sk, lines)
	}
	if sk.Name == "" {
		return Skill{}, false
	}
	return sk, true
}

func applySkillFrontmatter(sk *Skill, lines []string) {
	metaVersion := ""
	inMetadata := false
	metaIndent := 0

	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := leadingIndent(raw)
		if inMetadata {
			if indent > metaIndent {
				k, v, ok := strings.Cut(trimmed, ":")
				if ok && strings.EqualFold(strings.TrimSpace(k), "version") {
					metaVersion = unquoteYAMLValue(v)
				}
				continue
			}
			inMetadata = false
		}
		if indent > 0 {
			continue
		}
		key, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		valTrim := strings.TrimSpace(val)

		switch key {
		case "metadata":
			if valTrim == "" {
				inMetadata = true
				metaIndent = indent
			}
		case "name":
			if u := unquoteYAMLValue(valTrim); u != "" {
				sk.Name = u
			}
		case "version":
			if u := unquoteYAMLValue(valTrim); u != "" {
				sk.Version = u
			}
		case "description":
			desc, consumed := parseYAMLDescription(valTrim, indent, lines[i+1:])
			sk.Description = desc
			i += consumed
		}
	}
	if sk.Version == "" && metaVersion != "" {
		sk.Version = metaVersion
	}
}

func parseYAMLDescription(valTrim string, keyIndent int, rest []string) (string, int) {
	isBlockScalar := valTrim == "|" || valTrim == "|-" || valTrim == "|+" ||
		valTrim == ">" || valTrim == ">-" || valTrim == ">+"
	if isBlockScalar {
		var parts []string
		consumed := 0
		for _, next := range rest {
			t := strings.TrimSpace(next)
			if t == "" {
				consumed++
				continue
			}
			if leadingIndent(next) <= keyIndent {
				break
			}
			parts = append(parts, t)
			consumed++
		}
		return strings.Join(parts, " "), consumed
	}
	if valTrim != "" && !strings.HasPrefix(valTrim, `"`) && !strings.HasPrefix(valTrim, `'`) {
		parts := []string{valTrim}
		consumed := 0
		for _, next := range rest {
			t := strings.TrimSpace(next)
			if t == "" {
				consumed++
				continue
			}
			if leadingIndent(next) <= keyIndent {
				break
			}
			parts = append(parts, t)
			consumed++
		}
		return strings.Join(parts, " "), consumed
	}
	return unquoteYAMLValue(valTrim), 0
}

func leadingIndent(line string) int {
	n := 0
	for _, ch := range line {
		if ch == ' ' {
			n++
		} else if ch == '\t' {
			n += 2
		} else {
			break
		}
	}
	return n
}

func unquoteYAMLValue(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		inner := s[1 : len(s)-1]
		repl := strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, " ", `\t`, " ")
		return strings.TrimSpace(repl.Replace(inner))
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		inner := s[1 : len(s)-1]
		return strings.TrimSpace(strings.ReplaceAll(inner, "''", "'"))
	}
	return s
}
