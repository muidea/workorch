package golang

import (
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func shellStage3NativeChannelInputContractCode(code string) bool {
	switch strings.TrimSpace(code) {
	case "validation_native_source_identity_invalid",
		"validation_native_source_out_of_scope",
		"validation_native_source_duplicate",
		"validation_native_source_parent_directory_changed",
		"validation_native_source_execution_incomplete":
		return true
	default:
		return false
	}
}

func shellStage3NativeExecutionsClean(stage ProjectStageFact) bool {
	for _, child := range stage.NativeExecutions {
		if child.Identity.TimedOut || child.Identity.CleanupFailed || !child.Stdout.Complete || !child.Stderr.Complete {
			return false
		}
	}
	return true
}

func shellStage3InputContractViolationCode(code string) bool {
	switch strings.TrimSpace(code) {
	case "validation_project_source_changed",
		"validation_project_test_skipped",
		"validation_project_test_empty":
		return true
	default:
		return shellStage3NativeChannelInputContractCode(code)
	}
}

func shellStage3ContractViolationCode(stage ProjectStageFact) string {
	if !stage.Started || stage.TimedOut || stage.CleanupFailed || !stage.Stdout.Complete || !stage.Stderr.Complete {
		return ""
	}
	if !stage.KnownFailure && stage.ExitCode == 0 {
		code := strings.TrimSpace(stage.FailureCode)
		if !shellStage3InputContractViolationCode(code) {
			return ""
		}
		if code == "validation_project_source_changed" && len(stage.ChangedSourcePaths) == 0 {
			return ""
		}
		if code == "validation_native_source_execution_incomplete" && !shellStage3NativeExecutionsClean(stage) {
			return ""
		}
		return code
	}
	if nativeCode := strings.TrimSpace(stage.NativeSourceFailure); nativeCode != "" {
		if !shellStage3NativeChannelInputContractCode(nativeCode) {
			return ""
		}
		if nativeCode == "validation_native_source_execution_incomplete" && !shellStage3NativeExecutionsClean(stage) {
			return ""
		}
		return nativeCode
	}
	if stage.SourceBefore != "" && stage.SourceBefore != stage.SourceAfter && len(stage.ChangedSourcePaths) > 0 {
		return "validation_project_source_changed"
	}
	if len(stage.SkippedTests) > 0 {
		return "validation_project_test_skipped"
	}
	return ""
}

func shellStage3InputContractViolationDiagnostic(request toolchain.CommandRequest, stage ProjectStageFact, directory string, observations ...*runtimecontract.RuntimeValidationObservation) *runtimecontract.ValidationFailureDiagnostic {
	var obs *runtimecontract.RuntimeValidationObservation
	if len(observations) > 0 {
		obs = observations[0]
	}
	if obs != nil && (obs.OutputTruncated || obs.FailureDetailsTruncated) {
		return nil
	}
	code := shellStage3ContractViolationCode(stage)
	if code == "" {
		return nil
	}
	isolatedPkg, scopeErr := shellIsolatedValidationPackage(request.ValidationCheckAttestations)
	if scopeErr != nil || isolatedPkg == "" || len(request.ValidationCheckAttestations) == 0 {
		return nil
	}
	primaryTarget := shellReviewedNativeCheckTarget(request.ValidationCheckAttestations[0].NativeCheckRef)
	if primaryTarget == "" {
		return nil
	}

	detailSummary := shellStageViolationFactSummary(stage)
	reason := shellStage3ViolationReason(code, detailSummary)
	scanDir := strings.TrimSpace(request.WorkspaceDeliverableDirectory)
	if scanDir == "" {
		scanDir = directory
	}
	locations := scanShellStage3ContractViolationLocations(scanDir, isolatedPkg, primaryTarget, code, detailSummary, request.ValidationCheckAttestations)
	if obs != nil && len(obs.CheckFailures) > 0 {
		locations = append(locations, shellValidationTestFailureLocations(obs.CheckFailures)...)
		locations = finalizeShellValidationFailureLocations(locations)
	}
	if len(locations) == 0 {
		return nil
	}

	return &runtimecontract.ValidationFailureDiagnostic{
		SchemaVersion:                 runtimecontract.ValidationFailureDiagnosticSchemaVersion,
		Class:                         runtimecontract.ValidationDiagnosticContractViolation,
		OwnerCode:                     code,
		Reason:                        reason,
		RecommendedEvidenceTargetType: runtimecontract.ValidationEvidenceTargetValidationInput,
		Stage:                         stage.ID,
		Operation:                     shellDiagnosticOperationKind(request),
		CommandKind:                   "go",
		ExitCode:                      stage.ExitCode,
		FailureLocations:              locations,
	}
}

func shellDeliverableStageHygieneViolationDiagnostic(request toolchain.CommandRequest, stage ProjectStageFact, observations ...*runtimecontract.RuntimeValidationObservation) *runtimecontract.ValidationFailureDiagnostic {
	if (stage.ID != "project-test" && stage.ID != "project-race") ||
		stage.TimedOut || stage.CleanupFailed ||
		!stage.Stdout.Complete || !stage.Stderr.Complete {
		return nil
	}
	var obs *runtimecontract.RuntimeValidationObservation
	if len(observations) > 0 {
		obs = observations[0]
	}
	if obs != nil && (obs.OutputTruncated || obs.FailureDetailsTruncated) {
		return nil
	}
	code := ""
	if stage.ExitCode == 0 && !stage.KnownFailure {
		candidate := strings.TrimSpace(stage.FailureCode)
		if (candidate == "validation_project_source_changed" && len(stage.ChangedSourcePaths) > 0) || candidate == "validation_project_test_skipped" {
			code = candidate
		}
	} else if stage.KnownFailure && stage.Started {
		if stage.SourceBefore != "" && stage.SourceBefore != stage.SourceAfter && len(stage.ChangedSourcePaths) > 0 {
			code = "validation_project_source_changed"
		} else if len(stage.SkippedTests) > 0 {
			code = "validation_project_test_skipped"
		}
	}
	if code == "" {
		return nil
	}
	summary := shellStageViolationFactSummary(stage)
	reason := fmt.Sprintf("deliverable test hygiene violation in %s (%s)", stage.ID, code)
	if stage.KnownFailure {
		reason += " with known failure"
	}
	if summary != "" {
		reason += ": " + summary
	}
	var locations []runtimecontract.RuntimeValidationFailureLocation
	if obs != nil && len(obs.CheckFailures) > 0 {
		locations = finalizeShellValidationFailureLocations(shellValidationTestFailureLocations(obs.CheckFailures))
	}
	return &runtimecontract.ValidationFailureDiagnostic{
		SchemaVersion:                 runtimecontract.ValidationFailureDiagnosticSchemaVersion,
		Class:                         runtimecontract.ValidationDiagnosticOutputInconclusive,
		OwnerCode:                     "validation_deliverable_test_hygiene_violation",
		Reason:                        reason,
		RecommendedEvidenceTargetType: runtimecontract.ValidationEvidenceTargetValidationOutput,
		Stage:                         stage.ID,
		Operation:                     shellDiagnosticOperationKind(request),
		CommandKind:                   "go",
		ExitCode:                      stage.ExitCode,
		FailureLocations:              locations,
	}
}

func shellStageViolationFactSummary(stage ProjectStageFact) string {
	var parts []string
	if len(stage.ChangedSourcePaths) > 0 {
		parts = append(parts, "changed="+strings.Join(stage.ChangedSourcePaths, ", "))
	}
	if len(stage.SkippedTests) > 0 {
		parts = append(parts, "skipped="+strings.Join(stage.SkippedTests, ", "))
	}
	if stage.NativeSourceFailure != "" {
		parts = append(parts, "nativeChannel="+stage.NativeSourceFailure)
	}
	summary := strings.Join(parts, "; ")
	if len(summary) > 1024 {
		return summary[:1024] + "..."
	}
	return summary
}

func shellStage3ViolationReason(code, summary string) string {
	var base string
	switch code {
	case "validation_project_source_changed":
		base = "protected validation input mutated the read-only ephemeral workspace copy during Stage 3 validation (build/temp outputs must go to t.TempDir())"
	case "validation_project_test_skipped":
		base = "protected validation input skipped a required check during Stage 3 validation (all checks must execute without skipping)"
	case "validation_project_test_empty":
		base = "protected validation input executed zero tests during Stage 3 validation"
	default:
		base = fmt.Sprintf("protected validation input violated native execution contract (%s)", code)
	}
	if summary != "" {
		return base + ": " + summary
	}
	return base
}

func scanShellStage3ContractViolationLocations(
	directory, isolatedPkg, primaryTarget, code, summary string,
	checks []runtimecontract.RuntimeValidationCheckAttestationBinding,
) []runtimecontract.RuntimeValidationFailureLocation {
	var locations []runtimecontract.RuntimeValidationFailureLocation
	seen := map[string]struct{}{}
	addLocation := func(targetRef string, line int, message string) {
		if targetRef == "" || line < 1 || message == "" {
			return
		}
		if len(message) > 1024 {
			message = message[:1024]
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

	nativeChecks := map[string]bool{}
	for _, check := range checks {
		for _, ref := range check.NativeCheckRefs() {
			nativeChecks[ref] = true
		}
	}

	if strings.TrimSpace(directory) != "" && isolatedPkg != "" {
		if root, err := os.OpenRoot(directory); err == nil {
			defer root.Close()
			if dirFile, openErr := root.Open(filepath.FromSlash(isolatedPkg)); openErr == nil {
				entries, readErr := dirFile.ReadDir(-1)
				dirFile.Close()
				if readErr == nil {
					sort.Slice(entries, func(i, j int) bool {
						return entries[i].Name() < entries[j].Name()
					})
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
						scanShellStage3ViolationFile(fset, filepath.ToSlash(rel), src, code, summary, nativeChecks, addLocation)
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

	return []runtimecontract.RuntimeValidationFailureLocation{{
		TargetRef: primaryTarget,
		Line:      1,
		Message:   shellStage3ViolationReason(code, summary),
	}}
}

func scanShellStage3ViolationFile(
	fset *token.FileSet,
	relSlash string,
	src []byte,
	code, summary string,
	nativeChecks map[string]bool,
	addLocation func(targetRef string, line int, message string),
) {
	file, err := parser.ParseFile(fset, relSlash, src, 0)
	if err != nil || file == nil {
		return
	}
	unquoteLit := func(expr ast.Expr) (string, bool) {
		lit, ok := expr.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return "", false
		}
		val, uErr := strconv.Unquote(lit.Value)
		if uErr != nil {
			return "", false
		}
		return val, true
	}
	suffix := ""
	if summary != "" {
		suffix = " (" + summary + ")"
	}
	exitAliases, exitDotPkgs := shellValidationInputExitAliases(file)

	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if code == "validation_project_test_empty" || code == "validation_native_source_execution_incomplete" {
			if pkgName, hit := shellNodeExitPackage(n, exitAliases, exitDotPkgs); hit {
				addLocation(relSlash, fset.Position(n.Pos()).Line, "contract violation: validation test references "+pkgName+".Exit which bypasses test runner completion"+suffix)
			}
		}
		switch node := n.(type) {
		case *ast.FuncDecl:
			if code == "validation_project_test_empty" && node.Name != nil && nativeChecks[node.Name.Name] {
				addLocation(relSlash, fset.Position(node.Pos()).Line, "contract violation: required native test function produced zero test execution records"+suffix)
			}
		case *ast.BasicLit:
			if strings.HasPrefix(code, "validation_native_source_") {
				if val, ok := unquoteLit(node); ok && (val == shellNativeRunnerEnv || val == shellNativeChildEnv) {
					addLocation(relSlash, fset.Position(node.Pos()).Line, "contract violation: check native subprocess runner/child invocation contract ("+code+")"+suffix)
				}
			}
		case *ast.CallExpr:
			line := fset.Position(node.Pos()).Line
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil {
				return true
			}
			pkgIdent, _ := sel.X.(*ast.Ident)

			switch code {
			case "validation_project_test_skipped":
				if sel.Sel.Name == "Skip" || sel.Sel.Name == "Skipf" || sel.Sel.Name == "SkipNow" {
					addLocation(relSlash, line, "contract violation: validation test calls "+sel.Sel.Name+"; remove skip and execute all required assertions"+suffix)
				}
			case "validation_project_source_changed":
				if pkgIdent != nil && pkgIdent.Name == "exec" && (sel.Sel.Name == "Command" || sel.Sel.Name == "CommandContext") {
					cmdIdx := 0
					if sel.Sel.Name == "CommandContext" {
						cmdIdx = 1
					}
					if len(node.Args) > cmdIdx {
						if cmdName, ok := unquoteLit(node.Args[cmdIdx]); ok {
							baseCmd := filepath.Base(cmdName)
							if baseCmd == "make" {
								addLocation(relSlash, line, "contract violation: running 'make' inside workspace mutates read-only snapshot; use 'go build -o <t.TempDir()/bin>' instead"+suffix)
							} else if baseCmd == "go" && len(node.Args) > cmdIdx+1 {
								if subCmd, ok := unquoteLit(node.Args[cmdIdx+1]); ok && subCmd == "build" {
									if !astGoBuildTargetsTempDir(node.Args[cmdIdx+2:], unquoteLit) {
										addLocation(relSlash, line, "contract violation: running 'go build' without '-o' inside t.TempDir() writes build artifact into read-only workspace"+suffix)
									}
								}
							}
						}
					}
				}
				if pkgIdent != nil && (pkgIdent.Name == "os" || pkgIdent.Name == "ioutil") && len(node.Args) > 0 {
					switch sel.Sel.Name {
					case "WriteFile", "Create", "OpenFile", "Mkdir", "MkdirAll", "Rename", "Remove", "RemoveAll":
						if !astExprMentionsTempDir(node.Args[0]) {
							addLocation(relSlash, line, "contract violation: "+pkgIdent.Name+"."+sel.Sel.Name+" writes outside t.TempDir() during read-only validation"+suffix)
						}
					}
				}
			default:
				if strings.HasPrefix(code, "validation_native_source_") && pkgIdent != nil && pkgIdent.Name == "os" && (sel.Sel.Name == "Chdir" || sel.Sel.Name == "Executable") {
					addLocation(relSlash, line, "contract violation: os."+sel.Sel.Name+" breaks native source channel ("+code+")"+suffix)
				}
			}
		}
		return true
	})
}

func astGoBuildTargetsTempDir(args []ast.Expr, unquoteLit func(ast.Expr) (string, bool)) bool {
	for i := 0; i < len(args); i++ {
		if v, ok := unquoteLit(args[i]); ok {
			if v == "-o" {
				if i+1 < len(args) {
					return astOutTargetIsTempDir(args[i+1], unquoteLit)
				}
				return false
			}
			if strings.HasPrefix(v, "-o=") {
				target := strings.TrimSpace(strings.TrimPrefix(v, "-o="))
				return strings.HasPrefix(target, "/tmp/")
			}
			continue
		}
		var hasOutEq bool
		ast.Inspect(args[i], func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, sOK := unquoteLit(lit); sOK && strings.Contains(s, "-o=") {
					hasOutEq = true
				}
			}
			return !hasOutEq
		})
		if hasOutEq && astExprMentionsTempDir(args[i]) {
			return true
		}
	}
	return false
}

func astOutTargetIsTempDir(expr ast.Expr, unquoteLit func(ast.Expr) (string, bool)) bool {
	if expr == nil {
		return false
	}
	if v, ok := unquoteLit(expr); ok {
		return strings.HasPrefix(strings.TrimSpace(v), "/tmp/")
	}
	return astExprMentionsTempDir(expr)
}

func astIsTempIdentName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return lower == "tmp" ||
		lower == "temp" ||
		strings.HasPrefix(lower, "tmp") ||
		strings.HasPrefix(lower, "temp_") ||
		strings.HasSuffix(lower, "_tmp") ||
		strings.HasSuffix(lower, "_temp") ||
		strings.HasSuffix(lower, "tmp") ||
		strings.Contains(lower, "tempdir") ||
		strings.Contains(lower, "tmpdir")
}

func astExprMentionsTempDir(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if ident, ok := n.(*ast.Ident); ok && astIsTempIdentName(ident.Name) {
			found = true
			return false
		}
		return true
	})
	return found
}
