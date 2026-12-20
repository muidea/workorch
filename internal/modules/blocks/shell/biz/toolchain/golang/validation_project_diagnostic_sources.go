package golang

import (
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const shellProjectMultiFailureReviewScopeRef = "shell/go-test-input/project-multi-failure-review/v1"
const shellProjectMultiFailureRequirements = "Review pkg/helpers/fixtures, shared data/docs & root defs vs original obligations (64 files/256 KiB, 64 sources, 64 KiB report); review every diagnosticSources entry. Prefer minimal in-process Go pkg tests (no os/exec, os.Getwd(), or unrelated pkgs unless C1 needs CLI/process checks). Deliverable *_test.go are writable deliverables; only workorch_validation/ harnesses are write-protected, and other CWI harnesses are isolated. Missing bodies, external deps, ambiguous/conflicting/oversized sources, missing assertions & placeholders block consistency. Stage 0/1/2 run deliverables (excl. workorch_validation/); Stage 3 runs this pkg with -race + behavior observation; up to 5 failed sources reproduce concurrently under 1 deadline (missing/skip/build/unknown/drift/cleanup/timeout fail). Sandbox WorkspaceMutation=read_only_ephemeral_copy: never run workspace-mutating go fmt/gofmt -w/go mod tidy; use read-only gofmt -l (never dump unbounded multi-file gofmt -d diffs or raw command output into one assertion; keep each native assertion <= 16 KiB, total <= 128 KiB). Inherit Shell env (GOFLAGS=-trimpath+coverage, GOWORK=off, GOCOVERDIR, cwd, .git excluded so use -buildvcs=false); if C1 needs subprocesses/root files locate go.mod via os.Getwd() (no runtime.Caller), temp/build files in t.TempDir(). Deliverable-scoped nested go build/test/race/vet allowed in Stage 3 only when C1 needs them (no workorch_validation/); inherit owner GOFLAGS/GOCOVERDIR (never set GOFLAGS or bare -cover). Missing delivery or real behavior failure is consistent unless env/cwd/instrumentation assumptions fail. With priorInputRevisions, never revert/oscillate with rejected approaches. No mutation/acceptance." + shellNativeFailureObservationRequirements + shellProjectProofTopologyRequirements + shellNativeSourceExecutionRequirements

const shellProjectMultiFailureArtifactReviewScopeRef = "shell/go-test-input/project-multi-failure-artifact-review/v1"
const shellProjectMultiFailureArtifactReviewRequirements = "Review req pkg/helpers/fixtures, shared data/docs & root defs vs obligations (64 files/256 KiB, 64 sources, 64 KiB report); review every diagnosticSources entry. Missing bodies, external deps, ambiguous/conflicting/oversized sources, missing assertions, placeholders, private storage reads, or fabricated receipts block consistency. Deliverable *_test.go are writable deliverables; only workorch_validation/ inputs are write-protected. Project lint/format/static checks MUST exclude workorch_validation/ (deliverables only); use read-only gofmt -l (never mutating go fmt/gofmt -w under WorkspaceMutation=read_only_ephemeral_copy, and never dump unbounded multi-file gofmt -d diffs into a single assertion; keep each native assertion <= 16 KiB, total <= 128 KiB); non-gofmt Go inputs conflict unless mandated. Execution uses GOFLAGS=-trimpath, GOWORK=off in cwd (os.Getwd() for go.mod, no runtime.Caller; temp/build in t.TempDir()), .git excluded (-buildvcs=false; Git owns VCS). Stage 1/2 run deliverables (excl. workorch_validation/); Stage 3 runs CWI checks once with -race (ProofClass=executed, RequireBehavior=false), allowing deliverable-scoped go build/test/vet (excl. workorch_validation/). With post_terminal_delivery consumers (RequireBehavior=false), verify current-stage preconditions only; never require uncreated commits/Result/README DoD index now or mutate docs. Up to 5 failed sources reproduce under 1 deadline; missing/skip/build-failed/drift/timeout fail. With priorInputRevisions, never revert to rejected approaches. Keep execution/assessment/receipt distinct. No mutation/acceptance." + shellNativeFailureObservationRequirements + shellNativeSourceExecutionRequirements

// Inventory comes from exact owner-observed bytes, for either the applicable
// review subject or the sealed execution snapshot. Never infer it from a
// provider-supplied test name, marker or live directory guess.
func shellProjectDiagnosticSourceInventory(files []runtimecontract.RuntimeValidationInputReviewFile) ([]runtimecontract.RuntimeValidationDiagnosticSource, string) {
	module := ""
	for _, file := range files {
		if file.TargetRef == "go.mod" {
			for _, line := range strings.Split(file.Content, "\n") {
				fields := strings.Fields(strings.SplitN(line, "//", 2)[0])
				if len(fields) == 2 && fields[0] == "module" {
					if module != "" {
						return nil, "validation_project_diagnostic_module_ambiguous"
					}
					module = strings.Trim(fields[1], "\"")
				}
			}
		}
	}
	if module == "" {
		return nil, "validation_project_diagnostic_module_unavailable"
	}
	var result []runtimecontract.RuntimeValidationDiagnosticSource
	seen := map[string]bool{}
	for _, file := range files {
		if path.Base(file.TargetRef) == "go.mod" && file.TargetRef != "go.mod" {
			return nil, "validation_project_diagnostic_nested_module"
		}
		if !strings.HasSuffix(file.TargetRef, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file.TargetRef, file.Content, 0)
		if err != nil {
			return nil, "validation_project_diagnostic_input_invalid"
		}
		alias := "testing"
		for _, im := range parsed.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			if p == "testing" && im.Name != nil {
				alias = im.Name.Name
			}
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			name := fn.Name.Name
			if fn.Recv != nil {
				continue
			}
			if name == "TestMain" || strings.HasPrefix(name, "Fuzz") || strings.HasPrefix(name, "Example") {
				return nil, "validation_project_diagnostic_native_unsupported"
			}
			if !shellGoTestName(name) {
				continue
			}
			params := nativeCheckTestingParameters(fn.Type, alias)
			if fn.Recv != nil || fn.Type.Results != nil || fn.Type.Params == nil || fn.Type.Params.NumFields() != 1 || len(params) != 1 || params[0] == nil {
				return nil, "validation_project_diagnostic_native_unsupported"
			}
			pkg := module
			if dir := path.Dir(file.TargetRef); dir != "." {
				pkg += "/" + dir
			}
			native := pkg + "/" + name
			if seen[native] {
				return nil, "validation_project_diagnostic_native_ambiguous"
			}
			seen[native] = true
			sum := sha256.Sum256([]byte(native + "\x00" + file.TargetRef))
			result = append(result, runtimecontract.RuntimeValidationDiagnosticSource{SourceRef: "shell-project-source-" + hex.EncodeToString(sum[:]), NativeCaseRef: native, InputTargetRef: file.TargetRef})
			if len(result) > runtimecontract.RuntimeValidationDiagnosticSourceLimit {
				return nil, "validation_project_diagnostic_source_capacity_exceeded"
			}
		}
	}
	if len(result) == 0 {
		return nil, "validation_project_diagnostic_source_unavailable"
	}
	slices.SortFunc(result, func(a, b runtimecontract.RuntimeValidationDiagnosticSource) int {
		return strings.Compare(a.SourceRef, b.SourceRef)
	})
	return result, ""
}
