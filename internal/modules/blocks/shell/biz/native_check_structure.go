package shell

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const (
	maxNativeCheckSourceFiles = 256
	maxNativeCheckSourceBytes = 8 << 20
	maxNativeCheckWalkNodes   = 32768
	maxNativeCheckCallDepth   = 64
)

// This inspection establishes only an executable check's structural readiness.
// It is not a semantic grader and cannot establish that a Goal/DoD is satisfied.
// The same bounded inspection feeds catalog readiness and its factual diagnostic.
type shellNativeCheckInspection struct {
	InputTargetRefs []string
	Code            string
	CheckRef        string
	TargetRefs      []string
}

type shellNativeCheckFunction struct {
	decl         *ast.FuncDecl
	targetRef    string
	packageKey   string
	testingAlias string
}

func inspectShellNativeValidationChecks(directory string, targetRefs []string, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding) (inspection shellNativeCheckInspection) {
	root, err := filepath.Abs(strings.TrimSpace(directory))
	if err != nil || strings.TrimSpace(directory) == "" || len(attestations) == 0 {
		return shellNativeCheckInspection{Code: "native_check_input_unavailable"}
	}
	sourceRoot, err := os.OpenRoot(root)
	if err != nil {
		return shellNativeCheckInspection{Code: "native_check_input_unavailable"}
	}
	defer sourceRoot.Close()
	isolatedPackage, scopeErr := shellIsolatedValidationPackage(attestations)
	if scopeErr != nil {
		return shellNativeCheckInspection{Code: "validation_input_review_mapping_unsupported"}
	}
	if isolatedPackage != "" {
		if code := shellIsolatedInputScopeCode(targetRefs, isolatedPackage); code != "" {
			return shellNativeCheckInspection{Code: code}
		}
		if code := shellIsolatedInputSourceSetCode(sourceRoot, targetRefs, isolatedPackage); code != "" {
			return shellNativeCheckInspection{Code: code}
		}
	}
	return inspectShellNativeValidationSources(targetRefs, attestations, func(ref string) ([]byte, error) {
		path := filepath.Join(root, filepath.FromSlash(ref))
		rel, err := filepath.Rel(root, path)
		if err != nil || filepath.IsAbs(ref) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, os.ErrInvalid
		}
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, os.ErrInvalid
		}
		source, err := sourceRoot.Open(filepath.FromSlash(ref))
		if err != nil {
			return nil, err
		}
		defer source.Close()
		return io.ReadAll(io.LimitReader(source, maxNativeCheckSourceBytes+1))
	})
}

