package toolchain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
)

func WorkspaceFileRevisions(deliverableDirectory string, required bool) (map[string]string, error) {
	if !required {
		return nil, nil
	}
	root, err := filepath.Abs(strings.TrimSpace(deliverableDirectory))
	if err != nil || root == "" {
		return nil, common.ErrInvalidArgument
	}
	values := map[string]string{}
	var count int
	var totalBytes int64
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil || rel == "." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return common.ErrInvalidArgument
		}
		if entry.IsDir() {
			if WorkspaceObservationPathExcluded(filepath.ToSlash(rel)) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			target, linkErr := os.Readlink(path)
			if linkErr != nil {
				return linkErr
			}
			hash := sha256.Sum256([]byte("symlink\x00" + target))
			values[filepath.ToSlash(rel)] = "symlink:" + hex.EncodeToString(hash[:])
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("workspace observation cannot safely address special entry %q", filepath.ToSlash(rel))
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		count++
		totalBytes += info.Size()
		if count > MaxObservedWorkspaceFiles || totalBytes > MaxObservedWorkspaceBytes {
			return fmt.Errorf("workspace observation exceeds bounded file or byte limit")
		}
		input, openErr := os.Open(path)
		if openErr != nil {
			return openErr
		}
		hash := sha256.New()
		_, _ = fmt.Fprintf(hash, "mode=%o\x00", info.Mode().Perm())
		_, readErr := io.Copy(hash, input)
		closeErr := input.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		values[filepath.ToSlash(rel)] = hex.EncodeToString(hash.Sum(nil))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return values, nil
}

func WorkspaceObservationPathExcluded(ref string) bool {
	for _, part := range strings.Split(filepath.ToSlash(ref), "/") {
		switch part {
		case "node_modules", "vendor", "dist", "build", ".workorch-data", ".workorch-workspaces":
			return true
		}
	}
	return false
}
