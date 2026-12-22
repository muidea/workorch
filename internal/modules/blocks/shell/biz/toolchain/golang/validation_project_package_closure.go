package golang

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const (
	maxShellClosurePackages   = 56
	maxShellClosureIterations = 4
	maxShellClosureOutputSize = 4 * 1024 * 1024
	maxShellClosureExtraFiles = 32
)

type goListClosureModule struct {
	Path string `json:"Path"`
	Dir  string `json:"Dir"`
}

type goListClosureError struct {
	Err string `json:"Err"`
}

type goListClosurePackage struct {
	ImportPath      string               `json:"ImportPath"`
	Dir             string               `json:"Dir"`
	Standard        bool                 `json:"Standard"`
	ForTest         string               `json:"ForTest"`
	Module          *goListClosureModule `json:"Module"`
	Error           *goListClosureError  `json:"Error"`
	DepsErrors      []goListClosureError `json:"DepsErrors"`
	EmbedFiles      []string             `json:"EmbedFiles"`
	TestEmbedFiles  []string             `json:"TestEmbedFiles"`
	XTestEmbedFiles []string             `json:"XTestEmbedFiles"`
}

func shellClosureWorkspaceEligible(deliverableDirectory, protocol, isolatedPackage string) (string, string, bool) {
	isolatedPackage = path.Clean(strings.TrimSpace(filepath.ToSlash(isolatedPackage)))
	if !shellProjectMultiFailureProtocol(protocol) ||
		isolatedPackage == "" || isolatedPackage == "." || !filepath.IsLocal(isolatedPackage) {
		return "", "", false
	}
	absDeliverable, err := filepath.Abs(strings.TrimSpace(deliverableDirectory))
	if err != nil || absDeliverable == "" {
		return "", "", false
	}
	// Workspaces with go.work or go.work.sum stay on full_project to avoid multi-module closure ambiguity.
	for _, workFile := range []string{"go.work", "go.work.sum"} {
		if _, statErr := os.Lstat(filepath.Join(absDeliverable, workFile)); statErr == nil || !os.IsNotExist(statErr) {
			return "", "", false
		}
	}
	modulePath, ok := parseClosureRootModule(filepath.Join(absDeliverable, "go.mod"))
	if !ok {
		return "", "", false
	}
	return absDeliverable, modulePath, true
}

