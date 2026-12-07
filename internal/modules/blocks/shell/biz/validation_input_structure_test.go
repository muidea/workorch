package shell

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func shellPostimageFixture(t *testing.T, corpusBytes ...int) (string, rc.RuntimeValidationInputStructureRequest, string) {
	t.Helper()
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("checks")
	}
	root := t.TempDir()
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	good := conjunctiveSourceInput(checks, "", "") + "func TestExtra(t *testing.T){ t.Fatal(\"additive\") }\n"
	bad := good + "func init() {}\n"
	writeNativeStructureSource(t, root, "go.mod", "module fixture\ngo 1.26\n")
	writeNativeStructureSource(t, root, target, bad)
	refs := []string{"go.mod", target}
	if len(corpusBytes) != 0 {
		padding := corpusBytes[0] - len(bad) - len("module fixture\ngo 1.26\n")
		fixtureRef := filepath.ToSlash(filepath.Join(filepath.Dir(target), "notes.txt"))
		writeNativeStructureSource(t, root, fixtureRef, strings.Repeat("x", padding))
		refs = append(refs, fixtureRef)
	}
	manifest := shellTestWorkspaceManifestBinding("postimage", refs)
	surfaces := shellValidationSurfaces([]rc.RuntimeValidationRecipe{recipe}, []rc.RuntimeValidationRecipe{recipe}, []rc.RuntimeValidationRecipe{recipe}, []rc.RuntimeValidationProofRequirement{requirement}, manifest, "tree", root)
	catalog := rc.RuntimeOperationAdmissibility{PrerequisiteID: "catalog", OwnerModuleID: ModuleID, ObservedRevision: "tree", OperationKinds: []string{rc.RuntimeBlockKindManagedValidationSession}, ValidationSurfaces: surfaces}
	catalog.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	if err := catalog.Validate(); err != nil {
		t.Fatal("catalog", err)
	}
	observation := rc.RuntimePrerequisiteObservation{PrerequisiteID: "catalog", Kind: rc.PrerequisiteKindOperationAdmissibility, OwnerModuleID: ModuleID, ContentHash: catalog.SnapshotID, Dependencies: []rc.RuntimeFreshnessDependency{{Domain: rc.RuntimeResourceWorkspaceTree, OwnerModuleID: rc.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree"}}}
	observation.ObservationID = rc.StableRuntimePrerequisiteObservationID(observation)
	if err := observation.Validate(); err != nil {
		t.Fatal("observation", err)
	}
	facts := rc.RuntimeFacts{WorkspaceID: "ws-postimage", RunID: "run-postimage", DefinitionSeed: rc.RuntimeDefinitionSeed{Hash: "seed"}, Focus: rc.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{requirement.CoverageWorkItemID}}, Resources: rc.RuntimeResourceFacts{OperationAdmissibilities: []rc.RuntimeOperationAdmissibility{catalog}, PrerequisiteObservations: []rc.RuntimePrerequisiteObservation{observation}}}
	revision, err := rc.CompileRuntimeOwnerInputRevision(facts)
	if err != nil {
		t.Fatal(err)
	}
	post := rc.RuntimeValidationInputReviewFile{TargetRef: target, Content: good, ContentHash: rc.RuntimeValidationInputContentHash(good)}
	proof := rc.RuntimeOperationReplayProof{OwnerModuleID: rc.RuntimeModuleFile, OperationID: "edit", TargetRefs: []string{target}, BeforeHash: rc.RuntimeValidationInputContentHash(bad), AfterHash: post.ContentHash, AdmissibilitySnapshotID: "file-catalog", AcquisitionBinding: "file-acquisition"}
	request := rc.RuntimeInputStructureRequest(string(facts.WorkspaceID), string(facts.RunID), rc.AuthorityTransaction{AuthoritySnapshotID: "authority"}, "manifest", rc.RuntimeOperation{ID: "edit", Kind: rc.StepKindFileEdit, TargetRefs: []string{target}}, revision, proof, post)
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
	return root, request, good
}

func TestInputPostimageCorpusCapacityIsOwnerConstraintNotIntegrityFailure(t *testing.T) {
	root, request, good := shellPostimageFixture(t, rc.RuntimeValidationDiagnosticSourceMaxBytes-152)
	capacity := request.Revision.Capacity()
	if capacity.Bytes != 262144-152 || capacity.RemainingBytes != 152 || capacity.FileCount != 3 || len(capacity.Targets) != 1 {
		t.Fatalf("lost exact complete corpus capacity: %+v", capacity)
	}
	before, err := os.ReadFile(filepath.Join(root, request.Postimage.TargetRef))
	if err != nil {
		t.Fatal(err)
	}
	for _, delta := range []int{-1, 0, 1, 3786} {
		t.Run(fmt.Sprint(delta), func(t *testing.T) {
			r := request
			size := capacity.Targets[0].MaxPostimageBytes + delta
			// UTF-8 bytes, not characters or estimated tokens.
			r.Postimage.Content = good + "/*字" + strings.Repeat("x", size-len(good)-7) + "*/"
			r.Postimage.ContentHash = rc.RuntimeValidationInputContentHash(r.Postimage.Content)
			r.Proof.AfterHash = r.Postimage.ContentHash
			if err := r.Validate(); err != nil {
				t.Fatal("complete transport rejected before owner observation", err)
			}
			fact, err := inspectShellValidationInputPostimage(r)
			if err != nil || fact.ValidateForRequest(r) != nil {
				t.Fatal("lost formal exact owner fact", err)
			}
			if delta > 0 && fact.Code != "validation_input_review_capacity_exceeded" || delta <= 0 && fact.Code != "" {
				t.Fatalf("wrong capacity classification delta=%d code=%s", delta, fact.Code)
			}
			raw, _ := json.Marshal(r)
			var restored rc.RuntimeValidationInputStructureRequest
			if err := json.Unmarshal(raw, &restored); err != nil {
				t.Fatal(err)
			}
			again, err := inspectShellValidationInputPostimage(restored)
			if err != nil || !reflect.DeepEqual(fact, again) {
				t.Fatal("recovery changed owner outcome", err)
			}
			bad := r
			bad.Postimage.Content += "tamper"
			if _, err := inspectShellValidationInputPostimage(bad); err == nil {
				t.Fatal("integrity failure became correctable constraint")
			}
		})
	}
	after, _ := os.ReadFile(filepath.Join(root, request.Postimage.TargetRef))
	if string(before) != string(after) {
		t.Fatal("constraint inspection executed a write")
	}
}

func TestInputPostimageUsesSameRulesWithoutWriting(t *testing.T) {
	root, request, good := shellPostimageFixture(t)
	before, _ := os.ReadFile(filepath.Join(root, request.Postimage.TargetRef))
	for _, scenario := range []string{"valid", "syntax", "interception", "missing", "signature", "helper-no-assertion"} {
		t.Run(scenario, func(t *testing.T) {
			r := request
			switch scenario {
			case "syntax":
				r.Postimage.Content += "func broken("
			case "interception":
				r.Postimage.Content += "func init(){}\n"
			case "missing":
				r.Postimage.Content = strings.ReplaceAll(good, r.Revision.Binding.CheckAttestations[0].NativeCheckRef, "helperOriginal")
			case "signature":
				r.Postimage.Content = strings.Replace(good, "(t *testing.T)", "()", 1)
			case "helper-no-assertion":
				r.Postimage.Content = strings.ReplaceAll(good, "t.Fatal(", "unreachable(")
			}
			r.Postimage.ContentHash = rc.RuntimeValidationInputContentHash(r.Postimage.Content)
			r.Proof.AfterHash = r.Postimage.ContentHash
			fact, err := inspectShellValidationInputPostimage(r)
			if err != nil || fact.ValidateForRequest(r) != nil {
				t.Fatalf("invalid factual response: %v", err)
			}
			if (fact.Code == "") != (scenario == "valid") {
				t.Fatalf("wrong structure: %+v", fact)
			}
			// Actual filesystem and pure frozen corpus must produce the same code.
			dir := t.TempDir()
			for _, f := range r.Revision.InputFiles() {
				body := f.Content
				if f.TargetRef == r.Postimage.TargetRef {
					body = r.Postimage.Content
				}
				writeNativeStructureSource(t, dir, f.TargetRef, body)
			}
			var refs []string
			for _, f := range r.Revision.InputFiles() {
				refs = append(refs, f.TargetRef)
			}
			disk := inspectShellNativeValidationChecks(dir, refs, r.Revision.Binding.CheckAttestations)
			if disk.Code != fact.Code || disk.CheckRef != fact.CheckRef || !reflect.DeepEqual(disk.TargetRefs, fact.TargetRefs) {
				t.Fatal("write-before/readiness rules diverged", disk, fact)
			}
			raw, _ := json.Marshal(r)
			var restored rc.RuntimeValidationInputStructureRequest
			if json.Unmarshal(raw, &restored) != nil {
				t.Fatal("reload")
			}
			again, err := inspectShellValidationInputPostimage(restored)
			if err != nil || !reflect.DeepEqual(fact, again) {
				t.Fatal("replay changed conclusion", err)
			}
		})
	}
	after, _ := os.ReadFile(filepath.Join(root, request.Postimage.TargetRef))
	if string(before) != string(after) {
		t.Fatal("inspection wrote live source")
	}
}

func TestNeighborPostimageRepairsOnlyExactObservedMethod(t *testing.T) {
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("mapping")
	}
	root := t.TempDir()
	current := shellValidationNativeCheckTargetRef(requirement, checks...)
	neighbor := "historical_test.go"
	original := "package fixture\nimport(\"os\";\"testing\")\nfunc TestOriginal(t *testing.T){_,err:=os.Executable();if err!=nil{t.Fatal(err)}}\n"
	repaired := "package fixture\nimport \"testing\"\nfunc TestOriginal(t *testing.T){t.Fatal(\"original criterion\")}\n"
	writeNativeStructureSource(t, root, "go.mod", "module fixture\ngo 1.26\n")
	writeNativeStructureSource(t, root, current, conjunctiveSourceInput(checks, "", "")+"func init(){}\n")
	writeNativeStructureSource(t, root, neighbor, original)
	binding := shellTestWorkspaceManifestBinding("neighbor", []string{"go.mod", current, neighbor})
	surfaces := shellValidationSurfaces([]rc.RuntimeValidationRecipe{recipe}, []rc.RuntimeValidationRecipe{recipe}, []rc.RuntimeValidationRecipe{recipe}, []rc.RuntimeValidationProofRequirement{requirement}, binding, "tree", root)
	catalog := rc.RuntimeOperationAdmissibility{PrerequisiteID: "catalog", OwnerModuleID: ModuleID, ObservedRevision: "tree", OperationKinds: []string{rc.RuntimeBlockKindManagedValidationSession}, ValidationSurfaces: surfaces}
	catalog.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(catalog)
	observation := rc.RuntimePrerequisiteObservation{PrerequisiteID: "catalog", Kind: rc.PrerequisiteKindOperationAdmissibility, OwnerModuleID: ModuleID, ContentHash: catalog.SnapshotID, Dependencies: []rc.RuntimeFreshnessDependency{{Domain: rc.RuntimeResourceWorkspaceTree, OwnerModuleID: rc.RuntimeModuleFile, SubjectRef: "workspace_deliverable", Revision: "tree"}}}
	observation.ObservationID = rc.StableRuntimePrerequisiteObservationID(observation)
	facts := rc.RuntimeFacts{WorkspaceID: "ws-neighbor", RunID: "run-neighbor", DefinitionSeed: rc.RuntimeDefinitionSeed{Hash: "seed"}, Focus: rc.CoverageFocus{CoverageWorkItemIDs: []common.CoverageWorkItemID{requirement.CoverageWorkItemID}}, Resources: rc.RuntimeResourceFacts{OperationAdmissibilities: []rc.RuntimeOperationAdmissibility{catalog}, PrerequisiteObservations: []rc.RuntimePrerequisiteObservation{observation}}}
	revision, err := rc.CompileRuntimeOwnerInputRevision(facts)
	if err != nil {
		t.Fatal(err)
	}
	post := rc.RuntimeValidationInputReviewFile{TargetRef: neighbor, Content: repaired, ContentHash: rc.RuntimeValidationInputContentHash(repaired)}
	proof := rc.RuntimeOperationReplayProof{OwnerModuleID: rc.RuntimeModuleFile, OperationID: "edit", TargetRefs: []string{neighbor}, BeforeHash: rc.RuntimeValidationInputContentHash(original), AfterHash: post.ContentHash, AdmissibilitySnapshotID: "file-catalog", AcquisitionBinding: "acquisition"}
	request := rc.RuntimeInputStructureRequest(string(facts.WorkspaceID), string(facts.RunID), rc.AuthorityTransaction{AuthoritySnapshotID: "authority"}, "manifest", rc.RuntimeOperation{ID: "edit", Kind: rc.StepKindFileEdit, TargetRefs: []string{neighbor}}, revision, proof, post)
	valid, err := inspectShellValidationInputPostimage(request)
	if err != nil || valid.Code != "" {
		t.Fatalf("neighbor edit incorrectly required unrelated original defect repair: %+v %v", valid, err)
	}
	// Recovery consumes the same frozen source, independently of later disk state.
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var restored rc.RuntimeValidationInputStructureRequest
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	again, err := inspectShellValidationInputPostimage(restored)
	if err != nil || !reflect.DeepEqual(valid, again) {
		t.Fatal("frozen method recovery drift", err)
	}
	// Same target's forbidden method is still rejected, with no mutation/credit.
	request.Postimage.Content = original + "// another image\n"
	request.Postimage.ContentHash = rc.RuntimeValidationInputContentHash(request.Postimage.Content)
	request.Proof.AfterHash = request.Postimage.ContentHash
	invalid, err := inspectShellValidationInputPostimage(request)
	if err != nil || invalid.Code != "native_check_unmanaged_self_execution" {
		t.Fatalf("unrepaired method admitted: %+v %v", invalid, err)
	}
	// Fresh owner observation still reports the independent current-package defect.
	writeNativeStructureSource(t, root, neighbor, repaired)
	if got := inspectShellNativeValidationChecks(root, binding.Manifest.TargetRefs, checks); got.Code != "native_check_versioned_contract_invalid" {
		t.Fatalf("other defect disappeared: %+v", got)
	}
}