// The same parser/walk consumes either guarded owner reads or the complete
// frozen revision corpus with File's exact postimage. No scratch or process.
func inspectShellNativeValidationSources(targetRefs []string, attestations []runtimecontract.RuntimeValidationCheckAttestationBinding, readSource func(string) ([]byte, error)) (inspection shellNativeCheckInspection) {
	isolatedPackage, err := shellIsolatedValidationPackage(attestations)
	if err != nil || len(attestations) == 0 {
		return shellNativeCheckInspection{Code: "validation_input_review_mapping_unsupported"}
	}
	if isolatedPackage != "" {
		if code := shellIsolatedInputScopeCode(targetRefs, isolatedPackage); code != "" {
			return shellNativeCheckInspection{Code: code}
		}
	}
	functions := make(map[string][]shellNativeCheckFunction)
	entries := make(map[string][]shellNativeCheckFunction)
	// Preserve every observed native input, including ambiguous/rejected
	// entries. Readiness failure never turns an input into an ordinary writable
	// implementation. These identities do not grant repair authority.
	defer func() {
		for _, check := range shellFlattenNativeCheckAttestations(attestations) {
			for _, entry := range entries[check.NativeCheckRef] {
				inspection.InputTargetRefs = append(inspection.InputTargetRefs, entry.targetRef)
			}
		}
		inspection.InputTargetRefs = normalizeShellStrings(inspection.InputTargetRefs)
	}()
	var invalidSources []string
	parsedGoFiles := make(map[string]*ast.File)
	hasProjectProtocol := false
	for _, check := range attestations {
		if shellProjectObservationProtocol(check.ObservationProtocolRef) {
			hasProjectProtocol = true
			break
		}
	}
	fileCount, sourceBytes := 0, int64(0)
	for _, ref := range normalizeShellStrings(targetRefs) {
		outsideSubject := isolatedPackage != "" && !strings.HasPrefix(ref, isolatedPackage+"/")
		// Deliverable *_test.go are ordinary writable deliverables, while
		// other CWIs' and orphaned workorch_validation/ harnesses stay isolated
		// from this CWI's readiness inventory and structural maintenance.
		if outsideSubject {
			continue
		}
		if !strings.HasSuffix(ref, ".go") || managedValidationSandboxPathExcluded(ref) {
			continue
		}
		relative := filepath.Clean(filepath.FromSlash(ref))
		if filepath.IsAbs(ref) || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return shellNativeCheckInspection{Code: "native_check_source_out_of_scope"}
		}
		fileCount++
		if fileCount > maxNativeCheckSourceFiles {
			return shellNativeCheckInspection{Code: "native_check_analysis_limit"}
		}
		content, readErr := readSource(ref)
		sourceBytes += int64(len(content))
		if sourceBytes > maxNativeCheckSourceBytes {
			return shellNativeCheckInspection{Code: "native_check_analysis_limit"}
		}
		if readErr != nil {
			return shellNativeCheckInspection{Code: "native_check_source_unavailable", TargetRefs: []string{ref}}
		}
		file, parseErr := parser.ParseFile(token.NewFileSet(), ref, content, parser.ParseComments)
		if parseErr != nil {
			// Compilation has its own owner diagnostic. Do not infer a native
			// declaration from a partial AST or export raw parser text.
			invalidSources = append(invalidSources, ref)
			continue
		}
		if hasProjectProtocol {
			parsedGoFiles[ref] = file
		}
		for _, check := range attestations {
			if isolatedPackage != "" {
				native := check.NativeCheckRef
				if ref == shellSupplementTargetRef(native) && check.SupplementalNativeCheckRef != "" {
					native = check.SupplementalNativeCheckRef
				}
				valid := shellIsolatedInputDeclarations(file, native)
				if check.ObservationProtocolRef == shellGoConjunctiveEntrypointObservationProtocolRef || shellProjectObservationProtocol(check.ObservationProtocolRef) {
					valid = shellConjunctiveInputDeclarations(file, attestations)
				}
				if !valid {
					return shellNativeCheckInspection{Code: "native_check_versioned_contract_invalid", CheckRef: native, TargetRefs: []string{ref}}
				}
			}
			if shellReviewedNativeCheck(check) && check.ObservationProtocolRef != shellGoConjunctiveEntrypointObservationProtocolRef && !shellProjectObservationProtocol(check.ObservationProtocolRef) && ref == shellReviewedNativeCheckTarget(check.NativeCheckRef) && !shellEntrypointSupplementDeclarations(file, check.NativeCheckRef) {
				return shellNativeCheckInspection{Code: "native_check_versioned_contract_invalid", CheckRef: check.NativeCheckRef, TargetRefs: []string{ref}}
			}
			if shellEntrypointObservationProtocol(check.ObservationProtocolRef) && strings.HasSuffix(ref, "_test.go") && shellNativeRunnerOverride(file) {
				return shellNativeCheckInspection{Code: "native_check_runner_override", CheckRef: check.NativeCheckRef, TargetRefs: []string{ref}}
			}
			if shellProjectObservationProtocol(check.ObservationProtocolRef) && shellNativeUnmanagedSelfExecution(file) {
				return shellNativeCheckInspection{Code: "native_check_unmanaged_self_execution", CheckRef: check.NativeCheckRef, TargetRefs: []string{ref}}
			}
			if (shellEntrypointObservationProtocol(check.ObservationProtocolRef) || check.ObservationProtocolRef == shellGoBehaviorObservationProtocolRef || check.ObservationProtocolRef == shellGoSupplementObservationProtocolRef) &&
				strings.HasPrefix(ref, "workorch_validation/") && shellNativeTrimpathCallerPath(file) {
				return shellNativeCheckInspection{Code: "native_check_trimpath_caller_path", CheckRef: check.NativeCheckRef, TargetRefs: []string{ref}}
			}
			if check.SupplementalNativeCheckRef == "" || ref != shellSupplementTargetRef(check.NativeCheckRef) {
				continue
			}
			if shellEntrypointObservationProtocol(check.ObservationProtocolRef) {
				if !shellEntrypointSupplementDeclarations(file, check.SupplementalNativeCheckRef) {
					return shellNativeCheckInspection{Code: "native_check_supplement_contract_invalid", CheckRef: check.SupplementalNativeCheckRef, TargetRefs: []string{ref}}
				}
				continue
			}
			for _, decl := range file.Decls {
				switch item := decl.(type) {
				case *ast.GenDecl:
					if item.Tok == token.IMPORT {
						continue
					}
				case *ast.FuncDecl:
					if item.Recv == nil && item.Name.Name == check.SupplementalNativeCheckRef {
						continue
					}
				}
				return shellNativeCheckInspection{Code: "native_check_supplement_contract_invalid", CheckRef: check.SupplementalNativeCheckRef, TargetRefs: []string{ref}}
			}
		}
		alias := ""
		for _, item := range file.Imports {
			importPath, _ := strconv.Unquote(item.Path.Value)
			if importPath == "testing" {
				alias = "testing"
				if item.Name != nil {
					alias = item.Name.Name
				}
			}
		}
		packageKey := filepath.ToSlash(filepath.Dir(ref)) + "\x00" + file.Name.Name
		for _, declaration := range file.Decls {
			fn, ok := declaration.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Body == nil {
				continue
			}
			value := shellNativeCheckFunction{fn, ref, packageKey, alias}
			key := packageKey + "\x00" + fn.Name.Name
			functions[key] = append(functions[key], value)
			if strings.HasSuffix(ref, "_test.go") {
				entries[fn.Name.Name] = append(entries[fn.Name.Name], value)
			}
		}
	}
	if isolatedPackage != "" && len(invalidSources) != 0 {
		return shellNativeCheckInspection{Code: "native_check_source_invalid", TargetRefs: invalidSources}
	}
	if hasProjectProtocol {
		if offending := shellNativeChannelSubtestInvalidPackage(parsedGoFiles); len(offending) != 0 {
			checkRef := attestations[0].NativeCheckRef
		checkRefSearch:
			for _, raw := range shellFlattenNativeCheckAttestations(attestations) {
				for _, match := range entries[raw.NativeCheckRef] {
					if slices.Contains(offending, match.targetRef) {
						checkRef = raw.NativeCheckRef
						break checkRefSearch
					}
				}
			}
			return shellNativeCheckInspection{Code: "native_check_native_channel_subtest_invalid", CheckRef: checkRef, TargetRefs: offending}
		}
	}
	for _, raw := range shellFlattenNativeCheckAttestations(attestations) {
		if !shellNativeObservationProtocolSupported(raw.ObservationProtocolRef) || raw.NativeCheckRef == "" {
			return shellNativeCheckInspection{Code: "native_check_protocol_unsupported", CheckRef: raw.NativeCheckRef}
		}
		matches := entries[raw.NativeCheckRef]
		if len(matches) == 0 {
			if len(invalidSources) != 0 {
				return shellNativeCheckInspection{Code: "native_check_source_invalid", CheckRef: raw.NativeCheckRef, TargetRefs: invalidSources}
			}
			return shellNativeCheckInspection{Code: "native_check_missing", CheckRef: raw.NativeCheckRef}
		}
		if len(matches) != 1 {
			refs := make([]string, 0, len(matches))
			for _, match := range matches {
				refs = append(refs, match.targetRef)
			}
			return shellNativeCheckInspection{Code: "native_check_ambiguous", CheckRef: raw.NativeCheckRef, TargetRefs: normalizeShellStrings(refs)}
		}
		entry := matches[0]
		if shellReviewedNativeCheck(raw) && !strings.HasSuffix(raw.NativeCheckRef, "_Behavior") && entry.targetRef != shellReviewedNativeCheckTarget(raw.NativeCheckRef) {
			return shellNativeCheckInspection{Code: "native_check_versioned_out_of_scope", CheckRef: raw.NativeCheckRef, TargetRefs: []string{entry.targetRef}}
		}
		if (raw.ObservationProtocolRef == shellGoSupplementObservationProtocolRef || shellEntrypointObservationProtocol(raw.ObservationProtocolRef)) && strings.HasSuffix(raw.NativeCheckRef, "_Behavior") && entry.targetRef != shellSupplementTargetRef(strings.TrimSuffix(raw.NativeCheckRef, "_Behavior")) {
			return shellNativeCheckInspection{Code: "native_check_supplement_out_of_scope", CheckRef: raw.NativeCheckRef, TargetRefs: []string{entry.targetRef}}
		}
		parameters := nativeCheckTestingParameters(entry.decl.Type, entry.testingAlias)
		if entry.decl.Type.Results != nil || len(parameters) != 1 || parameters[0] == nil || entry.decl.Type.Params.NumFields() != 1 {
			return shellNativeCheckInspection{Code: "native_check_signature_invalid", CheckRef: raw.NativeCheckRef, TargetRefs: []string{entry.targetRef}}
		}
		walk := shellNativeCheckWalk{functions: functions, visiting: make(map[*ast.FuncDecl]bool)}
		if !walk.function(entry, map[*ast.Object]nativeCheckTestingParamKind{parameters[0].Obj: nativeCheckParamT}) || walk.limitExceeded {
			code := "native_check_assertion_unresolved"
			if walk.limitExceeded {
				code = "native_check_analysis_limit"
			}
			return shellNativeCheckInspection{Code: code, CheckRef: raw.NativeCheckRef, TargetRefs: []string{entry.targetRef}}
		}
	}
	return shellNativeCheckInspection{}
}