// resolveShellProjectInputReviewScope computes the exact closure status and
// selective non-.go ExtraFiles for InputReview.Files parity with the sandbox.
func resolveShellProjectInputReviewScope(deliverableDirectory, protocol, isolatedPackage string) (bool, []string) {
	isolatedPackage = path.Clean(strings.TrimSpace(filepath.ToSlash(isolatedPackage)))
	if !shellProjectMultiFailureProtocol(protocol) || isolatedPackage == "" || isolatedPackage == "." || !filepath.IsLocal(isolatedPackage) {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	request := toolchain.CommandRequest{
		ValidationCheckAttestations: []runtimecontract.RuntimeValidationCheckAttestationBinding{
			{ObservationProtocolRef: protocol},
		},
	}
	closure, err := resolveShellProjectValidationClosure(ctx, deliverableDirectory, isolatedPackage, os.Environ(), request)
	if err != nil || closure == nil {
		return false, nil
	}
	return true, slices.Clone(closure.ExtraFiles)
}

// resolveShellProjectValidationClosure determines the narrowest honest sandbox
// scope for a managed multi-failure Go project validation across ordered tiers:
//   - Tier 1 (package_closure): pure in-process local Go package closure (behavior)
//   - Tier 2B (artifact_target_closure): pure non-.go artifact checks (artifact)
//   - Tier 2A (go_module_closure): all local Go packages + selective ExtraFiles
//   - Tier 3 (full_project): fail-closed fallback (returns nil, nil)
func resolveShellProjectValidationClosure(
	ctx context.Context,
	deliverableDirectory, isolatedPackage string,
	env []string,
	request toolchain.CommandRequest,
) (*toolchain.ClosureSpec, error) {
	if ctx == nil || ctx.Err() != nil {
		return nil, nil
	}
	protocol := shellProjectConjunctionProtocolRef
	if len(request.ValidationCheckAttestations) != 0 && request.ValidationCheckAttestations[0].ObservationProtocolRef != "" {
		protocol = request.ValidationCheckAttestations[0].ObservationProtocolRef
	}
	isolatedPackage = path.Clean(strings.TrimSpace(filepath.ToSlash(isolatedPackage)))
	absDeliverable, modulePath, ok := shellClosureWorkspaceEligible(deliverableDirectory, protocol, isolatedPackage)
	if !ok {
		return nil, nil
	}
	listEnv := managedClosureGoListEnv(env)

	if protocol == shellProjectMultiFailureArtifactProtocolRef {
		if artifactClosure := resolveShellArtifactTargetClosure(ctx, absDeliverable, isolatedPackage, modulePath, listEnv); artifactClosure != nil {
			return artifactClosure, nil
		}
		return resolveShellProjectGoModuleClosure(ctx, absDeliverable, isolatedPackage, modulePath, listEnv)
	}

	if !shellProjectRequiresBehavior(protocol) {
		return nil, nil
	}
	pureIsolated, err := shellDirAllowsClosureScope(absDeliverable, isolatedPackage, false)
	if err != nil || !pureIsolated {
		// Allow Tier 2A go_module_closure for isolated packages that use os/exec
		// or os.Getwd (real subprocess tests), while still failing closed on "..".
		return resolveShellProjectGoModuleClosure(ctx, absDeliverable, isolatedPackage, modulePath, listEnv)
	}

	dirSet := map[string]struct{}{}
	selectorSet := map[string]struct{}{}
	extraSet := map[string]struct{}{}
	inspected := map[string]bool{}
	pending := []string{"./" + isolatedPackage}

	for iter := 0; iter < maxShellClosureIterations && len(pending) > 0; iter++ {
		for _, sel := range pending {
			inspected[sel] = true
		}
		pkgs, listOK := runGoListClosureQuery(ctx, absDeliverable, listEnv, pending)
		if !listOK {
			return nil, nil
		}
		var nextPending []string
		for _, pkg := range pkgs {
			if pkg.Error != nil || len(pkg.DepsErrors) > 0 {
				return nil, nil
			}
			if pkg.Standard {
				continue
			}
			if pkg.Dir == "" {
				return nil, nil
			}
			cleanDir := filepath.Clean(pkg.Dir)
			rel, relErr := filepath.Rel(absDeliverable, cleanDir)
			inside := relErr == nil && (rel == "." || (filepath.IsLocal(rel) && !strings.HasPrefix(rel, "..")))
			if !inside {
				if pkg.Module == nil || pkg.Module.Path == modulePath {
					return nil, nil
				}
				continue
			}
			slashDir := filepath.ToSlash(filepath.Clean(rel))
			if toolchain.SandboxPathExcluded(slashDir) {
				return nil, nil
			}
			if slashDir == isolatedPackage || strings.HasPrefix(slashDir, isolatedPackage+"/") {
				if !collectClosureEmbedFiles(slashDir, pkg, extraSet) {
					return nil, nil
				}
				continue
			}
			if slashDir == "workorch_validation" || strings.HasPrefix(slashDir, "workorch_validation/") {
				return nil, nil
			}
			if !collectClosureEmbedFiles(slashDir, pkg, extraSet) {
				return nil, nil
			}
			dirSet[slashDir] = struct{}{}
			selector := "."
			if slashDir != "." {
				selector = "./" + slashDir
			}
			if _, seen := selectorSet[selector]; !seen {
				selectorSet[selector] = struct{}{}
				if len(selectorSet) > maxShellClosurePackages {
					return nil, nil
				}
				if !inspected[selector] {
					nextPending = append(nextPending, selector)
				}
			}
		}
		sort.Strings(nextPending)
		pending = slices.Compact(nextPending)
	}
	if len(pending) > 0 || len(dirSet) == 0 || len(selectorSet) == 0 || len(selectorSet) > maxShellClosurePackages {
		return nil, nil
	}

	packageDirs := make([]string, 0, len(dirSet))
	for dir := range dirSet {
		pureTest, err := shellDirAllowsClosureScope(absDeliverable, dir, true)
		if err != nil || !pureTest {
			return resolveShellProjectGoModuleClosure(ctx, absDeliverable, isolatedPackage, modulePath, listEnv)
		}
		packageDirs = append(packageDirs, dir)
	}
	if !shellModulePackagesIndependentOfUncopiedEntries(absDeliverable, isolatedPackage, dirSet, extraSet) {
		return resolveShellProjectGoModuleClosure(ctx, absDeliverable, isolatedPackage, modulePath, listEnv)
	}
	sort.Strings(packageDirs)

	selectors := make([]string, 0, len(selectorSet))
	for sel := range selectorSet {
		selectors = append(selectors, sel)
	}
	sort.Strings(selectors)

	extraFiles := make([]string, 0, len(extraSet))
	for ref := range extraSet {
		extraFiles = append(extraFiles, ref)
	}
	sort.Strings(extraFiles)

	return &toolchain.ClosureSpec{
		IsolatedPackage:      isolatedPackage,
		RequiredRootFiles:    []string{"go.mod"},
		OptionalRootFiles:    []string{"go.sum"},
		PackageDirs:          packageDirs,
		DeliverableSelectors: selectors,
		ExtraFiles:           extraFiles,
	}, nil
}

func parseClosureRootModule(goModPath string) (string, bool) {
	info, err := os.Lstat(goModPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256*1024 {
		return "", false
	}
	body, err := os.ReadFile(goModPath)
	if err != nil {
		return "", false
	}
	modulePath := ""
	for _, line := range strings.Split(string(body), "\n") {
		code := strings.TrimSpace(strings.SplitN(line, "//", 2)[0])
		if code == "" {
			continue
		}
		fields := strings.Fields(code)
		if len(fields) == 0 {
			continue
		}
		if fields[0] == "replace" {
			return "", false
		}
		if fields[0] == "module" && len(fields) == 2 {
			if modulePath != "" {
				return "", false
			}
			modulePath = strings.Trim(fields[1], "\"")
		}
	}
	return modulePath, modulePath != ""
}

func collectClosureEmbedFiles(relDir string, pkg goListClosurePackage, extraSet map[string]struct{}) bool {
	for _, list := range [][]string{pkg.EmbedFiles, pkg.TestEmbedFiles, pkg.XTestEmbedFiles} {
		for _, item := range list {
			clean := path.Clean(strings.TrimSpace(filepath.ToSlash(item)))
			if clean == "" || clean == "." || strings.Contains(clean, "..") || path.IsAbs(clean) {
				return false
			}
			joined := clean
			if relDir != "." {
				joined = path.Join(relDir, clean)
			}
			if !filepath.IsLocal(joined) || toolchain.SandboxPathExcluded(joined) {
				return false
			}
			extraSet[joined] = struct{}{}
		}
	}
	return true
}

func managedClosureGoListEnv(env []string) []string {
	ret := make([]string, 0, len(env)+2)
	for _, item := range env {
		if strings.HasPrefix(item, "GOFLAGS=") || strings.HasPrefix(item, "GOWORK=") {
			continue
		}
		ret = append(ret, item)
	}
	return append(ret, "GOFLAGS=-trimpath", "GOWORK=off")
}

func runGoListClosureQuery(ctx context.Context, directory string, env, patterns []string) ([]goListClosurePackage, bool) {
	if len(patterns) == 0 || ctx.Err() != nil {
		return nil, false
	}
	args := append([]string{"list", "-deps", "-test", "-json"}, patterns...)
	return runGoListQuery(ctx, directory, env, args)
}

func runGoListQuery(ctx context.Context, directory string, env, args []string) ([]goListClosurePackage, bool) {
	if len(args) == 0 || ctx.Err() != nil {
		return nil, false
	}
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = directory
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		return toolchain.TerminateProcessGroup(cmd.Process.Pid)
	}
	cmd.WaitDelay = 2 * time.Second
	stdout := toolchain.NewLimitedOutputBuffer(maxShellClosureOutputSize)
	stderr := toolchain.NewLimitedOutputBuffer(maxShellClosureOutputSize)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Start()
	if err == nil {
		err = cmd.Wait()
	}
	if cmd.Process != nil {
		_ = toolchain.TerminateProcessGroup(cmd.Process.Pid)
	}
	if err != nil || stdout.Truncated() || stderr.Truncated() || ctx.Err() != nil {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	var pkgs []goListClosurePackage
	for {
		var pkg goListClosurePackage
		if decErr := dec.Decode(&pkg); decErr != nil {
			if decErr == io.EOF {
				break
			}
			return nil, false
		}
		pkgs = append(pkgs, pkg)
	}
	return pkgs, len(pkgs) > 0
}

// shellDirAllowsClosureScope performs a fail-closed AST/literal scan on Go files
// under relDir (recursively when testsOnly == false; direct *_test.go files when
// testsOnly == true). Any parse error, process/dynamic-load import, cwd/caller
// lookup, or ".." path reference rejects closure narrowing.
func shellDirAllowsClosureScope(deliverableDirectory, relDir string, testsOnly bool) (bool, error) {
	targetDir := filepath.Join(deliverableDirectory, filepath.FromSlash(relDir))
	info, err := os.Lstat(targetDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false, err
	}
	var goFiles []string
	if testsOnly {
		entries, readErr := os.ReadDir(targetDir)
		if readErr != nil {
			return false, readErr
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				return false, nil
			}
			if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), "_test.go") {
				goFiles = append(goFiles, filepath.Join(targetDir, entry.Name()))
			}
		}
	} else {
		walkErr := filepath.WalkDir(targetDir, func(current string, entry os.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if current == targetDir {
				return nil
			}
			rel, err := filepath.Rel(targetDir, current)
			if err != nil {
				return err
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("symlink rejects closure")
			}
			if entry.IsDir() {
				if toolchain.SandboxPathExcluded(filepath.ToSlash(rel)) {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".go") {
				goFiles = append(goFiles, current)
			}
			return nil
		})
		if walkErr != nil {
			return false, nil
		}
	}
	fset := token.NewFileSet()
	for _, filePath := range goFiles {
		src, readErr := os.ReadFile(filePath)
		if readErr != nil {
			return false, nil
		}
		parsed, parseErr := parser.ParseFile(fset, filePath, src, parser.ParseComments)
		if parseErr != nil {
			return false, nil
		}
		if !astFileAllowsClosureScope(parsed) {
			return false, nil
		}
	}
	return true, nil
}