func shellFailedSourcePostimageRevision(t *testing.T, extraFailedTarget, extraFailedContent string) (*rc.RuntimeValidationInputRevision, string) {
	t.Helper()
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("checks")
	}
	root := t.TempDir()
	current := shellValidationNativeCheckTargetRef(requirement, checks...)
	lintTarget := "delivery/lint_test.go"
	lintBody := "package delivery\nimport \"testing\"\nfunc TestLint(t *testing.T){if true{t.Fatal(\"stale lint check\")}}\n"
	writeNativeStructureSource(t, root, "go.mod", "module fixture\ngo 1.26\n")
	writeNativeStructureSource(t, root, current, conjunctiveSourceInput(checks, "", ""))
	writeNativeStructureSource(t, root, lintTarget, lintBody)
	refs := []string{"go.mod", current, lintTarget}
	if extraFailedTarget != "" {
		writeNativeStructureSource(t, root, extraFailedTarget, extraFailedContent)
		refs = append(refs, extraFailedTarget)
	}
	manifest := shellTestWorkspaceManifestBinding("failed-source-postimage", refs)
	surfaces := shellValidationSurfaces([]rc.RuntimeValidationRecipe{recipe}, []rc.RuntimeValidationRecipe{recipe}, []rc.RuntimeValidationRecipe{recipe}, []rc.RuntimeValidationProofRequirement{requirement}, manifest, "tree", root)
	if len(surfaces) != 1 || len(surfaces[0].ProofRequirementBindings) != 1 {
		t.Fatalf("expected 1 ready binding, got %+v", surfaces)
	}
	binding := surfaces[0].ProofRequirementBindings[0].Normalized()
	var diagnosticReviews []rc.RuntimeValidationDiagnosticSourceReview
	for _, src := range binding.InputReview.DiagnosticSources {
		diagnosticReviews = append(diagnosticReviews, rc.RuntimeValidationDiagnosticSourceReview{
			SourceRef:       src.SourceRef,
			Conclusion:      rc.RuntimeValidationInputConsistent,
			Reason:          "compatible module metadata",
			InputTargetRefs: []string{src.InputTargetRef},
		})
	}
	depRefs := []string{lintTarget}
	failedInputs := []rc.RuntimeValidationInputReviewFile{{
		TargetRef:   lintTarget,
		Content:     lintBody,
		ContentHash: rc.RuntimeValidationInputContentHash(lintBody),
	}}
	inputTargets := []string{current, lintTarget}
	if extraFailedTarget != "" {
		depRefs = append(depRefs, extraFailedTarget)
		failedInputs = append(failedInputs, rc.RuntimeValidationInputReviewFile{
			TargetRef:   extraFailedTarget,
			Content:     extraFailedContent,
			ContentHash: rc.RuntimeValidationInputContentHash(extraFailedContent),
		})
		inputTargets = append(inputTargets, extraFailedTarget)
	}
	slices.Sort(depRefs)
	slices.Sort(inputTargets)
	var checkReviews []rc.RuntimeValidationInputCheckReview
	for i, ref := range binding.RequiredCheckRefs {
		conclusion := rc.RuntimeValidationInputConsistent
		finding := rc.RuntimeValidationInputCovered
		var deps []string
		if i == 0 {
			conclusion = rc.RuntimeValidationInputConflict
			finding = rc.RuntimeValidationInputConflicting
			deps = depRefs
		}
		checkReviews = append(checkReviews, rc.RuntimeValidationInputCheckReview{
			RequiredCheckRef:     ref,
			Conclusion:           conclusion,
			Reason:               "lint check rejects valid deliverable",
			InputTargetRefs:      []string{current},
			DependencyTargetRefs: deps,
			Obligations: []rc.RuntimeValidationInputObligationReview{{
				CriterionText:   fmt.Sprintf("criterion-%d", i),
				Finding:         finding,
				Reason:          "conflict cites project test",
				InputTargetRefs: []string{current},
			}},
		})
	}
	report := rc.RuntimeValidationInputReview{
		SubjectHash:       binding.InputReview.Hash,
		DiagnosticSources: diagnosticReviews,
		Checks:            checkReviews,
	}
	revision := &rc.RuntimeValidationInputRevision{
		WorkspaceID:            "ws-postimage",
		RunID:                  "run-postimage",
		DefinitionSeedHash:     "seed",
		SourceManifestHash:     "manifest",
		SourceLogicalRequestID: "req-1",
		SourceDocumentHash:     "doc-1",
		OwnerModuleID:          rc.RuntimeModuleFile,
		InputTargetRefs:        inputTargets,
		Binding:                binding,
		Recipe:                 binding.InputReview.Recipe,
		Report:                 report,
		FailedSourceInputs:     failedInputs,
	}
	if err := revision.Validate(); err != nil {
		t.Fatalf("failed-source revision invalid: %v", err)
	}
	return revision, current
}

