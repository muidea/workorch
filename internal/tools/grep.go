package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/muidea/workorch/internal/permission"
)

const maxGrepMatches = 300

type GrepTool struct {
	fence *permission.PathFence
}

func NewGrepTool(fence *permission.PathFence) *GrepTool { return &GrepTool{fence: fence} }

func (t *GrepTool) Name() string { return "grep" }
func (t *GrepTool) Description() string {
	return "Search file contents with a regular expression or literal string, returning path:line:text."
}
func (t *GrepTool) JSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"pattern": map[string]any{"type": "string", "description": "Regex or literal search pattern."},
			"path":    map[string]any{"type": "string", "description": "Directory or file to search (default cwd)."},
			"glob":    map[string]any{"type": "string", "description": "Optional filename glob filter."},
			"literal": map[string]any{"type": "boolean", "description": "Treat pattern as literal text."},
		},
		"required": []string{"pattern"},
	}
}
func (t *GrepTool) IsReadOnly(json.RawMessage) bool { return true }

type grepArgs struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
	Glob    string `json:"glob"`
	Literal bool   `json:"literal"`
}

func (t *GrepTool) Preview(_ context.Context, args json.RawMessage) (PreviewInfo, error) {
	var a grepArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return PreviewInfo{}, err
	}
	abs, inWS, inRO, err := t.fence.ResolveReadOnly(a.Path)
	if err != nil {
		return PreviewInfo{}, err
	}
	return PreviewInfo{
		Summary:        "grep " + a.Pattern,
		RiskLevel:      "low",
		TargetPath:     abs,
		OutOfWorkspace: !(inWS || inRO),
	}, nil
}

func (t *GrepTool) Execute(_ context.Context, args json.RawMessage) (ToolResult, error) {
	var a grepArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return errorResult("invalid grep args: %v", err), nil
	}
	if a.Pattern == "" {
		return errorResult("pattern is required"), nil
	}
	pat := a.Pattern
	if a.Literal {
		pat = regexp.QuoteMeta(pat)
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return errorResult("invalid regex: %v", err), nil
	}
	var fileRe *regexp.Regexp
	if strings.TrimSpace(a.Glob) != "" {
		fileRe, err = globToRegexp(a.Glob)
		if err != nil {
			return errorResult("invalid glob: %v", err), nil
		}
	}
	base, _, _, err := t.fence.ResolveReadOnly(a.Path)
	if err != nil {
		return errorResult("%v", err), nil
	}
	if t.fence.IsDenied(base) {
		return errorResult("%v", permission.ErrPathDenied), nil
	}

	var results []string
	searchFile := func(fullPath, rel string) {
		if len(results) >= maxGrepMatches {
			return
		}
		if t.fence.IsDenied(fullPath) {
			return
		}
		if fileRe != nil && !fileRe.MatchString(rel) && !fileRe.MatchString(filepath.Base(rel)) {
			return
		}
		f, err := os.Open(fullPath)
		if err != nil {
			return
		}
		defer f.Close()
		var probe [512]byte
		n, _ := f.Read(probe[:])
		if bytes.IndexByte(probe[:n], 0) >= 0 {
			return
		}
		if _, err := f.Seek(0, 0); err != nil {
			return
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 16*1024), 1024*1024)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			line := sc.Text()
			if re.MatchString(line) {
				results = append(results, fmt.Sprintf("%s:%d:%s", rel, lineNo, line))
				if len(results) >= maxGrepMatches {
					return
				}
			}
		}
	}

	info, err := os.Stat(base)
	if err != nil {
		return errorResult("%v", err), nil
	}
	if !info.IsDir() {
		rel, rerr := filepath.Rel(t.fence.Root(), base)
		if rerr != nil {
			rel = base
		}
		searchFile(base, filepath.ToSlash(rel))
	} else {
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
			rel, rerr := filepath.Rel(base, path)
			if rerr != nil {
				return nil
			}
			searchFile(path, filepath.ToSlash(rel))
			if len(results) >= maxGrepMatches {
				return fs.SkipAll
			}
			return nil
		})
	}
	if len(results) == 0 {
		return ToolResult{Output: "no matches found"}, nil
	}
	return ToolResult{Output: strings.Join(results, "\n")}, nil
}