type nativeCheckTestingParamKind uint8

const (
	nativeCheckParamNone nativeCheckTestingParamKind = iota
	nativeCheckParamT
	nativeCheckParamTB
)

type nativeCheckBoundTestingParam struct {
	ident *ast.Ident
	kind  nativeCheckTestingParamKind
}

// Keep positional nil entries: only a real *testing.T passed from a known
// testing object may reach a helper. An ident named "t" is not enough.
func nativeCheckTestingParameters(kind *ast.FuncType, alias string) []*ast.Ident {
	bound := nativeCheckTestingParametersWithTB(kind, alias, false)
	parameters := make([]*ast.Ident, 0, len(bound))
	for _, entry := range bound {
		parameters = append(parameters, entry.ident)
	}
	return parameters
}

// Helper functions called from tests/subtests may accept testing.TB in
// addition to *testing.T. Test entrypoints and t.Run callbacks must still use
// nativeCheckTestingParameters (*testing.T only).
func nativeCheckHelperTestingParameters(kind *ast.FuncType, alias string) []nativeCheckBoundTestingParam {
	return nativeCheckTestingParametersWithTB(kind, alias, true)
}

func nativeCheckTestingParametersWithTB(kind *ast.FuncType, alias string, allowTB bool) []nativeCheckBoundTestingParam {
	var parameters []nativeCheckBoundTestingParam
	if kind == nil || kind.Params == nil {
		return parameters
	}
	for _, field := range kind.Params.List {
		paramKind := nativeCheckFieldTestingParamKind(field.Type, alias, allowTB)
		if len(field.Names) == 0 {
			parameters = append(parameters, nativeCheckBoundTestingParam{})
		}
		for _, name := range field.Names {
			if paramKind != nativeCheckParamNone {
				parameters = append(parameters, nativeCheckBoundTestingParam{ident: name, kind: paramKind})
			} else {
				parameters = append(parameters, nativeCheckBoundTestingParam{})
			}
		}
	}
	return parameters
}

