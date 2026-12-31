package tools

import (
	"context"
	"encoding/json"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/muidea/workorch/internal/permission"
)

const maxGlobResults = 500

type GlobTool struct {
	fence *permission.PathFence
}

func NewGlobTool(fence *permission.PathFence) *GlobTool { return &GlobTool{fence: fence} }

func (t *GlobTool) Name() string { return "glob" }
func (t *GlobTool) Description() string {
	return "Find files matching a glob pattern (supports ** recursive wildcards)."
}
func (t *GlobTool) JSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"pattern": map[string]any{"type": "string", "description": "Glob pattern such as '**/*.go' or 'src/*.ts'."},
			"path":    map[string]any{"type": "string", "description": "Optional base directory (default workspace cwd)."},
		},
		"required": []string{"pattern"},
	}
}
func (t *GlobTool) IsReadOnly(json.RawMessage) bool { return true }

type globArgs struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
}

func (t *GlobTool) Preview(_ context.Context, args json.RawMessage) (PreviewInfo, error) {
	var a globArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return PreviewInfo{}, err
	}
	abs, inWS, inRO, err := t.fence.ResolveReadOnly(a.Path)
	if err != nil {
		return PreviewInfo{}, err
	}
	return PreviewInfo{
		Summary:        "glob " + a.Pattern,
		RiskLevel:      "low",
		TargetPath:     abs,
		OutOfWorkspace: !(inWS || inRO),
	}, nil
}

func (t *GlobTool) Execute(_ context.Context, args json.RawMessage) (ToolResult, error) {
	var a globArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return errorResult("invalid glob args: %v", err), nil
	}
	if strings.TrimSpace(a.Pattern) == "" {
		return errorResult("pattern is required"), nil
	}
	base, _, _, err := t.fence.ResolveReadOnly(a.Path)
	if err != nil {
		return errorResult("%v", err), nil
	}
	if t.fence.IsDenied(base) {
		return errorResult("%v", permission.ErrPathDenied), nil
	}
	re, err := globToRegexp(a.Pattern)
	if err != nil {
		return errorResult("invalid glob pattern: %v", err), nil
	}
	var matches []string
	_ = filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if t.fence.IsDenied(path) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if _, inWS, inRO, rerr := t.fence.ResolveReadOnly(path); rerr != nil || !(inWS || inRO) {
				return nil
			}
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", ".workorch-data":
				if path != base {
					return filepath.SkipDir
				}
			}
			return nil
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return nil
		}
		slash := filepath.ToSlash(rel)
		if re.MatchString(slash) {
			matches = append(matches, slash)
			if len(matches) >= maxGlobResults {
				return fs.SkipAll
			}
		}
		return nil
	})
	sort.Strings(matches)
	if len(matches) == 0 {
		return ToolResult{Output: "no files matched"}, nil
	}
	return ToolResult{Output: strings.Join(matches, "\n")}, nil
}

func globToRegexp(pattern string) (*regexp.Regexp, error) {
	pattern = filepath.ToSlash(strings.TrimSpace(pattern))
	var b strings.Builder
	b.WriteByte('^')
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				if i+2 < len(pattern) && pattern[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '.', '+', '(', ')', '|', '^', '$', '{', '}', '[', ']', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('$')
	return regexp.Compile(b.String())
}
