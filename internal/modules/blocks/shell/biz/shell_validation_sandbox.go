package shell

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
)

const managedValidationSandboxDirectory = "workspace"

// prepareManagedValidationSandbox creates an owner-controlled, bounded copy of
// the deliverable tree. Managed validation executes only inside this copy; its
// relative writes are therefore ephemeral and discarded with the session.
// Symlinks are rejected rather than copied so a workspace link cannot redirect
// a supposedly non-durable recipe to a host path.
func ensureManagedValidationScratch(request *RuntimeCommandRequest, deliverableDirectory string) (string, error) {
	if request == nil || !shellInputHasManagedValidation(*request) {
		return "", nil
	}
	scratch := strings.TrimSpace(request.ValidationScratchDirectory)
	if scratch == "" {
		created, err := os.MkdirTemp("", "workorch-shell-validation-")
		if err != nil {
			return "", err
		}
		scratch = created
		request.ValidationScratchDirectory = scratch
		request.ValidationScratchAutoCleanup = true
		request.ValidationScratchAutoCleanupSet = true
		request.ManagedValidation.AutoCleanup = true
		request.ManagedValidation.AutoCleanupSet = true
	}
	if err := validateManagedValidationScratchPath(deliverableDirectory, scratch); err != nil {
		return "", err
	}
	for _, directory := range []string{filepath.Join(scratch, "home"), filepath.Join(scratch, "tmp"), filepath.Join(scratch, "cache")} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return "", err
		}
	}
	return scratch, nil
}

func prepareManagedValidationSandbox(request *RuntimeCommandRequest, deliverableDirectory string) (string, error) {
	if request == nil || !shellInputHasManagedValidation(*request) {
		return deliverableDirectory, nil
	}
	scratch, err := ensureManagedValidationScratch(request, deliverableDirectory)
	if err != nil {
		return "", err
	}
	root := filepath.Join(scratch, managedValidationSandboxDirectory)
	if err := os.RemoveAll(root); err != nil {
		return "", err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	var isolatedPackage string
	if pkg, pkgErr := shellIsolatedValidationPackage(request.ValidationCheckAttestations); pkgErr == nil {
		isolatedPackage = pkg
	}
	var inputs []shellValidationCopiedInput
	if request.validationProjectClosure != nil {
		inputs, err = copyManagedValidationWorkspaceForClosure(deliverableDirectory, root, *request.validationProjectClosure)
	} else {
		inputs, err = copyManagedValidationWorkspaceForPackage(deliverableDirectory, root, isolatedPackage)
	}
	if err != nil {
		return "", err
	}
	request.validationCopiedInputs = inputs
	return root, nil
}

func validateManagedValidationScratchPath(deliverableDirectory, scratch string) error {
	scratchAbs, err := filepath.Abs(strings.TrimSpace(scratch))
	if err != nil || scratchAbs == "" {
		return common.ErrInvalidArgument
	}
	deliverableAbs, err := filepath.Abs(strings.TrimSpace(deliverableDirectory))
	if err != nil || deliverableAbs == "" {
		return common.ErrInvalidArgument
	}
	if scratchAbs == deliverableAbs || strings.HasPrefix(scratchAbs, deliverableAbs+string(os.PathSeparator)) {
		return fmt.Errorf("%w: managed validation sandbox must stay outside workspace deliverable directory", common.ErrInvalidArgument)
	}
	tempRoot, err := filepath.Abs(os.TempDir())
	if err != nil || scratchAbs == tempRoot || !strings.HasPrefix(scratchAbs, tempRoot+string(os.PathSeparator)) {
		return fmt.Errorf("%w: managed validation sandbox must stay below the temporary directory", common.ErrInvalidArgument)
	}
	return nil
}

func copyManagedValidationWorkspace(source, destination string) ([]shellValidationCopiedInput, error) {
	return copyManagedValidationWorkspaceForPackage(source, destination, "")
}

func managedValidationTargetIncludedInIsolatedPackage(ref, isolatedPackage string) bool {
	if isolatedPackage == "" {
		return true
	}
	return !strings.HasPrefix(ref, "workorch_validation/") || ref == isolatedPackage || strings.HasPrefix(ref, isolatedPackage+"/")
}

func managedValidationDirIncludedInIsolatedPackage(clean, isolatedPackage string) bool {
	if isolatedPackage == "" || (clean != "workorch_validation" && !strings.HasPrefix(clean, "workorch_validation/")) {
		return true
	}
	return clean == isolatedPackage || strings.HasPrefix(clean, isolatedPackage+"/") || strings.HasPrefix(isolatedPackage+"/", clean+"/")
}

func copyManagedValidationWorkspaceForPackage(source, destination, isolatedPackage string) ([]shellValidationCopiedInput, error) {
	source, err := filepath.Abs(strings.TrimSpace(source))
	if err != nil || source == "" {
		return nil, common.ErrInvalidArgument
	}
	inputs := make([]shellValidationCopiedInput, 0)
	var fileCount int
	var totalBytes int64
	err = filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == source {
			return nil
		}
		rel, err := filepath.Rel(source, path)
		if err != nil || rel == "." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return common.ErrInvalidArgument
		}
		clean := filepath.ToSlash(filepath.Clean(rel))
		if entry.IsDir() {
			if managedValidationSandboxPathExcluded(clean) || !managedValidationDirIncludedInIsolatedPackage(clean, isolatedPackage) {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(destination, rel), 0o755)
		}
		if !managedValidationTargetIncludedInIsolatedPackage(clean, isolatedPackage) {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: managed validation sandbox rejects workspace symlink %q", common.ErrInvalidArgument, clean)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%w: managed validation sandbox rejects special workspace entry %q", common.ErrInvalidArgument, clean)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("%w: managed validation sandbox rejects workspace symlink or special entry %q", common.ErrInvalidArgument, clean)
		}
		input, err := copySingleManagedValidationFile(source, destination, clean, info, &fileCount, &totalBytes)
		if err != nil {
			return err
		}
		inputs = append(inputs, input)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return inputs, nil
}