func TestFailedSourceInputPostimagePreservesProjectTestContractAndIsolatesWorkorchValidation(t *testing.T) {
	lintTarget := "delivery/lint_test.go"
	lintOrig := "package delivery\nimport \"testing\"\nfunc TestLint(t *testing.T){if true{t.Fatal(\"stale lint check\")}}\n"
	revision, current := shellFailedSourcePostimageRevision(t, "", "")

	makeReq := func(rev *rc.RuntimeValidationInputRevision, target, before, after string) rc.RuntimeValidationInputStructureRequest {
		post := rc.RuntimeValidationInputReviewFile{TargetRef: target, Content: after, ContentHash: rc.RuntimeValidationInputContentHash(after)}
		proof := rc.RuntimeOperationReplayProof{OwnerModuleID: rc.RuntimeModuleFile, OperationID: "edit", TargetRefs: []string{target}, BeforeHash: rc.RuntimeValidationInputContentHash(before), AfterHash: post.ContentHash, AdmissibilitySnapshotID: "file-catalog", AcquisitionBinding: "file-acquisition"}
		req := rc.RuntimeInputStructureRequest(string(rev.WorkspaceID), string(rev.RunID), rc.AuthorityTransaction{AuthoritySnapshotID: "authority"}, "manifest", rc.RuntimeOperation{ID: "edit", Kind: rc.StepKindFileEdit, TargetRefs: []string{target}}, rev, proof, post)
		if err := req.Validate(); err != nil {
			t.Fatalf("invalid structure request for %s: %v", target, err)
		}
		return req
	}

	t.Run("valid project test postimage accepted", func(t *testing.T) {
		good := "package delivery\nimport \"testing\"\nfunc TestLint(t *testing.T){if 1+1!=2{t.Fatal(\"real lint failure\")}}\n"
		obs, err := inspectShellValidationInputPostimage(makeReq(revision, lintTarget, lintOrig, good))
		if err != nil || obs.Code != "" {
			t.Fatalf("valid project test edit rejected: obs=%+v err=%v", obs, err)
		}
	})

	for _, tc := range []struct {
		name, body, wantCode, wantCheck string
	}{
		{
			name:      "deleted or renamed TestLint rejected",
			body:      "package delivery\nimport \"testing\"\nfunc TestRenamed(t *testing.T){t.Fatal(\"ok\")}\n",
			wantCode:  "native_check_missing",
			wantCheck: "TestLint",
		},
		{
			name:      "duplicated TestLint rejected",
			body:      "package delivery\nimport \"testing\"\nfunc TestLint(t *testing.T){t.Fatal(\"a\")}\nfunc TestLint(t *testing.T){t.Fatal(\"b\")}\n",
			wantCode:  "native_check_ambiguous",
			wantCheck: "TestLint",
		},
		{
			name:      "broken signature rejected",
			body:      "package delivery\nfunc TestLint(){}\n",
			wantCode:  "native_check_signature_invalid",
			wantCheck: "TestLint",
		},
		{
			name:      "hollowed assertion body rejected",
			body:      "package delivery\nimport \"testing\"\nfunc TestLint(t *testing.T){ _ = t }\n",
			wantCode:  "native_check_assertion_unresolved",
			wantCheck: "TestLint",
		},
		{
			name:     "package rename rejected",
			body:     "package other\nimport \"testing\"\nfunc TestLint(t *testing.T){t.Fatal(\"ok\")}\n",
			wantCode: "native_check_versioned_contract_invalid",
		},
		{
			name:     "os.Executable rejected",
			body:     "package delivery\nimport (\"os\";\"testing\")\nfunc TestLint(t *testing.T){if _,err:=os.Executable();err!=nil{t.Fatal(err)}}\n",
			wantCode: "native_check_unmanaged_self_execution",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obs, err := inspectShellValidationInputPostimage(makeReq(revision, lintTarget, lintOrig, tc.body))
			if err != nil || obs.Code != tc.wantCode || obs.CheckRef != tc.wantCheck {
				t.Fatalf("got code=%q check=%q err=%v, want code=%q check=%q", obs.Code, obs.CheckRef, err, tc.wantCode, tc.wantCheck)
			}
		})
	}

	t.Run("cross-CWI workorch_validation target rejected", func(t *testing.T) {
		otherHarness := "workorch_validation/project/2d63f640cf1d727b6bceef65dab88c74e2cb579c53f3ca7189917f62b3f8f572/input_test.go"
		otherBody := "package project_test\nimport \"testing\"\nfunc TestOther(t *testing.T){t.Fatal(\"other\")}\n"
		otherRev, _ := shellFailedSourcePostimageRevision(t, otherHarness, otherBody)
		goodEdit := "package project_test\nimport \"testing\"\nfunc TestOther(t *testing.T){t.Fatal(\"edited\")}\n"
		obs, err := inspectShellValidationInputPostimage(makeReq(otherRev, otherHarness, otherBody, goodEdit))
		if err != nil || obs.Code != "native_check_source_out_of_scope" {
			t.Fatalf("cross-CWI workorch_validation target not rejected: obs=%+v err=%v", obs, err)
		}
	})

	t.Run("current CWI package file edit allowed alongside FailedSourceInputs", func(t *testing.T) {
		var currentBefore string
		for _, f := range revision.Binding.InputReview.Files {
			if f.TargetRef == current {
				currentBefore = f.Content
			}
		}
		currentAfter := currentBefore + "\nfunc TestAdditive(t *testing.T){t.Fatal(\"additive\")}\n"
		obs, err := inspectShellValidationInputPostimage(makeReq(revision, current, currentBefore, currentAfter))
		if err != nil || obs.Code != "" {
			t.Fatalf("editing current CWI package alongside FailedSourceInputs rejected: obs=%+v err=%v", obs, err)
		}
		badAfter := currentBefore + "\nfunc init(){}\n"
		badObs, err := inspectShellValidationInputPostimage(makeReq(revision, current, currentBefore, badAfter))
		if err != nil || badObs.Code != "native_check_versioned_contract_invalid" {
			t.Fatalf("forbidden init in current CWI not caught alongside FailedSourceInputs: obs=%+v err=%v", badObs, err)
		}
	})
}

