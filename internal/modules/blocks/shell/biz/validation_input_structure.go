package shell

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func inspectShellValidationInputPostimage(r rc.RuntimeValidationInputStructureRequest) (rc.RuntimeValidationInputStructureObservation, error) {
	if err := r.Validate(); err != nil {
		return rc.RuntimeValidationInputStructureObservation{}, err
	}
	fact := rc.RuntimeValidationInputStructureObservation{RequestHash: r.Hash(), OwnerModuleID: ModuleID, Proof: r.Proof.Clone(), Postimage: r.Postimage}
	if r.Preparation != nil {
		prep := r.Preparation.Normalized()
		if len(r.Postimage.Content) > prep.MaxBytes {
			fact.Code = "validation_input_review_capacity_exceeded"
			fact.TargetRefs = []string{r.Postimage.TargetRef}
			return fact, nil
		}
		// Pure declaration and assertion readiness only, never semantic consistency.
		inspection := inspectShellNativeValidationSources([]string{r.Postimage.TargetRef}, prep.CheckAttestations, func(ref string) ([]byte, error) {
			if filepath.IsAbs(ref) || strings.Contains(ref, "\\") || ref != r.Postimage.TargetRef {
				return nil, common.ErrInvalidArgument
			}
			return []byte(r.Postimage.Content), nil
		})
		fact.Code, fact.CheckRef, fact.TargetRefs = inspection.Code, inspection.CheckRef, inspection.TargetRefs
		return fact, nil
	}
	if !r.Revision.Capacity().PostimageFits(r.Postimage) {
		fact.Code = "validation_input_review_capacity_exceeded"
		fact.TargetRefs = []string{r.Postimage.TargetRef}
		return fact, nil
	}
	files := make(map[string]string)
	var refs []string
	for _, f := range r.Revision.InputFiles() {
		if _, exists := files[f.TargetRef]; exists {
			return rc.RuntimeValidationInputStructureObservation{}, fmt.Errorf("duplicate frozen source")
		}
		files[f.TargetRef] = f.Content
		refs = append(refs, f.TargetRef)
	}
	preimageBody, found := files[r.Postimage.TargetRef]
	if !found {
		return rc.RuntimeValidationInputStructureObservation{}, common.ErrInvalidArgument
	}
	files[r.Postimage.TargetRef] = r.Postimage.Content
	// A neighboring project-test maintenance edits its exact observed input
	// only. Cross-CWI workorch_validation/ edits remain forbidden, and
	// project test edits must preserve pre-existing package, test entries and
	// reachable assertions.
	pkg, err := shellIsolatedValidationPackage(r.Revision.Binding.CheckAttestations)
	if err != nil {
		return rc.RuntimeValidationInputStructureObservation{}, err
	}
	if pkg != "" && !strings.HasPrefix(r.Postimage.TargetRef, pkg+"/") && (r.Revision.OwnerObservation != nil || len(r.Revision.FailedSourceInputs) != 0) {
		if strings.HasPrefix(r.Postimage.TargetRef, "workorch_validation/") {
			fact.Code = "native_check_source_out_of_scope"
			fact.TargetRefs = []string{r.Postimage.TargetRef}
			return fact, nil
		}
		file, parseErr := parser.ParseFile(token.NewFileSet(), r.Postimage.TargetRef, r.Postimage.Content, 0)
		if parseErr != nil {
			fact.Code = "native_check_source_invalid"
		} else if code := shellProjectInputMethodCode(r.Postimage.TargetRef, file); code != "" {
			fact.Code = code
		} else {
			fact.Code, fact.CheckRef = inspectShellProjectTestPostimagePreservation(r.Postimage.TargetRef, preimageBody, file)
		}
		if fact.Code != "" {
			fact.TargetRefs = []string{r.Postimage.TargetRef}
		}
		return fact, nil
	}
	if r.Revision.OwnerObservation == nil && r.Revision.Binding.InputReview != nil {
		refs = make([]string, 0, len(r.Revision.Binding.InputReview.Files))
		for _, f := range r.Revision.Binding.InputReview.Files {
			refs = append(refs, f.TargetRef)
		}
	}
	// Pure declaration and assertion readiness only, never semantic consistency.
	inspection := inspectShellNativeValidationSources(refs, r.Revision.Binding.CheckAttestations, func(ref string) ([]byte, error) {
		if filepath.IsAbs(ref) || strings.Contains(ref, "\\") {
			return nil, common.ErrInvalidArgument
		}
		body, found := files[ref]
		if !found {
			return nil, common.ErrInvalidArgument
		}
		return []byte(body), nil
	})
	fact.Code, fact.CheckRef, fact.TargetRefs = inspection.Code, inspection.CheckRef, inspection.TargetRefs
	return fact, nil
}

