package config

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RuleDoc represents a loaded AGENTS.md or CLAUDE.md instruction file.
type RuleDoc struct {
	Path    string
	Content string
}

// Skill represents a discovered SKILL.md entry.
type Skill struct {
	Name        string
	Description string
	Path        string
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

// DiscoverSkills searches standard skill directories for SKILL.md files and
// extracts their YAML frontmatter name and description in deterministic order.
func DiscoverSkills(cwd string) []Skill {
	var roots []string
	if home := DefaultHomeDir(); home != "" {
		roots = append(roots, filepath.Join(home, "skills"))
	}
	if cwd != "" {
		if abs, err := filepath.Abs(cwd); err == nil {
			roots = append(roots,
				filepath.Join(abs, ".workorch", "skills"),
				filepath.Join(abs, ".agents", "skills"),
			)
		}
	}

	seenPath := make(map[string]struct{})
	seenName := make(map[string]struct{})
	var skills []Skill
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if strings.HasPrefix(name, ".") && path != root {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Name() != "SKILL.md" {
				return nil
			}
			realPath, err := filepath.EvalSymlinks(path)
			if err != nil {
				return nil
			}
			if _, dup := seenPath[realPath]; dup {
				return nil
			}
			seenPath[realPath] = struct{}{}
			sk, ok := parseSkillHeader(realPath)
			if !ok {
				return nil
			}
			if _, dup := seenName[sk.Name]; dup {
				return nil
			}
			seenName[sk.Name] = struct{}{}
			skills = append(skills, sk)
			return nil
		})
	}
	sort.Slice(skills, func(i, j int) bool {
		return skills[i].Name < skills[j].Name
	})
	return skills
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
	if !scanner.Scan() {
		return Skill{}, false
	}
	first := strings.TrimSpace(scanner.Text())
	if first == "---" {
		for scanner.Scan() {
			line := scanner.Text()
			trimmed := strings.TrimSpace(line)
			if trimmed == "---" {
				break
			}
			key, val, ok := strings.Cut(trimmed, ":")
			if !ok {
				continue
			}
			key = strings.ToLower(strings.TrimSpace(key))
			val = strings.Trim(strings.TrimSpace(val), `"'`)
			switch key {
			case "name":
				if val != "" {
					sk.Name = val
				}
			case "description":
				sk.Description = val
			}
		}
	}
	if sk.Name == "" {
		return Skill{}, false
	}
	return sk, true
}
