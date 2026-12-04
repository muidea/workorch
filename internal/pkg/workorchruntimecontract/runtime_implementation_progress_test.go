package workorchruntimecontract

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func progressPurposeFixture(t *testing.T) (RuntimeSemanticPlanManifest, RuntimeSemanticPlanDocument) {
	t.Helper()
	m := semanticWorkValidationManifest(t)
	w := m.ProofObligations[0].ImplementationWork
	w.PurposeChoiceOnly, w.EffectAvailable = true, true
	w.Scope.Request.RequestID = implementationWorkScopeRequestID(w.Scope.Request)
	w.Scope.Selection.PrerequisiteID = w.Scope.Request.RequestID
	w.Scope.Selection.SnapshotID = StableRuntimeTargetSelectionSnapshotID(w.Scope.Selection)
	w.Scope.Observation.PrerequisiteID = w.Scope.Request.RequestID
	w.Scope.Observation.ContentHash = w.Scope.Selection.SnapshotID
	w.Scope.Observation.ObservationID = StableRuntimePrerequisiteObservationID(w.Scope.Observation)
	w.PolicyHash = StableRuntimeImplementationWorkPolicyHash(w.Scope.Request.Policy)
	w.Scope.Content = &RuntimeImplementationWorkContent{ProtocolRef: RuntimeImplementationWorkContentV1, ManifestRevision: w.Scope.Selection.ObservedRevision}
	for _, target := range w.Scope.Selection.TargetRefs {
		w.Scope.Content.Snapshots = append(w.Scope.Content.Snapshots, workContentSnapshot(target, "unchanged original content\n"))
	}
	m.Hash = StableRuntimeSemanticPlanManifestHash(m)
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	decl := m.ProofObligations[0].DeclarationRef
	d := RuntimeSemanticPlanDocument{SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: m.Hash, DefinitionSeedHash: m.DefinitionSeedHash, PlanStep: RuntimeSemanticPlanStepCoverageOrder, ImplementationPurpose: RuntimeImplementationWorkPurposeEffect,
		ImplementationIntent: &RuntimeImplementationIntent{DeclarationRef: decl, ContentHash: w.Scope.Content.Hash(), RemainingWork: "implement the original missing behavior", Reason: "current original content does not implement it"}}
	for _, item := range m.CoverageItems {
		d.CoverageOrder = append(d.CoverageOrder, item.ID)
	}
	for _, ref := range RuntimeImplementationRequirementRefs(m, *w, decl) {
		d.ImplementationIntent.RequirementReviews = append(d.ImplementationIntent.RequirementReviews, RuntimeImplementationRequirementReview{RequirementRef: ref, WorkRequired: true})
		d.ImplementationIntent.SelectedRequirementRefs = append(d.ImplementationIntent.SelectedRequirementRefs, ref)
	}
	return m, d
}

func TestImplementationProgressExactWireReloadAndPurposeConsistency(t *testing.T) {
	m, d := progressPurposeFixture(t)
	raw, err := EncodeRuntimeSemanticPlanPayloadWithManifest(m, d)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeRuntimeSemanticPlanPayloadWithManifest(m, raw)
	if err != nil || StableRuntimeSemanticPlanDocumentHash(decoded) != StableRuntimeSemanticPlanDocumentHash(d) {
		t.Fatal("exact replay failed", err)
	}
	schema, err := RuntimeSemanticPlanJSONSchemaForRequest(m, d.PlanStep, "", 0, nil)
	if err != nil || !strings.Contains(schema, "requirementReviews") {
		t.Fatal("missing progress schema", err)
	}
	for name, mutate := range map[string]func(*RuntimeSemanticPlanDocument){
		"missing-review": func(v *RuntimeSemanticPlanDocument) { v.ImplementationIntent.RequirementReviews = nil },
		"foreign": func(v *RuntimeSemanticPlanDocument) {
			v.ImplementationIntent.RequirementReviews[0].RequirementRef = "foreign"
		},
		"duplicate": func(v *RuntimeSemanticPlanDocument) {
			v.ImplementationIntent.RequirementReviews = append(v.ImplementationIntent.RequirementReviews, v.ImplementationIntent.RequirementReviews[0])
		},
		"no-gap": func(v *RuntimeSemanticPlanDocument) {
			v.ImplementationIntent.RequirementReviews[0].WorkRequired = false
		},
		"no-selection": func(v *RuntimeSemanticPlanDocument) { v.ImplementationIntent.SelectedRequirementRefs = nil },
		"duplicate-selection": func(v *RuntimeSemanticPlanDocument) {
			v.ImplementationIntent.SelectedRequirementRefs = append(v.ImplementationIntent.SelectedRequirementRefs, v.ImplementationIntent.SelectedRequirementRefs[0])
		},
		"contradictory-terminal": func(v *RuntimeSemanticPlanDocument) {
			v.ImplementationPurpose = RuntimeImplementationWorkPurposeTerminal
		},
	} {
		t.Run(name, func(t *testing.T) {
			v := d.Clone()
			mutate(&v)
			if v.ValidateAgainstManifest(m) == nil {
				t.Fatal("inconsistent progress accepted")
			}
			if err := d.ValidateAgainstManifest(m); err != nil {
				t.Fatal("clone aliases original", err)
			}
		})
	}
	d.ImplementationPurpose = RuntimeImplementationWorkPurposeTerminal
	d.ImplementationIntent.SelectedRequirementRefs = nil
	for n := range d.ImplementationIntent.RequirementReviews {
		d.ImplementationIntent.RequirementReviews[n].WorkRequired = false
	}
	if err := d.ValidateAgainstManifest(m); err != nil {
		t.Fatal("independent validation purpose rejected", err)
	}
	raw, _ = json.Marshal(d)
	var loaded RuntimeSemanticPlanDocument
	if json.Unmarshal(raw, &loaded) != nil || loaded.ValidateAgainstManifest(m) != nil {
		t.Fatal("restart changed progress")
	}
}