func astFileAllowsClosureScope(file *ast.File) bool {
	if file == nil {
		return false
	}
	if astFileHasDirectoryWalk(file) {
		return false
	}
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if strings.HasPrefix(comment.Text, "//go:embed") && strings.Contains(comment.Text, "..") {
				return false
			}
		}
	}
	osAliases := map[string]bool{}
	runtimeAliases := map[string]bool{}
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return false
		}
		switch importPath {
		case "os/exec", "syscall", "plugin":
			return false
		case "os":
			alias := "os"
			if imp.Name != nil {
				if imp.Name.Name == "." {
					return false
				}
				if imp.Name.Name == "_" {
					continue
				}
				alias = imp.Name.Name
			}
			osAliases[alias] = true
		case "runtime":
			alias := "runtime"
			if imp.Name != nil {
				if imp.Name.Name == "." {
					return false
				}
				if imp.Name.Name == "_" {
					continue
				}
				alias = imp.Name.Name
			}
			runtimeAliases[alias] = true
		}
	}
	allowed := true
	ast.Inspect(file, func(node ast.Node) bool {
		if !allowed || node == nil {
			return false
		}
		switch typed := node.(type) {
		case *ast.BasicLit:
			if typed.Kind == token.STRING {
				val, err := strconv.Unquote(typed.Value)
				if err != nil || shellLiteralMayTraverseParent(val) {
					allowed = false
					return false
				}
			}
		case *ast.SelectorExpr:
			ident, ok := typed.X.(*ast.Ident)
			if !ok {
				return true
			}
			if osAliases[ident.Name] && typed.Sel.Name == "Getwd" {
				allowed = false
				return false
			}
			if runtimeAliases[ident.Name] && (typed.Sel.Name == "Caller" || typed.Sel.Name == "CallersFrames") {
				allowed = false
				return false
			}
		}
		return true
	})
	return allowed
}

