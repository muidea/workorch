package session

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Checkpointer captures and restores lightweight workspace snapshots without
// touching the user's git commits or staging index.
type Checkpointer interface {
	CreateCheckpoint(ctx context.Context) (treeHash string, err error)
	RestoreCheckpoint(ctx context.Context, treeHash string) error
}

// GitCheckpointManager implements Checkpointer using an isolated GIT_INDEX_FILE
// and `git write-tree` / `git checkout-index`.
type GitCheckpointManager struct {
	cwd string
}

// NewGitCheckpointManager constructs a git-tree checkpointer for cwd.
func NewGitCheckpointManager(cwd string) *GitCheckpointManager {
	return &GitCheckpointManager{cwd: cwd}
}

func (g *GitCheckpointManager) isGitRepo(ctx context.Context) (string, bool) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	cmd.Dir = g.cwd
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

// CreateCheckpoint snapshots the full working tree (tracked + untracked, honoring .gitignore)
// into an unreferenced git tree object using a temporary index file.
func (g *GitCheckpointManager) CreateCheckpoint(ctx context.Context) (string, error) {
	if ctx != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	root, ok := g.isGitRepo(ctx)
	if !ok {
		if ctx != nil && ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", nil // Non-git directory: degrade silently.
	}
	tmpIndex, err := os.CreateTemp("", "workorch-git-idx-*")
	if err != nil {
		return "", err
	}
	idxPath := tmpIndex.Name()
	_ = tmpIndex.Close()
	_ = os.Remove(idxPath) // git initializes a clean index when missing
	defer os.Remove(idxPath)

	env := append(os.Environ(), "GIT_INDEX_FILE="+idxPath)
	if err := runGitEnv(ctx, root, env, "add", "-A"); err != nil {
		return "", fmt.Errorf("git snapshot add: %w", err)
	}
	out, err := runGitEnvOutput(ctx, root, env, "write-tree")
	if err != nil {
		return "", fmt.Errorf("git write-tree: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// RestoreCheckpoint restores the working tree to the exact files recorded in treeHash
// without modifying HEAD, branches, or the user's real staging index.
func (g *GitCheckpointManager) RestoreCheckpoint(ctx context.Context, treeHash string) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	treeHash = strings.TrimSpace(treeHash)
	if treeHash == "" {
		return fmt.Errorf("empty checkpoint tree hash")
	}
	root, ok := g.isGitRepo(ctx)
	if !ok {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("not a git repository")
	}

	// Build list of files currently present (tracked + untracked non-ignored) so files
	// created after the checkpoint can be removed cleanly.
	curOut, err := runGitEnvOutput(ctx, root, os.Environ(), "ls-files", "-co", "--exclude-standard", "-z")
	if err != nil {
		return fmt.Errorf("list current files: %w", err)
	}
	targetOut, err := runGitEnvOutput(ctx, root, os.Environ(), "ls-tree", "-r", "--name-only", "-z", treeHash)
	if err != nil {
		return fmt.Errorf("list checkpoint tree %s: %w", treeHash, err)
	}
	targetSet := make(map[string]struct{})
	for _, p := range strings.Split(targetOut, "\x00") {
		if p != "" {
			targetSet[p] = struct{}{}
		}
	}

	// Restore tracked files from the checkpoint tree via a temporary index.
	tmpIndex, err := os.CreateTemp("", "workorch-git-idx-*")
	if err != nil {
		return err
	}
	idxPath := tmpIndex.Name()
	_ = tmpIndex.Close()
	_ = os.Remove(idxPath)
	defer os.Remove(idxPath)

	env := append(os.Environ(), "GIT_INDEX_FILE="+idxPath)
	if err := runGitEnv(ctx, root, env, "read-tree", treeHash); err != nil {
		return fmt.Errorf("git read-tree %s: %w", treeHash, err)
	}
	if err := runGitEnv(ctx, root, env, "checkout-index", "-a", "-f"); err != nil {
		return fmt.Errorf("git checkout-index %s: %w", treeHash, err)
	}

	// Remove files that were added after the checkpoint snapshot.
	for _, p := range strings.Split(curOut, "\x00") {
		if p == "" {
			continue
		}
		if _, keep := targetSet[p]; !keep {
			full := filepath.Join(root, filepath.FromSlash(p))
			_ = os.Remove(full)
		}
	}
	return nil
}

func runGitEnv(ctx context.Context, dir string, env []string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func runGitEnvOutput(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx != nil && ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