func extractShellFileTestFunctions(ref string, file *ast.File) (map[string][]shellNativeCheckFunction, map[string][]shellNativeCheckFunction) {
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
	functions := make(map[string][]shellNativeCheckFunction)
	entries := make(map[string][]shellNativeCheckFunction)
	for _, declaration := range file.Decls {
		fn, ok := declaration.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil {
			continue
		}
		value := shellNativeCheckFunction{decl: fn, targetRef: ref, packageKey: packageKey, testingAlias: alias}
		key := packageKey + "\x00" + fn.Name.Name
		functions[key] = append(functions[key], value)
		if strings.HasSuffix(ref, "_test.go") && shellGoTestName(fn.Name.Name) {
			entries[fn.Name.Name] = append(entries[fn.Name.Name], value)
		}
	}
	return functions, entries
}

func shellNativeCheckValidTestingSignature(entry shellNativeCheckFunction) (*ast.Object, bool) {
	parameters := nativeCheckTestingParameters(entry.decl.Type, entry.testingAlias)
	if entry.decl.Type.Results != nil || len(parameters) != 1 || parameters[0] == nil || entry.decl.Type.Params.NumFields() != 1 {
		return nil, false
	}
	return parameters[0].Obj, true
}

func inspectShellProjectTestPostimagePreservation(ref, preimageBody string, postFile *ast.File) (string, string) {
	preFile, preErr := parser.ParseFile(token.NewFileSet(), ref, preimageBody, 0)
	if preErr != nil {
		return "", ""
	}
	if postFile.Name.Name != preFile.Name.Name {
		return "native_check_versioned_contract_invalid", ""
	}
	preFuncs, preEntries := extractShellFileTestFunctions(ref, preFile)
	if len(preEntries) == 0 {
		return "", ""
	}
	postFuncs, postEntries := extractShellFileTestFunctions(ref, postFile)
	names := make([]string, 0, len(preEntries))
	for name := range preEntries {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		preMatches := preEntries[name]
		postMatches := postEntries[name]
		if len(postMatches) == 0 {
			return "native_check_missing", name
		}
		if len(postMatches) != 1 {
			return "native_check_ambiguous", name
		}
		if len(preMatches) != 1 {
			continue
		}
		preEntry, postEntry := preMatches[0], postMatches[0]
		preParam, preValidSig := shellNativeCheckValidTestingSignature(preEntry)
		if !preValidSig {
			continue
		}
		postParam, postValidSig := shellNativeCheckValidTestingSignature(postEntry)
		if !postValidSig {
			return "native_check_signature_invalid", name
		}
		preWalk := shellNativeCheckWalk{functions: preFuncs, visiting: make(map[*ast.FuncDecl]bool)}
		hadAssertion := preWalk.function(preEntry, map[*ast.Object]nativeCheckTestingParamKind{preParam: nativeCheckParamT}) && !preWalk.limitExceeded
		if !hadAssertion {
			continue
		}
		postWalk := shellNativeCheckWalk{functions: postFuncs, visiting: make(map[*ast.FuncDecl]bool)}
		if !postWalk.function(postEntry, map[*ast.Object]nativeCheckTestingParamKind{postParam: nativeCheckParamT}) || postWalk.limitExceeded {
			if postWalk.limitExceeded {
				return "native_check_analysis_limit", name
			}
			return "native_check_assertion_unresolved", name
		}
	}
	return "", ""
}

func (m *Biz) handleRuntimeValidationInputStructure(event magicevent.Event, result magicevent.Result) {
	command, ok := shellRuntimeIngressCommand[shellevents.InspectRuntimeValidationInputStructureCommand](event, result)
	if !ok {
		return
	}
	observation, err := inspectShellValidationInputPostimage(rc.RuntimeValidationInputStructureRequest(command))
	if err != nil {
		setCapabilityError(result, err)
		return
	}
	result.Set(shellevents.InspectRuntimeValidationInputStructureResult{Observation: observation}, nil)
}