// shellLiteralMayTraverseParent reports whether a Go string literal contains an
// explicit ".." parent-directory path segment across path, option, or delimiter
// boundaries (including flag/format-prefixed segments such as "-I../outside" or
// "%s../secret"). Pure ellipsis text such as "...", "foo.../bar", or
// "...suffix" is allowed so non-escaping formatting strings do not force
// full_project fallback.
func shellLiteralMayTraverseParent(val string) bool {
	if !strings.Contains(val, "..") {
		return false
	}
	for i := 0; i+2 < len(val); i++ {
		if val[i] == '.' && val[i+1] == '.' && (val[i+2] == '/' || val[i+2] == '\\') {
			if i == 0 || val[i-1] != '.' {
				return true
			}
		}
	}
	for _, segment := range strings.FieldsFunc(val, func(r rune) bool {
		switch r {
		case '/', '\\', '=', ':', ',', ';', '\'', '"', '`', '(', ')', '[', ']', '{', '}':
			return true
		default:
			return r == ' ' || r == '\t' || r == '\n' || r == '\r'
		}
	}) {
		if segment == ".." {
			return true
		}
	}
	return false
}

// resolveShellProjectGoModuleClosure is Tier 2A of managed Go sandbox narrowing
// for both behavior and artifact protocols (including isolated packages using
// os/exec or os.Getwd). It copies every local deliverable Go package directory
// (excluding workorch_validation/) plus go.mod/go.sum/embed files and selective
// referenced non-Go ExtraFiles (excluding unreferenced root docs/configs and
// non-I/O deliverable *_test.go string literals), failing closed to full_project
// if root "." is a Go package, any Go parse/load fails, an isolated package
// walks directories, any literal traverses "..", or make is invoked with an
// uncopied Makefile.
func resolveShellProjectGoModuleClosure(
	ctx context.Context,
	absDeliverable, isolatedPackage, modulePath string,
	listEnv []string,
) (*toolchain.ClosureSpec, error) {
	if ctx == nil || ctx.Err() != nil || absDeliverable == "" || isolatedPackage == "" || modulePath == "" {
		return nil, nil
	}
	patterns, ok := shellModuleDeliverablePackagePatterns(absDeliverable, isolatedPackage)
	if !ok {
		return nil, nil
	}
	pkgs, ok := runGoListQuery(ctx, absDeliverable, listEnv, append([]string{"list", "-json"}, patterns...))
	if !ok {
		return nil, nil
	}
	dirSet := map[string]struct{}{}
	selectorSet := map[string]struct{}{}
	extraSet := map[string]struct{}{}
	for _, pkg := range pkgs {
		if pkg.Error != nil || len(pkg.DepsErrors) > 0 || pkg.Standard || pkg.Dir == "" {
			return nil, nil
		}
		if pkg.Module == nil || pkg.Module.Path != modulePath {
			return nil, nil
		}
		rel, relErr := filepath.Rel(absDeliverable, filepath.Clean(pkg.Dir))
		inside := relErr == nil && (rel == "." || (filepath.IsLocal(rel) && !strings.HasPrefix(rel, "..")))
		if !inside {
			return nil, nil
		}
		slashDir := filepath.ToSlash(filepath.Clean(rel))
		if toolchain.SandboxPathExcluded(slashDir) {
			return nil, nil
		}
		if slashDir == "." {
			return nil, nil
		}
		if slashDir == isolatedPackage || strings.HasPrefix(slashDir, isolatedPackage+"/") {
			if !collectClosureEmbedFiles(slashDir, pkg, extraSet) {
				return nil, nil
			}
			continue
		}
		if slashDir == "workorch_validation" || strings.HasPrefix(slashDir, "workorch_validation/") {
			continue
		}
		if !collectClosureEmbedFiles(slashDir, pkg, extraSet) {
			return nil, nil
		}
		dirSet[slashDir] = struct{}{}
		selector := "./" + slashDir
		selectorSet[selector] = struct{}{}
		if len(selectorSet) > maxShellClosurePackages {
			return nil, nil
		}
	}
	if len(dirSet) == 0 || len(selectorSet) == 0 || len(selectorSet) > maxShellClosurePackages {
		return nil, nil
	}
	selectedExtras, ok := collectShellModuleSelectiveExtraFiles(absDeliverable, isolatedPackage, dirSet, extraSet)
	if !ok {
		return nil, nil
	}
	for _, ref := range selectedExtras {
		extraSet[ref] = struct{}{}
	}
	packageDirs := make([]string, 0, len(dirSet))
	for dir := range dirSet {
		packageDirs = append(packageDirs, dir)
	}
	sort.Strings(packageDirs)

	selectors := make([]string, 0, len(selectorSet))
	for sel := range selectorSet {
		selectors = append(selectors, sel)
	}
	sort.Strings(selectors)

	extraFiles := make([]string, 0, len(extraSet))
	for ref := range extraSet {
		extraFiles = append(extraFiles, ref)
	}
	sort.Strings(extraFiles)

	return &toolchain.ClosureSpec{
		IsolatedPackage:      isolatedPackage,
		RequiredRootFiles:    []string{"go.mod"},
		OptionalRootFiles:    []string{"go.sum"},
		PackageDirs:          packageDirs,
		DeliverableSelectors: selectors,
		ExtraFiles:           extraFiles,
	}, nil
}