func copySingleManagedValidationFile(source, destination, clean string, info os.FileInfo, fileCount *int, totalBytes *int64) (shellValidationCopiedInput, error) {
	*fileCount++
	if *fileCount > maxObservedWorkspaceFiles || info.Size() > maxObservedWorkspaceBytes-*totalBytes {
		return shellValidationCopiedInput{}, fmt.Errorf("managed validation sandbox exceeds bounded file or byte limit")
	}
	rel := filepath.FromSlash(clean)
	target := filepath.Join(destination, rel)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return shellValidationCopiedInput{}, err
	}
	input, err := os.Open(filepath.Join(source, rel))
	if err != nil {
		return shellValidationCopiedInput{}, err
	}
	output, createErr := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm()&0o777)
	if createErr != nil {
		_ = input.Close()
		return shellValidationCopiedInput{}, createErr
	}
	digest := sha256.New()
	remaining := maxObservedWorkspaceBytes - *totalBytes
	copied, copyErr := io.Copy(io.MultiWriter(output, digest), io.LimitReader(input, remaining+1))
	closeOutputErr := output.Close()
	closeInputErr := input.Close()
	if copyErr != nil {
		return shellValidationCopiedInput{}, copyErr
	}
	if copied > remaining {
		return shellValidationCopiedInput{}, fmt.Errorf("managed validation sandbox exceeds bounded file or byte limit during copy")
	}
	if closeOutputErr != nil {
		return shellValidationCopiedInput{}, closeOutputErr
	}
	if closeInputErr != nil {
		return shellValidationCopiedInput{}, closeInputErr
	}
	*totalBytes += copied
	return shellValidationCopiedInput{
		TargetRef:   clean,
		ContentHash: hex.EncodeToString(digest.Sum(nil)),
		Size:        copied,
		Mode:        uint32(info.Mode().Perm() & 0o777),
	}, nil
}