func TestPreparationPostimageInspectionWithoutWriting(t *testing.T) {
	recipe, requirement, _ := conjunctiveSourceRequirement(t)
	recipe.AdapterRef = modulecommon.ValidationRecipeAdapterProjectMultiFailureDiagnostic
	checks, ok := shellValidationCheckAttestations(recipe, requirement)
	if !ok {
		t.Fatal("checks")
	}
	target := shellValidationNativeCheckTargetRef(requirement, checks...)
	prep := &rc.RuntimeValidationInputPreparation{
		RequirementHash:         requirement.Hash,
		DefinitionRevision:      requirement.DefinitionRevision,
		CoverageWorkItemID:      requirement.CoverageWorkItemID,
		ValidationOwnerModuleID: ModuleID,
		TargetOwnerModuleID:     rc.RuntimeModuleFile,
		TargetRef:               target,
		CheckAttestations:       checks,
		MaxBytes:                4096,
	}
	makeReq := func(content string) rc.RuntimeValidationInputStructureRequest {
		post := rc.RuntimeValidationInputReviewFile{TargetRef: target, Content: content, ContentHash: rc.RuntimeValidationInputContentHash(content)}
		proof := rc.RuntimeOperationReplayProof{
			OwnerModuleID:           rc.RuntimeModuleFile,
			OperationID:             "write-prep",
			TargetRefs:              []string{target},
			BeforeHash:              "",
			AfterHash:               post.ContentHash,
			AdmissibilitySnapshotID: "file-catalog",
			AcquisitionBinding:      "file-acquisition",
		}
		return rc.RuntimeInputStructureRequestForPreparation(
			"ws-prep",
			"run-prep",
			rc.AuthorityTransaction{AuthoritySnapshotID: "authority"},
			"manifest",
			rc.RuntimeOperation{ID: "write-prep", Kind: rc.StepKindFileWrite, TargetRefs: []string{target}},
			prep,
			proof,
			post,
		)
	}

	t.Run("valid named subtest and testing.TB helper accepted", func(t *testing.T) {
		var body strings.Builder
		body.WriteString("package project_test\nimport \"testing\"\n")
		for _, c := range checks {
			fmt.Fprintf(&body, "func %s(t *testing.T) { t.Run(\"sub\", subCheck) }\n", c.NativeCheckRef)
		}
		body.WriteString("func subCheck(t *testing.T) { assertPrep(t) }\nfunc assertPrep(tb testing.TB) { tb.Helper(); if 1+1 != 2 { tb.Fatalf(\"bad\") } }\n")
		obs, err := inspectShellValidationInputPostimage(makeReq(body.String()))
		if err != nil || obs.Code != "" {
			t.Fatalf("expected valid preparation postimage, got obs=%+v err=%v", obs, err)
		}
	})

	t.Run("missing assertion rejected", func(t *testing.T) {
		var body strings.Builder
		body.WriteString("package project_test\nimport \"testing\"\n")
		for _, c := range checks {
			fmt.Fprintf(&body, "func %s(t *testing.T) { t.Log(\"no assert\") }\n", c.NativeCheckRef)
		}
		obs, err := inspectShellValidationInputPostimage(makeReq(body.String()))
		if err != nil || obs.Code != "native_check_assertion_unresolved" {
			t.Fatalf("expected native_check_assertion_unresolved, got obs=%+v err=%v", obs, err)
		}
	})

	t.Run("oversized postimage rejected as capacity exceeded", func(t *testing.T) {
		valid := conjunctiveSourceInput(checks, "", "")
		oversized := valid + "\n//" + strings.Repeat("a", prep.MaxBytes)
		obs, err := inspectShellValidationInputPostimage(makeReq(oversized))
		if err != nil || obs.Code != "validation_input_review_capacity_exceeded" {
			t.Fatalf("expected validation_input_review_capacity_exceeded, got obs=%+v err=%v", obs, err)
		}
	})

	t.Run("production max bytes oversized postimage passes transport validation and returns capacity exceeded", func(t *testing.T) {
		prodPrep := prep.Clone()
		prodPrep.MaxBytes = rc.RuntimeValidationDiagnosticSourceMaxBytes
		oversized := "//" + strings.Repeat("b", rc.RuntimeValidationDiagnosticSourceMaxBytes+128)
		post := rc.RuntimeValidationInputReviewFile{TargetRef: target, Content: oversized, ContentHash: rc.RuntimeValidationInputContentHash(oversized)}
		proof := rc.RuntimeOperationReplayProof{
			OwnerModuleID: rc.RuntimeModuleFile, OperationID: "write-prep-oversized", TargetRefs: []string{target},
			BeforeHash: "", AfterHash: post.ContentHash, AdmissibilitySnapshotID: "file-catalog", AcquisitionBinding: "file-acquisition",
		}
		prodReq := rc.RuntimeInputStructureRequestForPreparation(
			"ws-prep", "run-prep", rc.AuthorityTransaction{AuthoritySnapshotID: "authority"}, "manifest",
			rc.RuntimeOperation{ID: "write-prep-oversized", Kind: rc.StepKindFileWrite, TargetRefs: []string{target}},
			prodPrep, proof, post,
		)
		obs, err := inspectShellValidationInputPostimage(prodReq)
		if err != nil || obs.Code != "validation_input_review_capacity_exceeded" {
			t.Fatalf("expected validation_input_review_capacity_exceeded for production max bytes, got obs=%+v err=%v", obs, err)
		}
	})

	t.Run("invalid go syntax rejected", func(t *testing.T) {
		obs, err := inspectShellValidationInputPostimage(makeReq("package project_test\nfunc broken("))
		if err != nil || obs.Code != "native_check_source_invalid" {
			t.Fatalf("expected native_check_source_invalid, got obs=%+v err=%v", obs, err)
		}
	})
}