func shellModuleDeliverablePackagePatterns(absDeliverable, isolatedPackage string) ([]string, bool) {
	deliverableDirs := map[string]struct{}{}
	walkErr := filepath.WalkDir(absDeliverable, func(current string, entry os.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if current == absDeliverable {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink rejects go_module_closure")
		}
		rel, relErr := filepath.Rel(absDeliverable, current)
		if relErr != nil || rel == "." || !filepath.IsLocal(rel) || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("invalid relative path")
		}
		clean := filepath.ToSlash(filepath.Clean(rel))
		if entry.IsDir() {
			if toolchain.SandboxPathExcluded(clean) || clean == "workorch_validation" || strings.HasPrefix(clean, "workorch_validation/") || path.Base(clean) == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if toolchain.SandboxPathExcluded(clean) || clean == "workorch_validation" || strings.HasPrefix(clean, "workorch_validation/") {
			return nil
		}
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".go") {
			return nil
		}
		dir := path.Dir(clean)
		if dir == "." {
			return fmt.Errorf("root go package falls back to full_project")
		}
		deliverableDirs[dir] = struct{}{}
		if len(deliverableDirs) > maxShellClosurePackages {
			return fmt.Errorf("deliverable package count exceeds closure bound")
		}
		return nil
	})
	if walkErr != nil || len(deliverableDirs) == 0 || len(deliverableDirs) > maxShellClosurePackages {
		return nil, false
	}
	dirs := make([]string, 0, len(deliverableDirs))
	for dir := range deliverableDirs {
		dirs = append(dirs, "./"+dir)
	}
	sort.Strings(dirs)
	return append([]string{"./" + isolatedPackage}, dirs...), true
}

func shellClosureWillCopyFile(clean, isolatedPackage string, dirSet, extraSet map[string]struct{}) bool {
	if clean == "go.mod" || clean == "go.sum" {
		return true
	}
	if clean == isolatedPackage || strings.HasPrefix(clean, isolatedPackage+"/") {
		return true
	}
	if _, ok := extraSet[clean]; ok {
		return true
	}
	parent := path.Dir(clean)
	if _, ok := dirSet[parent]; ok {
		return true
	}
	for pkgDir := range dirSet {
		if strings.HasPrefix(clean, pkgDir+"/testdata/") {
			return true
		}
	}
	return false
}

func shellModulePackagesIndependentOfUncopiedEntries(absDeliverable, isolatedPackage string, dirSet, extraSet map[string]struct{}) bool {
	uncopiedRel := map[string]struct{}{}
	uncopiedBase := map[string]struct{}{}
	uncopiedDirs := map[string]struct{}{}
	copiedDirAncestors := map[string]struct{}{}
	markCopiedAncestors := func(clean string) {
		for dir := path.Dir(clean); dir != "" && dir != "."; dir = path.Dir(dir) {
			copiedDirAncestors[dir] = struct{}{}
		}
	}
	markCopiedAncestors(isolatedPackage + "/_")
	for pkgDir := range dirSet {
		if pkgDir != "" && pkgDir != "." {
			copiedDirAncestors[pkgDir] = struct{}{}
			markCopiedAncestors(pkgDir)
		}
	}
	for extra := range extraSet {
		markCopiedAncestors(extra)
	}

	walkErr := filepath.WalkDir(absDeliverable, func(current string, entry os.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if current == absDeliverable {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink rejects closure")
		}
		rel, relErr := filepath.Rel(absDeliverable, current)
		if relErr != nil || rel == "." || !filepath.IsLocal(rel) || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("invalid relative path")
		}
		clean := filepath.ToSlash(filepath.Clean(rel))
		if entry.IsDir() {
			if toolchain.SandboxPathExcluded(clean) || clean == "workorch_validation" || strings.HasPrefix(clean, "workorch_validation/") {
				return filepath.SkipDir
			}
			return nil
		}
		if toolchain.SandboxPathExcluded(clean) || clean == "workorch_validation" || strings.HasPrefix(clean, "workorch_validation/") {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("special entry rejects closure")
		}
		if shellClosureWillCopyFile(clean, isolatedPackage, dirSet, extraSet) {
			return nil
		}
		uncopiedRel[clean] = struct{}{}
		uncopiedBase[path.Base(clean)] = struct{}{}
		if slash := strings.IndexByte(clean, '/'); slash > 0 {
			dir := path.Dir(clean)
			for {
				parent := path.Dir(dir)
				if parent == "." {
					if _, hasCopied := copiedDirAncestors[dir]; !hasCopied {
						uncopiedDirs[dir] = struct{}{}
					}
					break
				}
				if _, hasCopied := copiedDirAncestors[parent]; hasCopied {
					if _, selfCopied := copiedDirAncestors[dir]; !selfCopied {
						uncopiedDirs[dir] = struct{}{}
					}
					break
				}
				dir = parent
			}
		}
		return nil
	})
	if walkErr != nil {
		return false
	}
	if len(uncopiedRel) == 0 {
		return true
	}
	_, hasMake := uncopiedBase["Makefile"]
	_, hasLowerMake := uncopiedBase["makefile"]
	_, hasGNUMake := uncopiedBase["GNUmakefile"]
	hasUncopiedMake := hasMake || hasLowerMake || hasGNUMake

	fset := token.NewFileSet()
	for pkgDir := range dirSet {
		targetDir := filepath.Join(absDeliverable, filepath.FromSlash(pkgDir))
		entries, readErr := os.ReadDir(targetDir)
		if readErr != nil {
			return false
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				return false
			}
			if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			filePath := filepath.Join(targetDir, entry.Name())
			src, err := os.ReadFile(filePath)
			if err != nil {
				return false
			}
			parsed, parseErr := parser.ParseFile(fset, filePath, src, parser.ParseComments)
			if parseErr != nil {
				return false
			}
			for _, group := range parsed.Comments {
				for _, comment := range group.List {
					if strings.HasPrefix(comment.Text, "//go:embed") && strings.Contains(comment.Text, "..") {
						return false
					}
				}
			}
			allowed := true
			ast.Inspect(parsed, func(node ast.Node) bool {
				if !allowed || node == nil {
					return false
				}
				lit, ok := node.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				val, err := strconv.Unquote(lit.Value)
				if err != nil || shellLiteralReferencesUncopiedEntry(val, uncopiedRel, uncopiedBase, uncopiedDirs, hasUncopiedMake) {
					allowed = false
					return false
				}
				return true
			})
			if !allowed {
				return false
			}
		}
	}
	return true
}

