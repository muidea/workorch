package permission

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// ErrPathDenied is returned when a resolved path matches a configured denied path prefix.
var ErrPathDenied = errors.New("path is denied by security policy")

const maxSymlinkHops = 40

// PathFence anchors relative paths to an absolute workspace root cwd, supports
// additional allowed workspace roots, read-only roots (for discovered skills),
// enforces a sensitive-path denylist, and detects symlink escapes (including
// dangling symlinks).
type PathFence struct {
	root          string
	roots         []string
	denied        []string
	mu            sync.RWMutex
	readOnlyRoots []string
}

// NewPathFence normalizes cwd via filepath.Abs and filepath.EvalSymlinks.
func NewPathFence(cwd string) (*PathFence, error) {
	return NewPathFenceWithPolicy(cwd, nil, nil)
}

// NewPathFenceWithPolicy creates a PathFence with primary root cwd, optional
// absolute allowedRoots treated as in-workspace roots, and optional deniedPaths
// prefixes that always take precedence over allowedRoots and permission modes.
func NewPathFenceWithPolicy(cwd string, allowedRoots, deniedPaths []string) (*PathFence, error) {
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
	root := filepath.Clean(realRoot)

	roots := []string{root}
	seenRoots := map[string]struct{}{root: {}}
	for _, r := range allowedRoots {
		r = strings.TrimSpace(r)
		if r == "" || !filepath.IsAbs(r) {
			continue
		}
		resolved, rerr := resolveWithExistingAncestor(filepath.Clean(r))
		if rerr != nil {
			continue
		}
		resolved = filepath.Clean(resolved)
		if _, ok := seenRoots[resolved]; ok {
			continue
		}
		seenRoots[resolved] = struct{}{}
		roots = append(roots, resolved)
	}

	var denied []string
	seenDenied := make(map[string]struct{}, len(deniedPaths))
	for _, d := range deniedPaths {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		if !filepath.IsAbs(d) {
			d = filepath.Join(root, d)
		}
		resolved, derr := resolveWithExistingAncestor(filepath.Clean(d))
		if derr != nil {
			resolved = filepath.Clean(d)
		} else {
			resolved = filepath.Clean(resolved)
		}
		if _, ok := seenDenied[resolved]; ok {
			continue
		}
		seenDenied[resolved] = struct{}{}
		denied = append(denied, resolved)
	}

	return &PathFence{
		root:   root,
		roots:  roots,
		denied: denied,
	}, nil
}

// Root returns the normalized primary workspace root directory.
func (f *PathFence) Root() string {
	if f == nil {
		return ""
	}
	return f.root
}

// Roots returns a copy of all normalized allowed workspace roots (primary root first).
func (f *PathFence) Roots() []string {
	if f == nil || len(f.roots) == 0 {
		return nil
	}
	out := make([]string, len(f.roots))
	copy(out, f.roots)
	return out
}

// DeniedPaths returns a copy of all normalized denied path prefixes.
func (f *PathFence) DeniedPaths() []string {
	if f == nil || len(f.denied) == 0 {
		return nil
	}
	out := make([]string, len(f.denied))
	copy(out, f.denied)
	return out
}

// SetReadOnlyRoots replaces the normalized read-only root allowlist (e.g.
// discovered skill directories). Denied paths are filtered out and always take
// precedence. Writable roots are unaffected.
func (f *PathFence) SetReadOnlyRoots(paths []string) {
	if f == nil {
		return
	}
	seen := make(map[string]struct{}, len(paths))
	var next []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" || !filepath.IsAbs(p) {
			continue
		}
		resolved, err := resolveWithExistingAncestor(filepath.Clean(p))
		if err != nil {
			continue
		}
		resolved = filepath.Clean(resolved)
		if resolved == filepath.Dir(resolved) || f.isDeniedResolved(resolved) {
			continue
		}
		if _, ok := seen[resolved]; ok {
			continue
		}
		seen[resolved] = struct{}{}
		next = append(next, resolved)
	}
	f.mu.Lock()
	f.readOnlyRoots = next
	f.mu.Unlock()
}

