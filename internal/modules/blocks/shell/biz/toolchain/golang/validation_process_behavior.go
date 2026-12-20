package golang

import (
	"context"
	"errors"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const maxShellProcessCoverageFiles = 128

var errShellProcessBehaviorInstrumentationDefect = errors.New("process behavior instrumentation defect")

func shellRequiresEntrypointBehavior(request toolchain.CommandRequest) bool {
	return len(request.ValidationCheckAttestations) != 0 && shellEntrypointObservationProtocol(request.ValidationCheckAttestations[0].ObservationProtocolRef)
}

func shellEntrypointHasSupplement(request toolchain.CommandRequest) bool {
	if !shellRequiresEntrypointBehavior(request) {
		return false
	}
	for _, check := range request.ValidationCheckAttestations {
		if check.SupplementalNativeCheckRef != "" {
			return true
		}
	}
	return false
}

// The fresh directory and conversion output belong to this one managed
// session. Neither the provider nor the test chooses an evidence artifact to
// import. GOFLAGS instruments Go children built by the harness; GOCOVERDIR
// collects executed binaries, not successful builds or stdout declarations.
func prepareShellProcessBehavior(request toolchain.CommandRequest, directory string) (string, error) {
	if !shellRequiresEntrypointBehavior(request) || !shellRequiresWorkspaceBehavior(request) {
		return "", nil
	}
	if inspection := inspectShellNativeValidationChecks(directory, request.EffectiveValidationTargetRefs(), request.ValidationCheckAttestations); inspection.Code != "" {
		return "", fmt.Errorf("native entrypoint input is not ready: %s", inspection.Code)
	}
	directory, err := os.MkdirTemp(request.ValidationScratchDirectory, "process-behavior-")
	if err != nil {
		return "", err
	}
	// go test sets its own GOCOVERDIR immediately before starting each test
	// binary. Restore the session-owned child directory at that exact boundary,
	// without injecting a TestMain/init or changing any verification source.
	wrapper := filepath.Join(directory, "test-exec")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nexec env GOCOVERDIR=\"${WORKORCH_PROCESS_COVERDIR:?}\" \"$@\"\n"), 0700); err != nil {
		return "", err
	}
	return directory, nil
}

func shellProcessBehaviorArgs(args []string, directory string) []string {
	if directory == "" {
		return args
	}
	return append([]string{args[0], "-exec=" + strconv.Quote(filepath.Join(directory, "test-exec"))}, args[1:]...)
}

func shellProcessBehaviorEnvironment(env []string, directory string, testArgs []string) []string {
	if directory == "" {
		return env
	}
	ret := make([]string, 0, len(env)+2)
	for _, value := range env {
		if strings.HasPrefix(value, "GOFLAGS=") || strings.HasPrefix(value, "GOCOVERDIR=") || strings.HasPrefix(value, "WORKORCH_PROCESS_COVERDIR=") {
			continue
		}
		ret = append(ret, value)
	}
	coverage := "-coverpkg=./..."
	for _, arg := range testArgs {
		if strings.HasPrefix(arg, "-coverpkg=") {
			coverage = arg
			break
		}
	}
	// Atomic retains real execution counts and is compatible with inherited
	// nested go test -race. Count mode would make valid reviewed race commands
	// fail solely because of owner instrumentation, not the delivery behavior.
	return append(ret, "GOFLAGS=-cover -covermode=atomic "+coverage+" -trimpath", "GOCOVERDIR="+directory, "WORKORCH_PROCESS_COVERDIR="+directory)
}