func copyManagedValidationWorkspaceForClosure(source, destination string, closure shellProjectValidationClosure) ([]shellValidationCopiedInput, error) {
	source, err := filepath.Abs(strings.TrimSpace(source))
	if err != nil || source == "" {
		return nil, common.ErrInvalidArgument
	}
	inputs := make([]shellValidationCopiedInput, 0)
	seen := make(map[string]struct{})
	var fileCount int
	var totalBytes int64

	copyExactRef := func(clean string) error {
		clean = filepath.ToSlash(filepath.Clean(clean))
		if clean == "" || clean == "." || !filepath.IsLocal(clean) || managedValidationSandboxPathExcluded(clean) {
			return nil
		}
		if _, dup := seen[clean]; dup {
			return nil
		}
		parts := strings.Split(clean, "/")
		cur := source
		for idx, part := range parts {
			cur = filepath.Join(cur, part)
			info, statErr := os.Lstat(cur)
			if statErr != nil {
				return statErr
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%w: managed validation sandbox rejects workspace symlink %q", common.ErrInvalidArgument, clean)
			}
			if idx < len(parts)-1 {
				if !info.IsDir() {
					return fmt.Errorf("%w: managed validation sandbox rejects special workspace entry %q", common.ErrInvalidArgument, clean)
				}
				continue
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%w: managed validation sandbox rejects special workspace entry %q", common.ErrInvalidArgument, clean)
			}
			input, copyErr := copySingleManagedValidationFile(source, destination, clean, info, &fileCount, &totalBytes)
			if copyErr != nil {
				return copyErr
			}
			seen[clean] = struct{}{}
			inputs = append(inputs, input)
		}
		return nil
	}

	copyTree := func(relDir string) error {
		targetDir := filepath.Join(source, filepath.FromSlash(relDir))
		return filepath.WalkDir(targetDir, func(current string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, relErr := filepath.Rel(source, current)
			if relErr != nil || rel == "." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return common.ErrInvalidArgument
			}
			clean := filepath.ToSlash(filepath.Clean(rel))
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("%w: managed validation sandbox rejects workspace symlink %q", common.ErrInvalidArgument, clean)
			}
			if entry.IsDir() {
				if managedValidationSandboxPathExcluded(clean) {
					return filepath.SkipDir
				}
				return os.MkdirAll(filepath.Join(destination, rel), 0o755)
			}
			if managedValidationSandboxPathExcluded(clean) {
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("%w: managed validation sandbox rejects special workspace entry %q", common.ErrInvalidArgument, clean)
			}
			if _, dup := seen[clean]; dup {
				return nil
			}
			info, infoErr := entry.Info()
			if infoErr != nil {
				return infoErr
			}
			input, copyErr := copySingleManagedValidationFile(source, destination, clean, info, &fileCount, &totalBytes)
			if copyErr != nil {
				return copyErr
			}
			seen[clean] = struct{}{}
			inputs = append(inputs, input)
			return nil
		})
	}

	if err := copyExactRef("go.mod"); err != nil {
		return nil, err
	}
	if _, sumErr := os.Lstat(filepath.Join(source, "go.sum")); sumErr == nil || !os.IsNotExist(sumErr) {
		if err := copyExactRef("go.sum"); err != nil {
			return nil, err
		}
	}
	if err := copyTree(closure.IsolatedPackage); err != nil {
		return nil, err
	}
	for _, pkgDir := range closure.PackageDirs {
		if managedValidationSandboxPathExcluded(pkgDir) {
			return nil, fmt.Errorf("%w: closure package directory %q is excluded", common.ErrInvalidArgument, pkgDir)
		}
		absDir := source
		if pkgDir != "." {
			absDir = filepath.Join(source, filepath.FromSlash(pkgDir))
			if info, statErr := os.Lstat(absDir); statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("%w: closure package directory unavailable %q", common.ErrInvalidArgument, pkgDir)
			}
			if mkErr := os.MkdirAll(filepath.Join(destination, filepath.FromSlash(pkgDir)), 0o755); mkErr != nil {
				return nil, mkErr
			}
		}
		entries, readErr := os.ReadDir(absDir)
		if readErr != nil {
			return nil, readErr
		}
		for _, entry := range entries {
			clean := entry.Name()
			if pkgDir != "." {
				clean = pkgDir + "/" + clean
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("%w: managed validation sandbox rejects workspace symlink %q", common.ErrInvalidArgument, clean)
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" {
					if err := copyTree(clean); err != nil {
						return nil, err
					}
				}
				continue
			}
			if managedValidationSandboxPathExcluded(clean) {
				continue
			}
			if !entry.Type().IsRegular() {
				return nil, fmt.Errorf("%w: managed validation sandbox rejects special workspace entry %q", common.ErrInvalidArgument, clean)
			}
			if _, dup := seen[clean]; dup {
				continue
			}
			info, infoErr := entry.Info()
			if infoErr != nil {
				return nil, infoErr
			}
			input, copyErr := copySingleManagedValidationFile(source, destination, clean, info, &fileCount, &totalBytes)
			if copyErr != nil {
				return nil, copyErr
			}
			seen[clean] = struct{}{}
			inputs = append(inputs, input)
		}
	}
	for _, extraRef := range closure.ExtraFiles {
		if err := copyExactRef(extraRef); err != nil {
			return nil, err
		}
	}
	sort.Slice(inputs, func(i, j int) bool {
		return inputs[i].TargetRef < inputs[j].TargetRef
	})
	return inputs, nil
}