// ReadOnlyRoots returns a copy of all normalized read-only root directories.
func (f *PathFence) ReadOnlyRoots() []string {
	if f == nil {
		return nil
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	if len(f.readOnlyRoots) == 0 {
		return nil
	}
	out := make([]string, len(f.readOnlyRoots))
	copy(out, f.readOnlyRoots)
	return out
}

func (f *PathFence) isDeniedResolved(resolved string) bool {
	if f == nil || len(f.denied) == 0 {
		return false
	}
	for _, d := range f.denied {
		if isWithinRoot(d, resolved) {
			return true
		}
	}
	return false
}

// IsDenied reports whether path (after resolving symlinks and dangling symlink
// targets) falls inside any configured denied path prefix.
func (f *PathFence) IsDenied(path string) bool {
	if f == nil || len(f.denied) == 0 {
		return false
	}
	candidate := strings.TrimSpace(path)
	if candidate == "" {
		return f.isDeniedResolved(f.root)
	}
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(f.root, candidate)
	}
	resolved, err := resolveWithExistingAncestor(filepath.Clean(candidate))
	if err != nil {
		return true
	}
	return f.isDeniedResolved(filepath.Clean(resolved))
}

// Resolve resolves input (relative to primary root or absolute), follows symlinks
// (including dangling symlinks) on the target or its nearest existing ancestor,
// rejects denied paths with ErrPathDenied, and reports whether the resolved path
// stays inside any allowed writable workspace root.
func (f *PathFence) Resolve(input string) (absPath string, inWorkspace bool, err error) {
	abs, inWS, _, err := f.resolveInternal(input, false)
	return abs, inWS, err
}

// ResolveReadOnly resolves input like Resolve, and also reports whether the
// resolved path stays inside any configured read-only root (such as discovered
// skill directories). Denied paths always return ErrPathDenied.
func (f *PathFence) ResolveReadOnly(input string) (absPath string, inWritable bool, inReadOnly bool, err error) {
	return f.resolveInternal(input, true)
}

func (f *PathFence) resolveInternal(input string, checkReadOnly bool) (absPath string, inWritable bool, inReadOnly bool, err error) {
	if f == nil {
		return "", false, false, fmt.Errorf("path fence is nil")
	}
	input = strings.TrimSpace(input)
	if input == "" {
		if f.isDeniedResolved(f.root) {
			return f.root, false, false, fmt.Errorf("%w: %s", ErrPathDenied, f.root)
		}
		return f.root, true, false, nil
	}
	candidate := input
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(f.root, candidate)
	}
	candidate = filepath.Clean(candidate)

	resolved, err := resolveWithExistingAncestor(candidate)
	if err != nil {
		return "", false, false, fmt.Errorf("resolve path %q: %w", input, err)
	}
	resolved = filepath.Clean(resolved)
	if f.isDeniedResolved(resolved) {
		return resolved, false, false, fmt.Errorf("%w: %s", ErrPathDenied, input)
	}
	for _, r := range f.roots {
		if isWithinRoot(r, resolved) {
			return resolved, true, false, nil
		}
	}
	if checkReadOnly {
		f.mu.RLock()
		for _, r := range f.readOnlyRoots {
			if isWithinRoot(r, resolved) {
				f.mu.RUnlock()
				return resolved, false, true, nil
			}
		}
		f.mu.RUnlock()
	}
	return resolved, false, false, nil
}

// resolveWithExistingAncestor resolves symlinks for path. If path (or trailing
// components) do not exist yet, it checks for dangling symlinks and otherwise
// resolves the nearest existing ancestor and re-attaches the missing suffix.
func resolveWithExistingAncestor(path string) (string, error) {
	return resolveWithExistingAncestorDepth(path, 0)
}

func resolveWithExistingAncestorDepth(path string, depth int) (string, error) {
	if depth > maxSymlinkHops {
		return "", fmt.Errorf("too many levels of symbolic links")
	}
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	var missing []string
	cur := path
	for {
		if fi, lerr := os.Lstat(cur); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
			target, rerr := os.Readlink(cur)
			if rerr != nil {
				return "", rerr
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(cur), target)
			}
			parts := make([]string, 0, len(missing)+1)
			parts = append(parts, target)
			for i := len(missing) - 1; i >= 0; i-- {
				parts = append(parts, missing[i])
			}
			return resolveWithExistingAncestorDepth(filepath.Join(parts...), depth+1)
		}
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
	if runtime.GOOS == "windows" {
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