// This observation supplies execution grounding only. The native test must
// still pass its actual protocol/semantic assertions. Non-Go backends may run
// normally but their execution is not Go workspace implementation coverage.
func shellProcessBehaviorTargets(ctx context.Context, command, workspace, directory string, env, refs []string) ([]string, error) {
	if directory == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, err
	}
	if len(entries) == 1 && entries[0].Name() == "test-exec" {
		return nil, nil // An in-process test need not create a child process.
	}
	if len(entries) > maxShellProcessCoverageFiles {
		return nil, fmt.Errorf("process behavior observation exceeds file bound")
	}
	var bytes int64
	metadata, counters := false, false
	for _, entry := range entries {
		info, infoErr := entry.Info()
		if infoErr != nil || !info.Mode().IsRegular() || entry.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("process behavior observation contains a non-regular artifact")
		}
		if entry.Name() == "test-exec" {
			continue
		}
		bytes += info.Size()
		if bytes > maxNativeCheckSourceBytes {
			return nil, fmt.Errorf("process behavior observation exceeds byte bound")
		}
		switch {
		case strings.HasPrefix(entry.Name(), "covmeta."):
			metadata = true
		case strings.HasPrefix(entry.Name(), "covcounters."):
			counters = true
		default:
			return nil, fmt.Errorf("process behavior observation contains an unknown artifact")
		}
	}
	if !metadata || !counters {
		return nil, fmt.Errorf("%w: process behavior observation is incomplete", errShellProcessBehaviorInstrumentationDefect)
	}
	// Conversion is a bounded Shell-private substep of the same operation,
	// sharing its deadline, process cleanup and scratch lifetime. It is not a
	// new Runtime operation, receipt, recovery lane or state machine.
	convertCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	profile := filepath.Join(directory, "observed.cover")
	tools := resolvedGoToolPaths()
	var cmd *exec.Cmd
	if tools.covdata != "" && shellCanUseResolvedGoTool(command, env) {
		cmd = exec.CommandContext(convertCtx, tools.covdata, "textfmt", "-i="+directory, "-o="+profile)
	} else {
		cmd = exec.CommandContext(convertCtx, command, "tool", "covdata", "textfmt", "-i="+directory, "-o="+profile)
	}
	cmd.Dir = workspace
	cmd.Env = shellBehaviorEnvironment(env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		return toolchain.TerminateProcessGroup(cmd.Process.Pid)
	}
	cmd.WaitDelay = 2 * time.Second
	output := toolchain.NewLimitedOutputBuffer(toolchain.MaxCommandOutputBytes)
	cmd.Stdout, cmd.Stderr = output, output
	if err := cmd.Run(); err != nil {
		if cmd.Process != nil {
			_ = toolchain.TerminateProcessGroup(cmd.Process.Pid)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("process behavior coverage conversion failed: %w", ctxErr)
		}
		if convErr := convertCtx.Err(); convErr != nil {
			return nil, fmt.Errorf("process behavior coverage conversion failed: %w", convErr)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("%w: process behavior coverage conversion failed", errShellProcessBehaviorInstrumentationDefect)
		}
		return nil, fmt.Errorf("process behavior coverage conversion failed")
	}
	if err := toolchain.TerminateProcessGroup(cmd.Process.Pid); err != nil {
		return nil, fmt.Errorf("process behavior coverage conversion cleanup failed")
	}
	if output.Truncated() {
		return nil, fmt.Errorf("process behavior coverage conversion output truncated")
	}
	if strings.TrimSpace(output.String()) != "" {
		// covdata can report an incomplete/mismatched input as a warning with
		// exit zero. Do not silently accept a partial conversion.
		return nil, fmt.Errorf("%w: process behavior coverage conversion is incomplete", errShellProcessBehaviorInstrumentationDefect)
	}
	targets, err := shellWorkspaceBehaviorTargets(workspace, profile, refs)
	return canonicalShellBehaviorTargets(targets), err
}

func canonicalShellBehaviorTargets(refs []string) []string {
	refs = toolchain.NormalizeStrings(refs)
	slices.Sort(refs)
	return slices.Compact(refs)
}

func shellEntrypointSourceSnapshot(directory string) (map[string]string, error) {
	observed, err := toolchain.WorkspaceFileRevisions(directory, true)
	if err != nil {
		return nil, err
	}
	for ref := range observed {
		base := filepath.Base(ref)
		if !strings.HasSuffix(ref, ".go") && base != "go.mod" && base != "go.sum" && base != "go.work" {
			delete(observed, ref)
		}
	}
	return observed, nil
}

const (
	shellDefectMsgGOFLAGSOverwrite    = "instrumentation defect: validation input overwrites GOFLAGS (inherit owner GOFLAGS/GOCOVERDIR unmodified)"
	shellDefectMsgBareCoverFlag       = "instrumentation defect: validation input passes bare -cover/mode:set (inherit owner GOFLAGS without passing -cover)"
	shellDefectMsgGOCOVERDIROverwrite = "instrumentation defect: validation input overwrites GOCOVERDIR (inherit owner GOCOVERDIR unmodified)"
)