func nativeCheckFieldTestingParamKind(expr ast.Expr, alias string, allowTB bool) nativeCheckTestingParamKind {
	if alias == "" || alias == "." || alias == "_" {
		return nativeCheckParamNone
	}
	switch typed := expr.(type) {
	case *ast.StarExpr:
		selector, ok := typed.X.(*ast.SelectorExpr)
		if !ok {
			return nativeCheckParamNone
		}
		base, ok := selector.X.(*ast.Ident)
		if ok && base.Name == alias && selector.Sel.Name == "T" {
			return nativeCheckParamT
		}
		return nativeCheckParamNone
	case *ast.SelectorExpr:
		if !allowTB {
			return nativeCheckParamNone
		}
		base, ok := typed.X.(*ast.Ident)
		if ok && base.Name == alias && typed.Sel.Name == "TB" {
			return nativeCheckParamTB
		}
		return nativeCheckParamNone
	default:
		return nativeCheckParamNone
	}
}

type shellNativeCheckWalk struct {
	functions     map[string][]shellNativeCheckFunction
	visiting      map[*ast.FuncDecl]bool
	nodes         int
	depth         int
	limitExceeded bool
}

func (w *shellNativeCheckWalk) function(fn shellNativeCheckFunction, objects map[*ast.Object]nativeCheckTestingParamKind) bool {
	if w.visiting[fn.decl] || len(objects) == 0 {
		return false
	}
	if w.depth == maxNativeCheckCallDepth {
		w.limitExceeded = true
		return false
	}
	w.depth++
	defer func() { w.depth-- }()
	w.visiting[fn.decl] = true
	defer delete(w.visiting, fn.decl)
	return w.body(fn, fn.decl.Body, objects)
}