func shellLiteralReferencesUncopiedEntry(val string, uncopiedRel, uncopiedBase, uncopiedDirs map[string]struct{}, hasUncopiedMake bool) bool {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return false
	}
	normalized := filepath.ToSlash(trimmed)
	if _, ok := uncopiedRel[normalized]; ok {
		return true
	}
	if _, ok := uncopiedDirs[normalized]; ok {
		return true
	}
	for rel := range uncopiedRel {
		if strings.Contains(rel, "/") && strings.Contains(normalized, rel) {
			return true
		}
	}
	for dir := range uncopiedDirs {
		if strings.HasPrefix(normalized, dir+"/") || strings.Contains(normalized, "/"+dir+"/") || strings.HasSuffix(normalized, "/"+dir) {
			return true
		}
	}
	if hasUncopiedMake && (trimmed == "make" || trimmed == "gmake") {
		return true
	}
	for _, seg := range strings.FieldsFunc(normalized, func(r rune) bool {
		switch r {
		case '/', '\\', '=', ':', ',', ';', '\'', '"', '`', '(', ')', '[', ']', '{', '}', ' ', '\t', '\n', '\r':
			return true
		default:
			return false
		}
	}) {
		if _, ok := uncopiedBase[seg]; ok {
			return true
		}
		if _, ok := uncopiedDirs[seg]; ok {
			return true
		}
	}
	return false
}

// resolveShellArtifactTargetClosure is Tier 2B for pure non-.go artifact checks
// (e.g. README/docs/config verification under project-multi-failure-artifact).
// It copies go.mod/go.sum, isolatedPackage, and only the exact referenced
// non-.go workspace files — excluding cmd/, internal/, and unrelated Go code so
// formatting or code edits do not invalidate pure documentation/config receipts.
func resolveShellArtifactTargetClosure(
	ctx context.Context,
	absDeliverable, isolatedPackage, modulePath string,
	listEnv []string,
) *toolchain.ClosureSpec {
	if ctx == nil || ctx.Err() != nil || absDeliverable == "" || isolatedPackage == "" || modulePath == "" {
		return nil
	}
	pkgs, listOK := runGoListClosureQuery(ctx, absDeliverable, listEnv, []string{"./" + isolatedPackage})
	if !listOK {
		return nil
	}
	extraSet := map[string]struct{}{}
	for _, pkg := range pkgs {
		if pkg.Error != nil || len(pkg.DepsErrors) > 0 {
			return nil
		}
		if pkg.Standard {
			continue
		}
		if pkg.Dir == "" {
			return nil
		}
		rel, relErr := filepath.Rel(absDeliverable, filepath.Clean(pkg.Dir))
		inside := relErr == nil && (rel == "." || (filepath.IsLocal(rel) && !strings.HasPrefix(rel, "..")))
		if !inside {
			if pkg.Module == nil || pkg.Module.Path == modulePath {
				return nil
			}
			continue
		}
		slashDir := filepath.ToSlash(filepath.Clean(rel))
		if slashDir == isolatedPackage || strings.HasPrefix(slashDir, isolatedPackage+"/") {
			if !collectClosureEmbedFiles(slashDir, pkg, extraSet) {
				return nil
			}
			continue
		}
		// Imports a local deliverable Go package -> use Tier 2A go_module_closure.
		return nil
	}

	uncopied, ok := scanShellClosureUncopiedEntries(absDeliverable, isolatedPackage, nil, extraSet)
	if !ok {
		return nil
	}
	// Reject any artifact test that uses process execution, Go AST/build tooling,
	// or unbounded directory walking, so gofmt / go build / repo-wide checks
	// fall through cleanly to Tier 2A go_module_closure.
	targetDir := filepath.Join(absDeliverable, filepath.FromSlash(isolatedPackage))
	goFiles, walkOK := listShellClosureGoFiles(targetDir)
	if !walkOK || len(goFiles) == 0 {
		return nil
	}
	fset := token.NewFileSet()
	for _, filePath := range goFiles {
		src, err := os.ReadFile(filePath)
		if err != nil {
			return nil
		}
		parsed, parseErr := parser.ParseFile(fset, filePath, src, parser.ParseComments)
		if parseErr != nil {
			return nil
		}
		for _, group := range parsed.Comments {
			for _, comment := range group.List {
				if strings.HasPrefix(comment.Text, "//go:embed") && strings.Contains(comment.Text, "..") {
					return nil
				}
			}
		}
		for _, imp := range parsed.Imports {
			impPath, unqErr := strconv.Unquote(imp.Path.Value)
			if unqErr != nil {
				return nil
			}
			switch impPath {
			case "os/exec", "syscall", "plugin",
				"go/ast", "go/parser", "go/build", "go/types", "go/token":
				return nil
			}
			if strings.HasPrefix(impPath, "golang.org/x/tools") {
				return nil
			}
		}
		if astFileHasDirectoryWalk(parsed) {
			return nil
		}
		allowed := true
		ast.Inspect(parsed, func(node ast.Node) bool {
			if !allowed || node == nil {
				return false
			}
			lit, ok := node.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			val, err := strconv.Unquote(lit.Value)
			if err != nil || shellLiteralMayTraverseParent(val) {
				allowed = false
				return false
			}
			trimmed := strings.TrimSpace(val)
			if trimmed == "gofmt" || trimmed == "go.work" || trimmed == "go.work.sum" || trimmed == "Makefile" {
				allowed = false
				return false
			}
			if strings.HasSuffix(trimmed, ".go") {
				allowed = false
				return false
			}
			matched, matchOK := matchShellSelectiveUncopiedFiles(val, uncopied)
			if !matchOK {
				allowed = false
				return false
			}
			for _, ref := range matched {
				if strings.HasSuffix(ref, ".go") {
					allowed = false
					return false
				}
				extraSet[ref] = struct{}{}
				if len(extraSet) > maxShellClosureExtraFiles {
					allowed = false
					return false
				}
			}
			return true
		})
		if !allowed {
			return nil
		}
	}
	extraFiles := make([]string, 0, len(extraSet))
	for ref := range extraSet {
		extraFiles = append(extraFiles, ref)
	}
	sort.Strings(extraFiles)
	return &toolchain.ClosureSpec{
		IsolatedPackage:   isolatedPackage,
		RequiredRootFiles: []string{"go.mod"},
		OptionalRootFiles: []string{"go.sum"},
		ExtraFiles:        extraFiles,
	}
}