func TestImplementationProgressCoversCompleteOriginalCheckSet(t *testing.T) {
	m, d := progressPurposeFixture(t)
	w := m.ProofObligations[0].ImplementationWork
	// The public document test above exercises the complete manifest gate. Here
	// isolate set coverage without inventing a different validated inventory.
	m.CoverageItems[0].SourceObligationChecks = []RuntimeSourceObligationCheck{{CheckRef: "original-a"}, {CheckRef: "original-b"}}
	refs := RuntimeImplementationRequirementRefs(m, *w, d.ImplementationIntent.DeclarationRef)
	if !reflect.DeepEqual(refs, []string{"original-a", "original-b"}) {
		t.Fatal(refs)
	}
	d.ImplementationIntent.RequirementReviews = []RuntimeImplementationRequirementReview{{RequirementRef: "original-a", WorkRequired: true}, {RequirementRef: "original-b"}}
	d.ImplementationIntent.SelectedRequirementRefs = []string{"original-a"}
	if err := validateRuntimeImplementationProgress(d, m, w, d.ImplementationIntent.DeclarationRef); err != nil {
		t.Fatal(err)
	}
	d.ImplementationIntent.RequirementReviews = d.ImplementationIntent.RequirementReviews[:1]
	if validateRuntimeImplementationProgress(d, m, w, d.ImplementationIntent.DeclarationRef) == nil {
		t.Fatal("omitted original accepted")
	}
}

func TestImplementationProgressWireRequiresExplicitBoolean(t *testing.T) {
	m, d := progressPurposeFixture(t)
	d.ImplementationPurpose = RuntimeImplementationWorkPurposeTerminal
	d.ImplementationIntent.SelectedRequirementRefs = nil
	for n := range d.ImplementationIntent.RequirementReviews {
		d.ImplementationIntent.RequirementReviews[n].WorkRequired = false
	}
	raw, err := EncodeRuntimeSemanticPlanPayloadWithManifest(m, d)
	if err != nil {
		t.Fatal(err)
	}
	for _, replacement := range []string{"", `,"workRequired":null`, `,"workRequired":"false"`} {
		bad := strings.Replace(string(raw), `,"workRequired":false`, replacement, 1)
		if bad == string(raw) {
			t.Fatal("test did not mutate workRequired")
		}
		if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(m, []byte(bad)); err == nil {
			t.Fatal("missing/null/wrong-type interpreted as no remaining gap")
		}
	}
}