func (w *shellNativeCheckWalk) body(fn shellNativeCheckFunction, body *ast.BlockStmt, objects map[*ast.Object]nativeCheckTestingParamKind) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		w.nodes++
		if w.nodes > maxNativeCheckWalkNodes {
			w.limitExceeded = true
		}
		if w.limitExceeded || found {
			return false
		}
		if _, literal := node.(*ast.FuncLit); literal {
			// An uninvoked closure is not a reachable assertion. t.Run is
			// handled explicitly below with its own testing parameter.
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
			if receiver, ok := selector.X.(*ast.Ident); ok && receiver.Obj != nil && objects[receiver.Obj] != nativeCheckParamNone {
				receiverKind := objects[receiver.Obj]
				switch selector.Sel.Name {
				case "Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow":
					found = true
				case "Run":
					if receiverKind == nativeCheckParamT && len(call.Args) == 2 {
						switch child := call.Args[1].(type) {
						case *ast.FuncLit:
							params := nativeCheckTestingParameters(child.Type, fn.testingAlias)
							if child.Type != nil && (child.Type.Results == nil || child.Type.Results.NumFields() == 0) && child.Type.Params != nil && child.Type.Params.NumFields() == 1 && len(params) == 1 && params[0] != nil {
								found = w.body(fn, child.Body, map[*ast.Object]nativeCheckTestingParamKind{params[0].Obj: nativeCheckParamT})
							}
						case *ast.Ident:
							if child.Obj == nil || child.Obj.Kind == ast.Fun {
								subtests := w.functions[fn.packageKey+"\x00"+child.Name]
								if len(subtests) == 1 {
									subtest := subtests[0]
									params := nativeCheckTestingParameters(subtest.decl.Type, subtest.testingAlias)
									if (subtest.decl.Type.Results == nil || subtest.decl.Type.Results.NumFields() == 0) && subtest.decl.Type.Params != nil && subtest.decl.Type.Params.NumFields() == 1 && len(params) == 1 && params[0] != nil {
										found = w.function(subtest, map[*ast.Object]nativeCheckTestingParamKind{params[0].Obj: nativeCheckParamT})
									}
								}
							}
						}
					}
				}
			}
		}
		if name, ok := call.Fun.(*ast.Ident); ok {
			helpers := w.functions[fn.packageKey+"\x00"+name.Name]
			if len(helpers) == 1 && (name.Obj == nil || name.Obj.Kind == ast.Fun) {
				helper := helpers[0]
				bound := make(map[*ast.Object]nativeCheckTestingParamKind)
				for index, parameter := range nativeCheckHelperTestingParameters(helper.decl.Type, helper.testingAlias) {
					if parameter.ident == nil || index >= len(call.Args) {
						continue
					}
					if argument, ok := call.Args[index].(*ast.Ident); ok && argument.Obj != nil {
						argKind := objects[argument.Obj]
						if argKind == nativeCheckParamNone {
							continue
						}
						if parameter.kind == nativeCheckParamT && argKind != nativeCheckParamT {
							continue
						}
						bound[parameter.ident.Obj] = parameter.kind
					}
				}
				found = found || w.function(helper, bound)
			}
		}
		return !found
	})
	return found
}

// This applies only to actual validation inputs, independent of which CWI
// owns their criteria. It does not judge those criteria or grant execution.
func shellProjectInputMethodCode(ref string, file *ast.File) string {
	if strings.HasSuffix(ref, "_test.go") && shellNativeRunnerOverride(file) {
		return "native_check_runner_override"
	}
	if shellNativeUnmanagedSelfExecution(file) {
		return "native_check_unmanaged_self_execution"
	}
	if strings.HasSuffix(ref, "_test.go") && shellNativeChannelSubtestInvalidFile(file) {
		return "native_check_native_channel_subtest_invalid"
	}
	if strings.HasPrefix(ref, "workorch_validation/") && shellNativeTrimpathCallerPath(file) {
		return "native_check_trimpath_caller_path"
	}
	return ""
}