type shellClosureUncopiedIndex struct {
	rel        map[string]struct{}
	baseToRels map[string][]string
	dirs       map[string]struct{}
	hasMake    bool
}

func scanShellClosureUncopiedEntries(absDeliverable, isolatedPackage string, dirSet, extraSet map[string]struct{}) (shellClosureUncopiedIndex, bool) {
	idx := shellClosureUncopiedIndex{
		rel:        map[string]struct{}{},
		baseToRels: map[string][]string{},
		dirs:       map[string]struct{}{},
	}
	copiedDirAncestors := map[string]struct{}{}
	markCopiedAncestors := func(clean string) {
		for dir := path.Dir(clean); dir != "" && dir != "."; dir = path.Dir(dir) {
			copiedDirAncestors[dir] = struct{}{}
		}
	}
	markCopiedAncestors(isolatedPackage + "/_")
	for pkgDir := range dirSet {
		if pkgDir != "" && pkgDir != "." {
			copiedDirAncestors[pkgDir] = struct{}{}
			markCopiedAncestors(pkgDir)
		}
	}
	for extra := range extraSet {
		markCopiedAncestors(extra)
	}
	walkErr := filepath.WalkDir(absDeliverable, func(current string, entry os.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if current == absDeliverable {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink rejects closure")
		}
		rel, relErr := filepath.Rel(absDeliverable, current)
		if relErr != nil || rel == "." || !filepath.IsLocal(rel) || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("invalid relative path")
		}
		clean := filepath.ToSlash(filepath.Clean(rel))
		if entry.IsDir() {
			if toolchain.SandboxPathExcluded(clean) || clean == "workorch_validation" || strings.HasPrefix(clean, "workorch_validation/") {
				return filepath.SkipDir
			}
			return nil
		}
		if toolchain.SandboxPathExcluded(clean) || clean == "workorch_validation" || strings.HasPrefix(clean, "workorch_validation/") {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("special entry rejects closure")
		}
		if shellClosureWillCopyFile(clean, isolatedPackage, dirSet, extraSet) {
			return nil
		}
		idx.rel[clean] = struct{}{}
		base := path.Base(clean)
		idx.baseToRels[base] = append(idx.baseToRels[base], clean)
		if base == "Makefile" || base == "makefile" || base == "GNUmakefile" {
			idx.hasMake = true
		}
		if slash := strings.IndexByte(clean, '/'); slash > 0 {
			dir := path.Dir(clean)
			for {
				parent := path.Dir(dir)
				if parent == "." {
					if _, hasCopied := copiedDirAncestors[dir]; !hasCopied {
						idx.dirs[dir] = struct{}{}
					}
					break
				}
				if _, hasCopied := copiedDirAncestors[parent]; hasCopied {
					if _, selfCopied := copiedDirAncestors[dir]; !selfCopied {
						idx.dirs[dir] = struct{}{}
					}
					break
				}
				dir = parent
			}
		}
		return nil
	})
	return idx, walkErr == nil
}

func listShellClosureGoFiles(targetDir string) ([]string, bool) {
	var goFiles []string
	err := filepath.WalkDir(targetDir, func(current string, entry os.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if current == targetDir {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink rejects closure")
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".go") {
			goFiles = append(goFiles, current)
		}
		return nil
	})
	return goFiles, err == nil
}