func TestImplementationProgressSchemaMatchesPurposeAndRequiredShape(t *testing.T) {
	m, d := progressPurposeFixture(t)
	rawSchema, err := RuntimeSemanticPlanJSONSchemaForRequest(m, d.PlanStep, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	schemaDoc, err := jsonschema.UnmarshalJSON(strings.NewReader(rawSchema))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("https://workorch.invalid/progress.json", schemaDoc); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("https://workorch.invalid/progress.json")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := EncodeRuntimeSemanticPlanPayloadWithManifest(m, d)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	if err != nil || schema.Validate(v) != nil {
		t.Fatal("positive grammar mismatch", err, schema.Validate(v))
	}
	var base map[string]any
	json.Unmarshal(raw, &base)
	for _, kind := range []string{"missing-boolean", "terminal-gap", "selected-no-gap", "no-selection", "foreign"} {
		t.Run(kind, func(t *testing.T) {
			var v map[string]any
			json.Unmarshal(raw, &v)
			intent := v["implementationIntent"].(map[string]any)
			reviews := intent["requirementReviews"].([]any)
			review := reviews[0].(map[string]any)
			switch kind {
			case "missing-boolean":
				delete(review, "workRequired")
			case "terminal-gap":
				v["implementationPurpose"] = string(RuntimeImplementationWorkPurposeTerminal)
			case "selected-no-gap":
				review["workRequired"] = false
			case "no-selection":
				delete(intent, "selectedRequirementRefs")
			case "foreign":
				review["requirementRef"] = "foreign"
			}
			if schema.Validate(v) == nil {
				t.Fatal("schema permits contradictory/incomplete purpose")
			}
		})
	}
	d.ImplementationPurpose = RuntimeImplementationWorkPurposeTerminal
	d.ImplementationIntent.SelectedRequirementRefs = nil
	for n := range d.ImplementationIntent.RequirementReviews {
		d.ImplementationIntent.RequirementReviews[n].WorkRequired = false
	}
	raw, err = EncodeRuntimeSemanticPlanPayloadWithManifest(m, d)
	if err != nil {
		t.Fatal(err)
	}
	v, err = jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	if err != nil || schema.Validate(v) != nil {
		t.Fatal("terminal grammar mismatch", err, schema.Validate(v))
	}
}

func TestImplementationProgressRequiresOwnerContentWithoutProfileVersionSwitch(t *testing.T) {
	m, d := progressPurposeFixture(t)
	w := m.ProofObligations[0].ImplementationWork
	w.Scope.Content = nil
	m.Hash = StableRuntimeSemanticPlanManifestHash(m)
	if _, err := RuntimeSemanticPlanJSONSchemaForRequest(m, d.PlanStep, "", 0, nil); err == nil {
		t.Fatal("missing current owner content reached provider schema")
	}
	m, d = progressPurposeFixture(t)
	if err := validateRuntimeImplementationProgress(d, m, m.ProofObligations[0].ImplementationWork, d.ImplementationIntent.DeclarationRef); err != nil {
		t.Fatal("current progress contract must not require a Profile version switch", err)
	}
}

func TestImplementationProgressViolationsProduceExactTypedCorrectionDirectives(t *testing.T) {
	t.Parallel()

	decodeDiag := func(t *testing.T, m RuntimeSemanticPlanManifest, raw []byte) *RuntimeCandidatePayloadDiagnostic {
		t.Helper()
		_, err := DecodeRuntimeSemanticPlanPayloadWithManifest(m, raw)
		if err == nil {
			t.Fatal("expected decode rejection")
		}
		var diag *RuntimeCandidatePayloadDiagnostic
		if !errors.As(err, &diag) {
			t.Fatalf("expected *RuntimeCandidatePayloadDiagnostic, got %T (%v)", err, err)
		}
		return diag
	}
	assertDerivesIntentCorrection := func(t *testing.T, m RuntimeSemanticPlanManifest, diag *RuntimeCandidatePayloadDiagnostic, wantPath string, wantRequired []string) {
		t.Helper()
		if len(diag.SemanticViolations) != 1 {
			t.Fatalf("expected 1 typed semantic violation, got %+v (path=%q actual=%q cause=%v)", diag.SemanticViolations, diag.Path, diag.Actual, diag.Cause)
		}
		v := diag.SemanticViolations[0]
		if v.Kind != RuntimeSemanticContractViolationImplementationIntent || v.Path != wantPath {
			t.Fatalf("got violation kind=%q path=%q, want kind=%q path=%q", v.Kind, v.Path, RuntimeSemanticContractViolationImplementationIntent, wantPath)
		}
		if wantRequired != nil && !reflect.DeepEqual(v.Required, wantRequired) {
			t.Fatalf("got required=%v, want %v", v.Required, wantRequired)
		}
		expected := RuntimeExpectedDocumentContract{
			SchemaVersion: RuntimeExpectedDocumentSchemaCurrent, SemanticContextEncoding: RuntimeSemanticContextEncoding,
			DocumentKind: RuntimeProviderDocumentSemanticPlan, PlanStep: RuntimeSemanticPlanStepCoverageOrder,
			ManifestHash: m.Hash, DefinitionSeedHash: m.DefinitionSeedHash, LogicalRequestID: "req-1", StablePrefixHash: "prefix-1",
			CorrectionAttempt: 1, MaxOutputTokens: 4096, MaxRecoveryAttempts: 1,
		}
		expected.Hash = StableRuntimeExpectedDocumentHash(expected)
		obs := RuntimeSemanticCorrectionObservation{
			SchemaVersion:      RuntimeSemanticCorrectionObservationSchemaCurrent,
			OwnerModuleID:      RuntimeModuleOrchestrator,
			Class:              "semantic_plan_rejection",
			Code:               "semantic_plan_invalid",
			Signature:          "semantic-plan/invalid-document",
			SemanticViolations: diag.SemanticViolations,
		}
		directive, err := DeriveRuntimeSemanticCorrectionDirective(m, expected, "prefix-1", obs)
		if err != nil {
			t.Fatalf("DeriveRuntimeSemanticCorrectionDirective failed: %v (violation=%+v)", err, v)
		}
		if len(directive.Violations) != 1 || directive.Violations[0].Path != wantPath {
			t.Fatalf("unexpected directive: %+v", directive)
		}
	}

	// Case 1: Replicate cwi-015 where SourceObligationChecks uses exact checkRef,
	// while provider emits declarationRef instead.
	m, d := progressPurposeFixture(t)
	check := RuntimeSourceObligationCheck{InventoryHash: "inv-1", ObligationID: "obl-015", RequirementID: "req-015", VerificationID: "ver-015", Criterion: "RSS <= 30MB", Declaration: "DoD-015"}
	check.CheckRef = StableRuntimeSourceObligationCheckRef(m.DefinitionRevision, m.CoverageItems[0].ID, check)
	m.CoverageItems[0].SourceObligationChecks = []RuntimeSourceObligationCheck{check}
	var proofReq RuntimeValidationProofRequirement
	if m.ProofObligations[0].ValidationProofRequirement != nil {
		proofReq = m.ProofObligations[0].ValidationProofRequirement.Normalized()
	} else {
		proofReq = RuntimeValidationProofRequirement{
			SchemaVersion:      RuntimeValidationProofRequirementSchemaCurrent,
			DefinitionRevision: m.DefinitionRevision,
			CoverageWorkItemID: m.CoverageItems[0].ID,
			SourceScope:        m.CoverageItems[0].SourceScope,
			SourceID:           m.CoverageItems[0].SourceID,
			SourceTextHash:     stableRuntimeValidationSourceTextHash(m.CoverageItems[0].TargetText),
			DeclarationRef:     m.ProofObligations[0].DeclarationRef,
		}
	}
	proofReq.RequiredCheckRefs = []string{check.CheckRef}
	proofReq.SourceObligationChecks = []RuntimeSourceObligationCheck{check}
	la, err := CompileRuntimeCWILineageAssertions(m.ProofObligations[0].LineageAssertions, m.ProofObligations[0].DeclarationRef, m.CoverageItems[0])
	if err != nil {
		t.Fatal(err)
	}
	proofReq.LineageAssertions = la
	proofReq = proofReq.Normalized()
	proofReq.Hash = StableRuntimeValidationProofRequirementHash(proofReq)
	m.ProofObligations[0].ValidationProofRequirement = &proofReq
	m.Hash = StableRuntimeSemanticPlanManifestHash(m)
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	d.ManifestHash = m.Hash
	rawValidCheck, err := json.Marshal(map[string]any{
		"documentKind":          RuntimeProviderDocumentSemanticPlan,
		"schemaVersion":         RuntimeSemanticPlanDocumentSchemaCurrent,
		"manifestHash":          m.Hash,
		"definitionSeedHash":    m.DefinitionSeedHash,
		"planStep":              RuntimeSemanticPlanStepCoverageOrder,
		"coverageOrder":         d.CoverageOrder,
		"proposals":             []any{},
		"implementationPurpose": string(RuntimeImplementationWorkPurposeEffect),
		"implementationIntent": map[string]any{
			"remainingWork":           "measure RSS after 60s",
			"reason":                  "pending implementation",
			"requirementReviews":      []map[string]any{{"requirementRef": m.ProofObligations[0].DeclarationRef, "workRequired": true}},
			"selectedRequirementRefs": []string{m.ProofObligations[0].DeclarationRef},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	diag := decodeDiag(t, m, rawValidCheck)
	assertDerivesIntentCorrection(t, m, diag, "$.implementationIntent.requirementReviews", []string{check.CheckRef})

	// Case 2: Forbidden terminal_proof when InputRevision is present / invalid implementationPurpose.
	m2, d2 := progressPurposeFixture(t)
	d2.ImplementationPurpose = RuntimeImplementationWorkPurposeStalled // EffectAvailable is true -> forbidden
	rawStalled, err := EncodeRuntimeSemanticPlanPayloadWithManifest(m2, d2)
	if err != nil {
		// Encode calls ValidateAgainstManifest, so build wire directly instead.
		d2.ImplementationPurpose = RuntimeImplementationWorkPurposeEffect
		baseBytes, eErr := EncodeRuntimeSemanticPlanPayloadWithManifest(m2, d2)
		if eErr != nil {
			t.Fatal(eErr)
		}
		var wireMap map[string]any
		_ = json.Unmarshal(baseBytes, &wireMap)
		wireMap["implementationPurpose"] = string(RuntimeImplementationWorkPurposeStalled)
		rawStalled, _ = json.Marshal(wireMap)
	}
	diagStalled := decodeDiag(t, m2, rawStalled)
	assertDerivesIntentCorrection(t, m2, diagStalled, "$.implementationPurpose", nil)

	// Case 3: implementation_effect without selectedRequirementRefs -> exact typed violation.
	var noSelMap map[string]any
	baseBytes, err := EncodeRuntimeSemanticPlanPayloadWithManifest(m2, d2)
	if err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(baseBytes, &noSelMap)
	intentMap := noSelMap["implementationIntent"].(map[string]any)
	intentMap["selectedRequirementRefs"] = []string{}
	rawNoSel, _ := json.Marshal(noSelMap)
	diagNoSel := decodeDiag(t, m2, rawNoSel)
	assertDerivesIntentCorrection(t, m2, diagNoSel, "$.implementationIntent.selectedRequirementRefs", []string{d2.ImplementationIntent.DeclarationRef})

	// Case 4: uncertainty missing on implementation_inconclusive -> $.implementationIntent.uncertainty.
	var incMap map[string]any
	_ = json.Unmarshal(baseBytes, &incMap)
	incMap["implementationPurpose"] = string(RuntimeImplementationWorkPurposeInconclusive)
	incMap["implementationIntent"].(map[string]any)["selectedRequirementRefs"] = []string{}
	rawInc, _ := json.Marshal(incMap)
	diagInc := decodeDiag(t, m2, rawInc)
	assertDerivesIntentCorrection(t, m2, diagInc, "$.implementationIntent.uncertainty", []string{"kind"})

	// Case 5: unexpected previousRoundReview when PreviousRound is nil -> $.implementationIntent.previousRoundReview.
	var prevMap map[string]any
	_ = json.Unmarshal(baseBytes, &prevMap)
	prevMap["implementationIntent"].(map[string]any)["previousRoundReview"] = map[string]any{"outcome": "addressed", "reason": "done"}
	rawPrev, _ := json.Marshal(prevMap)
	diagPrev := decodeDiag(t, m2, rawPrev)
	assertDerivesIntentCorrection(t, m2, diagPrev, "$.implementationIntent.previousRoundReview", nil)

	// Case 6: dependencyTargetRefs outside policy -> $.implementationIntent.dependencyTargetRefs.
	var depMap map[string]any
	_ = json.Unmarshal(baseBytes, &depMap)
	depMap["implementationIntent"].(map[string]any)["dependencyTargetRefs"] = []string{"outside/target.go"}
	rawDep, _ := json.Marshal(depMap)
	diagDep := decodeDiag(t, m2, rawDep)
	assertDerivesIntentCorrection(t, m2, diagDep, "$.implementationIntent.dependencyTargetRefs", nil)

	// Case 7: proof_batch ImplementationWork proposal constraint violation returns ProposalConstraint.
	mWork := semanticWorkValidationManifest(t)
	wWork := mWork.ProofObligations[0].ImplementationWork
	if wWork.PurposeChoiceOnly {
		t.Fatal("expected proof_batch work fixture")
	}
	badProposal := RuntimeSemanticProofProposal{
		CoverageWorkItemID:    mWork.CoverageItems[0].ID,
		DeclarationRef:        mWork.ProofObligations[0].DeclarationRef,
		OwnerModuleID:         RuntimeModuleGit, // outside File work policy
		OperationKind:         StepKindFileWrite,
		Target:                RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyProspectiveOwnerTarget, ProspectiveConstraintRefs: wWork.Scope.Request.Policy.ProspectiveTargetAllOfConstraintRefs, ProspectiveTargetRefs: []string{"deliverable.txt"}},
		RequiredEvidenceKinds: []string{EvidenceKindStateChange},
		RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
	}
	proofDoc := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: mWork.Hash, DefinitionSeedHash: mWork.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepProofBatch, BatchID: "batch-1", BatchSequence: 0, BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{mWork.CoverageItems[0].ID},
		Proposals: []RuntimeSemanticProofProposal{badProposal},
	}
	errWork := proofDoc.ValidateAgainstManifest(mWork)
	if errWork == nil {
		t.Fatal("expected work policy rejection")
	}
	diagWork := runtimeSemanticPayloadAdmissionDiagnostic(errWork, RuntimeSemanticPlanStepProofBatch).(*RuntimeCandidatePayloadDiagnostic)
	if len(diagWork.SemanticViolations) != 1 || diagWork.SemanticViolations[0].Kind != RuntimeSemanticContractViolationProposalConstraint {
		t.Fatalf("expected ProposalConstraint violation for work proposal, got %+v", diagWork)
	}

	// Case 8 (P1-1): Multi-check order preservation when VerificationID order differs from CheckRef hash order.
	mMulti, dMulti := progressPurposeFixture(t)
	checkA := RuntimeSourceObligationCheck{InventoryHash: "inv-m", ObligationID: "obl-m1", RequirementID: "req-m", VerificationID: "ver-a", Criterion: "c1", Declaration: "d1"}
	checkA.CheckRef = StableRuntimeSourceObligationCheckRef(mMulti.DefinitionRevision, mMulti.CoverageItems[0].ID, checkA)
	var checkB RuntimeSourceObligationCheck
	for n := 1; n <= 32; n++ {
		cand := RuntimeSourceObligationCheck{InventoryHash: "inv-m", ObligationID: "obl-m2", RequirementID: "req-m", VerificationID: "ver-b-" + strings.Repeat("x", n), Criterion: "c2", Declaration: "d2"}
		cand.CheckRef = StableRuntimeSourceObligationCheckRef(mMulti.DefinitionRevision, mMulti.CoverageItems[0].ID, cand)
		if cand.CheckRef < checkA.CheckRef {
			checkB = cand
			break
		}
	}
	if checkB.CheckRef == "" || !(checkA.VerificationID < checkB.VerificationID && checkA.CheckRef > checkB.CheckRef) {
		t.Fatalf("failed to build reverse-hash check pair: a=%+v b=%+v", checkA, checkB)
	}
	multiChecks := []RuntimeSourceObligationCheck{checkA, checkB}
	mMulti.CoverageItems[0].SourceObligationChecks = multiChecks
	multiLA, err := CompileRuntimeCWILineageAssertions(mMulti.ProofObligations[0].LineageAssertions, mMulti.ProofObligations[0].DeclarationRef, mMulti.CoverageItems[0])
	if err != nil {
		t.Fatal(err)
	}
	multiReq := RuntimeValidationProofRequirement{
		SchemaVersion:          RuntimeValidationProofRequirementSchemaCurrent,
		DefinitionRevision:     mMulti.DefinitionRevision,
		CoverageWorkItemID:     mMulti.CoverageItems[0].ID,
		SourceScope:            mMulti.CoverageItems[0].SourceScope,
		SourceID:               mMulti.CoverageItems[0].SourceID,
		SourceTextHash:         stableRuntimeValidationSourceTextHash(mMulti.CoverageItems[0].TargetText),
		DeclarationRef:         mMulti.ProofObligations[0].DeclarationRef,
		RequiredCheckRefs:      []string{checkA.CheckRef, checkB.CheckRef},
		SourceObligationChecks: multiChecks,
		LineageAssertions:      multiLA,
	}
	multiReq = multiReq.Normalized()
	multiReq.Hash = StableRuntimeValidationProofRequirementHash(multiReq)
	mMulti.ProofObligations[0].ValidationProofRequirement = &multiReq
	mMulti.Hash = StableRuntimeSemanticPlanManifestHash(mMulti)
	if err := mMulti.Validate(); err != nil {
		t.Fatal(err)
	}
	rawMultiWrongOrder, _ := json.Marshal(map[string]any{
		"documentKind":          RuntimeProviderDocumentSemanticPlan,
		"schemaVersion":         RuntimeSemanticPlanDocumentSchemaCurrent,
		"manifestHash":          mMulti.Hash,
		"definitionSeedHash":    mMulti.DefinitionSeedHash,
		"planStep":              RuntimeSemanticPlanStepCoverageOrder,
		"coverageOrder":         dMulti.CoverageOrder,
		"proposals":             []any{},
		"implementationPurpose": string(RuntimeImplementationWorkPurposeEffect),
		"implementationIntent": map[string]any{
			"remainingWork":           "implement both checks",
			"reason":                  "both pending",
			"requirementReviews":      []map[string]any{{"requirementRef": checkB.CheckRef, "workRequired": true}, {"requirementRef": checkA.CheckRef, "workRequired": true}},
			"selectedRequirementRefs": []string{checkA.CheckRef},
		},
	})
	diagMulti := decodeDiag(t, mMulti, rawMultiWrongOrder)
	assertDerivesIntentCorrection(t, mMulti, diagMulti, "$.implementationIntent.requirementReviews", []string{checkA.CheckRef, checkB.CheckRef})
	obsMulti := RuntimeSemanticCorrectionObservation{
		SchemaVersion: RuntimeSemanticCorrectionObservationSchemaCurrent, OwnerModuleID: RuntimeModuleOrchestrator,
		Class: "semantic_plan_rejection", Code: "semantic_plan_invalid", Signature: "semantic-plan/invalid-document",
		SemanticViolations: diagMulti.SemanticViolations,
	}
	expMulti := RuntimeExpectedDocumentContract{
		SchemaVersion: RuntimeExpectedDocumentSchemaCurrent, SemanticContextEncoding: RuntimeSemanticContextEncoding,
		DocumentKind: RuntimeProviderDocumentSemanticPlan, PlanStep: RuntimeSemanticPlanStepCoverageOrder,
		ManifestHash: mMulti.Hash, DefinitionSeedHash: mMulti.DefinitionSeedHash, LogicalRequestID: "req-multi", StablePrefixHash: "prefix-1",
		CorrectionAttempt: 1, MaxOutputTokens: 4096, MaxRecoveryAttempts: 1,
	}
	expMulti.Hash = StableRuntimeExpectedDocumentHash(expMulti)
	dirMulti, err := DeriveRuntimeSemanticCorrectionDirective(mMulti, expMulti, "prefix-1", obsMulti)
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{checkA.CheckRef, checkB.CheckRef}
	if !reflect.DeepEqual(dirMulti.Violations[0].Required, wantOrder) {
		t.Fatalf("CorrectionDirective sorted CheckRefs out of VerificationID order: got=%v want=%v", dirMulti.Violations[0].Required, wantOrder)
	}
	rawMultiFixed, _ := json.Marshal(map[string]any{
		"documentKind":          RuntimeProviderDocumentSemanticPlan,
		"schemaVersion":         RuntimeSemanticPlanDocumentSchemaCurrent,
		"manifestHash":          mMulti.Hash,
		"definitionSeedHash":    mMulti.DefinitionSeedHash,
		"planStep":              RuntimeSemanticPlanStepCoverageOrder,
		"coverageOrder":         dMulti.CoverageOrder,
		"proposals":             []any{},
		"implementationPurpose": string(RuntimeImplementationWorkPurposeEffect),
		"implementationIntent": map[string]any{
			"remainingWork": "implement both checks",
			"reason":        "both pending",
			"requirementReviews": []map[string]any{
				{"requirementRef": dirMulti.Violations[0].Required[0], "workRequired": true},
				{"requirementRef": dirMulti.Violations[0].Required[1], "workRequired": true},
			},
			"selectedRequirementRefs": []string{dirMulti.Violations[0].Required[0]},
		},
	})
	if _, err := DecodeRuntimeSemanticPlanPayloadWithManifest(mMulti, rawMultiFixed); err != nil {
		t.Fatalf("attempt 1 obeying CorrectionDirective order still rejected: %v", err)
	}

	// Case 9 (P1-2): Invalid/missing implementationPurpose with empty selectedRequirementRefs reports $.implementationPurpose, not selectedRequirementRefs.
	var badPurposeMap map[string]any
	_ = json.Unmarshal(baseBytes, &badPurposeMap)
	badPurposeMap["implementationPurpose"] = "bogus_purpose"
	badPurposeMap["implementationIntent"].(map[string]any)["selectedRequirementRefs"] = []string{}
	rawBadPurpose, _ := json.Marshal(badPurposeMap)
	diagBadPurpose := decodeDiag(t, m2, rawBadPurpose)
	assertDerivesIntentCorrection(t, m2, diagBadPurpose, "$.implementationPurpose", nil)
	if diagBadPurpose.SemanticViolations[0].Actual != "bogus_purpose" {
		t.Fatalf("unexpected actual for invalid purpose: %+v", diagBadPurpose.SemanticViolations[0])
	}
	var missingPurposeMap map[string]any
	_ = json.Unmarshal(baseBytes, &missingPurposeMap)
	missingPurposeMap["implementationPurpose"] = nil
	missingPurposeMap["implementationIntent"].(map[string]any)["selectedRequirementRefs"] = []string{}
	rawMissingPurpose, _ := json.Marshal(missingPurposeMap)
	diagMissingPurpose := decodeDiag(t, m2, rawMissingPurpose)
	assertDerivesIntentCorrection(t, m2, diagMissingPurpose, "$.implementationPurpose", nil)
	if diagMissingPurpose.SemanticViolations[0].Actual != "missing" {
		t.Fatalf("unexpected actual for missing purpose: %+v", diagMissingPurpose.SemanticViolations[0])
	}

	// Case 10 (P1-3): proof_batch compound conditions split into exact target/requiredCheckRefs/requiredEffectScopes violations.
	baseWorkProposal := RuntimeSemanticProofProposal{
		CoverageWorkItemID:    mWork.CoverageItems[0].ID,
		DeclarationRef:        mWork.ProofObligations[0].DeclarationRef,
		OwnerModuleID:         wWork.Scope.Request.Policy.OwnerModuleID,
		OperationKind:         StepKindFileWrite,
		Target:                RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExistingOwnerScope, OwnerScopeTargetRefs: []string{"resource-a"}},
		RequiredEvidenceKinds: []string{EvidenceKindStateChange},
		RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
	}
	tooManyProposalsDoc := proofDoc
	secondWorkProposal := baseWorkProposal
	tooManyProposalsDoc.Proposals = []RuntimeSemanticProofProposal{baseWorkProposal, secondWorkProposal, baseWorkProposal}
	diagTooMany := runtimeSemanticPayloadAdmissionDiagnostic(tooManyProposalsDoc.ValidateAgainstManifest(mWork), RuntimeSemanticPlanStepProofBatch).(*RuntimeCandidatePayloadDiagnostic)
	if len(diagTooMany.SemanticViolations) != 1 || diagTooMany.SemanticViolations[0].Path != "$.proposals[0].target" || diagTooMany.SemanticViolations[0].Actual != "proposal_count_3" {
		t.Fatalf("expected $.proposals[0].target proposal_count_3 violation, got %+v", diagTooMany)
	}
	badCheckRefProposal := baseWorkProposal
	badCheckRefProposal.RequiredCheckRefs = []string{"check-should-not-be-here"}
	badCheckDoc := proofDoc
	badCheckDoc.Proposals = []RuntimeSemanticProofProposal{badCheckRefProposal}
	diagBadCheck := runtimeSemanticPayloadAdmissionDiagnostic(badCheckDoc.ValidateAgainstManifest(mWork), RuntimeSemanticPlanStepProofBatch).(*RuntimeCandidatePayloadDiagnostic)
	if len(diagBadCheck.SemanticViolations) != 1 || diagBadCheck.SemanticViolations[0].Path != "$.proposals[0].requiredCheckRefs" || diagBadCheck.SemanticViolations[0].Actual != "check-should-not-be-here" {
		t.Fatalf("expected $.proposals[0].requiredCheckRefs violation, got %+v", diagBadCheck)
	}
	badScopeProposal := baseWorkProposal
	badScopeProposal.RequiredEffectScopes = []RuntimeEffectScope{RuntimeEffectEphemeralSession}
	badScopeDoc := proofDoc
	badScopeDoc.Proposals = []RuntimeSemanticProofProposal{badScopeProposal}
	diagBadScope := runtimeSemanticPayloadAdmissionDiagnostic(badScopeDoc.ValidateAgainstManifest(mWork), RuntimeSemanticPlanStepProofBatch).(*RuntimeCandidatePayloadDiagnostic)
	if len(diagBadScope.SemanticViolations) != 1 || diagBadScope.SemanticViolations[0].Path != "$.proposals[0].requiredEffectScopes" || diagBadScope.SemanticViolations[0].Actual != string(RuntimeEffectEphemeralSession) {
		t.Fatalf("expected $.proposals[0].requiredEffectScopes violation, got %+v", diagBadScope)
	}
}