func managedValidationSandboxPathExcluded(ref string) bool {
	for _, part := range strings.Split(filepath.ToSlash(ref), "/") {
		for _, excluded := range managedValidationSandboxExcludedDirectories() {
			if part == excluded {
				return true
			}
		}
	}
	return false
}

func managedValidationSandboxExcludedDirectories() []string {
	return []string{".git", "node_modules", "vendor", "dist", "build", ".workorch-data", ".workorch-workspaces"}
}

func managedValidationEnvironment(base []string, scratch string) []string {
	scratch = strings.TrimSpace(scratch)
	values := make(map[string]string, len(base)+6)
	for _, item := range base {
		key, value, found := strings.Cut(item, "=")
		if found && strings.TrimSpace(key) != "" {
			values[key] = value
		}
	}
	hostHome := strings.TrimSpace(values["HOME"])
	overrides := map[string]string{
		"HOME":           filepath.Join(scratch, "home"),
		"TMPDIR":         filepath.Join(scratch, "tmp"),
		"XDG_CACHE_HOME": filepath.Join(scratch, "cache"),
	}
	// Go's content-addressed build/module caches are owner technical caches, not
	// workspace authority. Reuse their explicit host locations so every managed
	// validation does not cold-compile the toolchain or download dependencies.
	// All recipe-relative writes, HOME, TMPDIR and other XDG caches remain inside
	// the disposable session copy, and at-most-once replay semantics account for
	// these non-authoritative ephemeral cache effects.
	if cache := managedValidationHostCachePath(values["GOCACHE"], hostHome, filepath.Join(".cache", "go-build")); cache != "" {
		overrides["GOCACHE"] = cache
	} else {
		overrides["GOCACHE"] = filepath.Join(scratch, "cache", "go-build")
	}
	if cache := managedValidationHostCachePath(values["GOMODCACHE"], hostHome, filepath.Join("go", "pkg", "mod")); cache != "" {
		overrides["GOMODCACHE"] = cache
	}
	for key, value := range overrides {
		values[key] = value
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	ret := make([]string, 0, len(keys))
	for _, key := range keys {
		ret = append(ret, key+"="+values[key])
	}
	return ret
}

func managedValidationHostCachePath(explicit, hostHome, homeRelative string) string {
	value := strings.TrimSpace(explicit)
	if value == "off" {
		return ""
	}
	if value == "" {
		resolvedHome := strings.TrimSpace(hostHome)
		if resolvedHome == "" {
			if current, err := user.Current(); err == nil {
				resolvedHome = strings.TrimSpace(current.HomeDir)
			}
		}
		if resolvedHome != "" {
			value = filepath.Join(resolvedHome, homeRelative)
		}
	}
	if value == "" || !filepath.IsAbs(value) {
		return ""
	}
	return filepath.Clean(value)
}
