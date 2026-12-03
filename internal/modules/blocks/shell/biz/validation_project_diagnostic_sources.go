package shell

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
const shellProjectMultiFailureRequirements = "Review complete package/helpers/fixtures, shared data/docs and root defs against original obligations (64 files/256 KiB, 64 sources, report 64 KiB); each diagnosticSources member needs a finding. Prefer minimal pure in-process Go package tests (avoid os/exec, os.Getwd(), or unrelated entrypoint/aggregator packages unless C1 requires CLI/binary/process-boundary execution). Project *_test.go are execution inputs only; other workorch_validation/ harnesses are isolated. Missing bodies, external harness deps, unknown/ambiguous/conflicting/oversized sources, missing assertions and placeholders block consistency. Stage 0/1/2 build and run deliverables (excluding workorch_validation/); Stage 3 runs this package with -race and behavior observation; up to 5 failed sources reproduce concurrently under one deadline, preserving full cases/behavior (missing/skip/build/unknown/drift/cleanup/timeout stay closed). Shell injects GOFLAGS=-trimpath + coverage, GOWORK=off, GOCOVERDIR in package cwd (.git excluded; use -buildvcs=false for go build): inherit os.Environ() cleanly; when C1 requires subprocesses/root files, find go.mod via os.Getwd() (no runtime.Caller/CallersFrames) and write temp/build files only to t.TempDir(). Deliverable-scoped nested go build/test/race/vet allowed in Stage 3 only when C1 requires them (no workorch_validation/); exercise delivery in-process or via freshly go-built binaries inheriting owner GOFLAGS/GOCOVERDIR (never set/overwrite GOFLAGS or pass bare -cover causing mode: set; go-build-only/nested go test emits no observation). Missing delivery or real behavior failure is not inconsistency unless setup violates env/cwd/instrumentation assumptions. Review grants no mutation/acceptance." + shellNativeFailureObservationRequirements + shellProjectProofTopologyRequirements + shellNativeSourceExecutionRequirements

const shellProjectMultiFailureArtifactReviewScopeRef = "shell/go-test-input/project-multi-failure-artifact-review/v1"
const shellProjectMultiFailureArtifactReviewRequirements = "Review complete requirement package/helpers/fixtures, shared data/docs and root defs against original obligations (64 files/256 KiB, 64 sources, report 64 KiB); each diagnosticSources member needs a finding. Missing bodies, external harness deps, unknown/ambiguous/conflicting/over-capacity sources, missing assertions, placeholders, private storage reads, or fabricated receipts block consistency. Project-wide lint/format/static checks MUST exclude workorch_validation/ and inspect only deliverables; generating non-gofmt Go inputs conflicts unless mandated. Execution uses GOFLAGS=-trimpath, GOWORK=off in package cwd (locate go.mod via os.Getwd(), no runtime.Caller/CallersFrames; write temp/build outputs only to t.TempDir()) with .git excluded (use -buildvcs=false for go build; Git owner verifies VCS). Stage 1/2 run deliverable packages only (excluding workorch_validation/); Stage 3 (reviewed-cwi-execution) runs exact CWI checks once with -race (ProofClass executed, RequireBehavior false), allowing deliverable-scoped nested go build/test/vet (excluding workorch_validation/ to prevent self-recursion) when C1 requires them without requiring fake Go coverage. Up to 5 failed top-level sources reproduce concurrently under one deadline; missing/skip/build-failed/drift/timeout stay closed. Map checks to obligations and consumers; exact execution, assessment and terminal receipt consumers remain distinct. Review grants no mutation/acceptance." + shellNativeFailureObservationRequirements + shellNativeSourceExecutionRequirements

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