func shellProcessBehaviorInstrumentationDefectLocations(
	directory string,
	checks []runtimecontract.RuntimeValidationCheckAttestationBinding,
	observationErr error,
) []runtimecontract.RuntimeValidationFailureLocation {
	isolatedPkg, _ := shellIsolatedValidationPackage(checks)
	primaryTarget := ""
	if len(checks) > 0 {
		primaryTarget = shellReviewedNativeCheckTarget(checks[0].NativeCheckRef)
	}
	var locations []runtimecontract.RuntimeValidationFailureLocation
	seen := map[string]struct{}{}
	addLocation := func(targetRef string, line int, message string) {
		if targetRef == "" || line < 1 || message == "" {
			return
		}
		key := fmt.Sprintf("%s\x00%d\x00%s", targetRef, line, message)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		locations = append(locations, runtimecontract.RuntimeValidationFailureLocation{
			TargetRef: targetRef,
			Line:      line,
			Message:   message,
		})
	}

	if strings.TrimSpace(directory) != "" && isolatedPkg != "" {
		if root, err := os.OpenRoot(directory); err == nil {
			defer root.Close()
			if dirFile, openErr := root.Open(filepath.FromSlash(isolatedPkg)); openErr == nil {
				entries, readErr := dirFile.ReadDir(-1)
				dirFile.Close()
				if readErr == nil {
					fset := token.NewFileSet()
					remaining := int64(maxNativeCheckSourceBytes)
					for _, entry := range entries {
						if !strings.HasSuffix(entry.Name(), ".go") {
							continue
						}
						rel := filepath.Join(filepath.FromSlash(isolatedPkg), entry.Name())
						info, lstatErr := root.Lstat(rel)
						if lstatErr != nil || !info.Mode().IsRegular() || info.Size() > remaining {
							continue
						}
						f, fileErr := root.Open(rel)
						if fileErr != nil {
							continue
						}
						src, srcErr := io.ReadAll(io.LimitReader(f, remaining+1))
						f.Close()
						if srcErr != nil || int64(len(src)) > remaining {
							continue
						}
						remaining -= int64(len(src))
						relSlash := filepath.ToSlash(rel)
						scanShellInstrumentationDefectFile(fset, relSlash, src, addLocation)
					}
				}
			}
		}
	}

	if len(locations) > 0 {
		sort.Slice(locations, func(i, j int) bool {
			if locations[i].TargetRef != locations[j].TargetRef {
				return locations[i].TargetRef < locations[j].TargetRef
			}
			if locations[i].Line != locations[j].Line {
				return locations[i].Line < locations[j].Line
			}
			return locations[i].Message < locations[j].Message
		})
		if len(locations) > runtimecontract.RuntimeValidationFailureLocationMaxCount {
			locations = locations[:runtimecontract.RuntimeValidationFailureLocationMaxCount]
		}
		return locations
	}
	if primaryTarget == "" {
		return nil
	}
	fallbackMessage := "process behavior instrumentation defect: child process coverage observation failed (inherit owner GOFLAGS/GOCOVERDIR without overriding instrumentation)"
	if observationErr != nil && strings.Contains(observationErr.Error(), "mode: set") {
		fallbackMessage = "process behavior instrumentation defect: coverage header is mode: set (do not overwrite GOFLAGS or pass bare -cover; inherit owner GOFLAGS/GOCOVERDIR)"
	}
	return []runtimecontract.RuntimeValidationFailureLocation{{
		TargetRef: primaryTarget,
		Line:      1,
		Message:   fallbackMessage,
	}}
}

func scanShellInstrumentationDefectFile(
	fset *token.FileSet,
	relSlash string,
	src []byte,
	addLocation func(targetRef string, line int, message string),
) {
	file, err := parser.ParseFile(fset, relSlash, src, 0)
	if err != nil || file == nil {
		return
	}
	unquoteLit := func(expr ast.Expr) (string, token.Pos, bool) {
		lit, ok := expr.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return "", token.NoPos, false
		}
		val, uErr := strconv.Unquote(lit.Value)
		if uErr != nil {
			return "", token.NoPos, false
		}
		return val, lit.Pos(), true
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch node := n.(type) {
		case *ast.BasicLit:
			if val, pos, ok := unquoteLit(node); ok {
				line := fset.Position(pos).Line
				switch {
				case strings.HasPrefix(val, "GOFLAGS="):
					addLocation(relSlash, line, shellDefectMsgGOFLAGSOverwrite)
				case strings.HasPrefix(val, "GOCOVERDIR="):
					addLocation(relSlash, line, shellDefectMsgGOCOVERDIROverwrite)
				case val == "-cover" || val == "-covermode=set":
					addLocation(relSlash, line, shellDefectMsgBareCoverFlag)
				}
			}
		case *ast.KeyValueExpr:
			if val, pos, ok := unquoteLit(node.Key); ok {
				line := fset.Position(pos).Line
				if val == "GOFLAGS" {
					addLocation(relSlash, line, shellDefectMsgGOFLAGSOverwrite)
				} else if val == "GOCOVERDIR" {
					addLocation(relSlash, line, shellDefectMsgGOCOVERDIROverwrite)
				}
			}
		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Setenv" && sel.Sel.Name != "Unsetenv") || len(node.Args) == 0 {
				return true
			}
			if val, pos, ok := unquoteLit(node.Args[0]); ok {
				line := fset.Position(pos).Line
				if val == "GOFLAGS" {
					addLocation(relSlash, line, shellDefectMsgGOFLAGSOverwrite)
				} else if val == "GOCOVERDIR" {
					addLocation(relSlash, line, shellDefectMsgGOCOVERDIROverwrite)
				}
			}
		}
		return true
	})
}