// collectShellModuleSelectiveExtraFiles scans isolatedPackage and all local
// deliverable packages for references to uncopied non-.go files. Instead of
// failing closed to full_project on any single referenced file (such as
// main.go naming "mcp-config.json"), it returns the exact referenced files for
// ExtraFiles so unrelated docs (such as README.md) stay outside the sandbox.
// Pure string-matching unit tests (*_test.go without file/exec I/O) do not
// pull in referenced filenames.
func collectShellModuleSelectiveExtraFiles(absDeliverable, isolatedPackage string, dirSet, extraSet map[string]struct{}) ([]string, bool) {
	uncopied, ok := scanShellClosureUncopiedEntries(absDeliverable, isolatedPackage, dirSet, extraSet)
	if !ok {
		return nil, false
	}
	if len(uncopied.rel) == 0 {
		return nil, true
	}
	selected := map[string]struct{}{}
	fset := token.NewFileSet()

	scanDir := func(relDir string, isIsolated bool) bool {
		targetDir := filepath.Join(absDeliverable, filepath.FromSlash(relDir))
		entries, readErr := os.ReadDir(targetDir)
		if readErr != nil {
			return false
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				return false
			}
			if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			filePath := filepath.Join(targetDir, entry.Name())
			src, err := os.ReadFile(filePath)
			if err != nil {
				return false
			}
			parsed, parseErr := parser.ParseFile(fset, filePath, src, parser.ParseComments)
			if parseErr != nil {
				return false
			}
			for _, group := range parsed.Comments {
				for _, comment := range group.List {
					if strings.HasPrefix(comment.Text, "//go:embed") && strings.Contains(comment.Text, "..") {
						return false
					}
				}
			}
			if isIsolated && astFileHasDirectoryWalk(parsed) {
				return false
			}
			isDeliverableTest := !isIsolated && strings.HasSuffix(entry.Name(), "_test.go")
			scanFileRefs := !isDeliverableTest || astFileHasFilesystemOrExecIO(parsed)
			allowed := true
			ast.Inspect(parsed, func(node ast.Node) bool {
				if !allowed || node == nil {
					return false
				}
				lit, ok := node.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				val, err := strconv.Unquote(lit.Value)
				if err != nil {
					allowed = false
					return false
				}
				trimmed := strings.TrimSpace(val)
				if shellLiteralMayTraverseParent(val) {
					allowed = false
					return false
				}
				if uncopied.hasMake && (trimmed == "make" || trimmed == "gmake") {
					allowed = false
					return false
				}
				if !scanFileRefs {
					return true
				}
				matched, matchOK := matchShellSelectiveUncopiedFiles(val, uncopied)
				if !matchOK {
					allowed = false
					return false
				}
				for _, ref := range matched {
					selected[ref] = struct{}{}
					if len(selected) > maxShellClosureExtraFiles {
						allowed = false
						return false
					}
				}
				return true
			})
			if !allowed {
				return false
			}
		}
		return true
	}

	if !scanDir(isolatedPackage, true) {
		return nil, false
	}
	for pkgDir := range dirSet {
		if !scanDir(pkgDir, false) {
			return nil, false
		}
	}
	out := make([]string, 0, len(selected))
	for ref := range selected {
		out = append(out, ref)
	}
	sort.Strings(out)
	return out, true
}

func matchShellSelectiveUncopiedFiles(val string, uncopied shellClosureUncopiedIndex) ([]string, bool) {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return nil, true
	}
	normalized := filepath.ToSlash(trimmed)
	if _, ok := uncopied.rel[normalized]; ok {
		return []string{normalized}, true
	}
	if _, ok := uncopied.dirs[normalized]; ok {
		return nil, false
	}
	for dir := range uncopied.dirs {
		if strings.HasPrefix(normalized, dir+"/") || strings.Contains(normalized, "/"+dir+"/") || strings.HasSuffix(normalized, "/"+dir) {
			return nil, false
		}
	}
	var matched []string
	seen := map[string]struct{}{}
	addUnique := func(rel string) {
		if _, ok := seen[rel]; !ok {
			seen[rel] = struct{}{}
			matched = append(matched, rel)
		}
	}
	for rel := range uncopied.rel {
		if strings.Contains(rel, "/") && strings.Contains(normalized, rel) {
			addUnique(rel)
		}
	}
	for _, seg := range strings.FieldsFunc(normalized, func(r rune) bool {
		switch r {
		case '/', '\\', '=', ':', ',', ';', '\'', '"', '`', '(', ')', '[', ']', '{', '}', ' ', '\t', '\n', '\r':
			return true
		default:
			return false
		}
	}) {
		if _, isDir := uncopied.dirs[seg]; isDir {
			return nil, false
		}
		rels, hasBase := uncopied.baseToRels[seg]
		if !hasBase {
			continue
		}
		// Avoid false positives like "planning" matching a root file named "plan":
		// match segments only when the basename has an extension or equals the full literal.
		if !strings.Contains(seg, ".") && trimmed != seg {
			continue
		}
		if len(rels) == 1 {
			addUnique(rels[0])
		} else {
			return nil, false
		}
	}
	return matched, true
}

func astFileHasFilesystemOrExecIO(file *ast.File) bool {
	if file == nil {
		return false
	}
	osAliases := map[string]bool{}
	fpAliases := map[string]bool{}
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return true
		}
		alias := path.Base(importPath)
		if imp.Name != nil {
			if imp.Name.Name == "." {
				return true
			}
			if imp.Name.Name == "_" {
				continue
			}
			alias = imp.Name.Name
		}
		switch importPath {
		case "os/exec", "io/fs", "io/ioutil", "embed", "syscall", "plugin":
			return true
		case "os":
			osAliases[alias] = true
		case "path/filepath":
			fpAliases[alias] = true
		}
	}
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		if found || node == nil {
			return false
		}
		sel, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		ident, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		if osAliases[ident.Name] {
			switch sel.Sel.Name {
			case "ReadFile", "Open", "OpenFile", "OpenRoot", "ReadDir", "Stat", "Lstat", "Create", "WriteFile", "CreateTemp":
				found = true
				return false
			}
		}
		if fpAliases[ident.Name] {
			switch sel.Sel.Name {
			case "Walk", "WalkDir", "Glob":
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func astFileHasDirectoryWalk(file *ast.File) bool {
	if file == nil {
		return false
	}
	osAliases := map[string]bool{}
	fpAliases := map[string]bool{}
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return true
		}
		alias := path.Base(importPath)
		if imp.Name != nil {
			if imp.Name.Name == "." {
				return true
			}
			if imp.Name.Name == "_" {
				continue
			}
			alias = imp.Name.Name
		}
		if importPath == "os" {
			osAliases[alias] = true
		} else if importPath == "path/filepath" {
			fpAliases[alias] = true
		}
	}
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		if found || node == nil {
			return false
		}
		sel, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		ident, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		if osAliases[ident.Name] && sel.Sel.Name == "ReadDir" {
			found = true
			return false
		}
		if fpAliases[ident.Name] && (sel.Sel.Name == "Walk" || sel.Sel.Name == "WalkDir" || sel.Sel.Name == "Glob") {
			found = true
			return false
		}
		return true
	})
	return found
}
