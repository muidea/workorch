package permission

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PathFence anchors relative paths to an absolute workspace root cwd and
// detects symlink escapes outside that root.
type PathFence struct {
	root string
}

// NewPathFence normalizes cwd via filepath.Abs and filepath.EvalSymlinks.
func NewPathFence(cwd string) (*PathFence, error) {
	if strings.TrimSpace(cwd) == "" {
		return nil, fmt.Errorf("workspace cwd must not be empty")
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace cwd: %w", err)
	}
	realRoot, err := resolveWithExistingAncestor(abs)
	if err != nil {
		return nil, fmt.Errorf("normalize workspace cwd: %w", err)
	}
	return &PathFence{root: filepath.Clean(realRoot)}, nil
}

// Root returns the normalized absolute workspace root directory.
func (f *PathFence) Root() string {
	if f == nil {
		return ""
	}
	return f.root
}

// Resolve resolves input (relative to root or absolute), follows symlinks on
// the target or its nearest existing ancestor, and reports whether the resolved
// path stays strictly inside the workspace root.
func (f *PathFence) Resolve(input string) (absPath string, inWorkspace bool, err error) {
	if f == nil {
		return "", false, fmt.Errorf("path fence is nil")
	}
	input = strings.TrimSpace(input)
	if input == "" {
		return f.root, true, nil
	}
	candidate := input
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(f.root, candidate)
	}
	candidate = filepath.Clean(candidate)

	resolved, err := resolveWithExistingAncestor(candidate)
	if err != nil {
		return "", false, fmt.Errorf("resolve path %q: %w", input, err)
	}
	resolved = filepath.Clean(resolved)
	return resolved, isWithinRoot(f.root, resolved), nil
}

// resolveWithExistingAncestor resolves symlinks for path. If path (or trailing
// components) do not exist yet, it resolves the nearest existing ancestor and
// re-attaches the missing suffix.
func resolveWithExistingAncestor(path string) (string, error) {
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
			// Reached filesystem root without existing ancestor.
			return path, nil
		}
		missing = append(missing, filepath.Base(cur))
		cur = parent
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			parts := make([]string, 0, len(missing)+1)
			parts = append(parts, resolved)
			for i := len(missing) - 1; i >= 0; i-- {
				parts = append(parts, missing[i])
			}
			return filepath.Join(parts...), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
}

func isWithinRoot(root, target string) bool {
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
