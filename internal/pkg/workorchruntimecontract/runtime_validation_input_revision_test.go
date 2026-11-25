package workorchruntimecontract

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func inputRevisionFixture(t *testing.T, declareMethod ...bool) (*RuntimeValidationInputRevision, RuntimeSemanticPlanningLedger) {
	t.Helper()
	m, d, _, binding := semanticInputReviewFixture(t)
	for i := range m.OwnerCatalogs {
		c := &m.OwnerCatalogs[i]
		for j := range c.ValidationSurfaces {
			s := &c.ValidationSurfaces[j]
			if s.ID == binding.ValidationRecipeID {
				s.InputTargetOwnerModuleID = RuntimeModuleFile
				s.InputTargetRefs = []string{binding.InputReview.Files[0].TargetRef}
				if len(declareMethod) != 0 && declareMethod[0] {
					for k := range s.ProofRequirementBindings {
						b := &s.ProofRequirementBindings[k]
						method, _ := RuntimeValidationRecipeForID(c.ValidationRecipes, b.ValidationRecipeID)
						b.InputReview.Recipe = &method
						b.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*b.InputReview, *b)
						binding = b.Clone()
					}
				}
			}
		}
		c.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(*c)
	}
	m.Hash = StableRuntimeSemanticPlanManifestHash(m)
	d.ManifestHash = m.Hash
	d.Proposals[1].ValidationInputReview.Checks[0].Conclusion = RuntimeValidationInputConflict
	d.Proposals[1].ValidationInputReview.SubjectHash = binding.InputReview.Hash
	d.Proposals[1].ValidationInputReview.Checks[0].Obligations[0].Finding = RuntimeValidationInputConflicting
	l := RuntimeSemanticPlanningLedger{Phase: RuntimeSemanticPlanningProofBatchDocumentAccepted, Manifest: &m, LogicalRequestID: runtimeSemanticBindingTestRequestID, ActiveBatchID: d.BatchID, BatchDocuments: []RuntimeSemanticPlanDocument{d}}
	v, err := CompileRuntimeValidationInputRevision(l)
	if err != nil {
		t.Fatal(err)
	}
	return v, l
}

func TestInputRevisionOriginalReviewAndEffectPreimage(t *testing.T) {
	v, l := inputRevisionFixture(t)
	before, _ := json.Marshal(l)
	p := &RuntimeOperationReplayProof{OwnerModuleID: v.OwnerModuleID, OperationID: "edit", TargetRefs: v.TargetRefs(), BeforeHash: v.Binding.InputReview.Files[0].ContentHash, AfterHash: RuntimeValidationInputContentHash("changed actual input"), AdmissibilitySnapshotID: "original-owner-catalog"}
	if !v.MatchesReplayProof(p) {
		t.Fatal("exact real effect was blocked")
	}
	for name, mutate := range map[string]func(*RuntimeOperationReplayProof){
		"stale": func(p *RuntimeOperationReplayProof) { p.BeforeHash = "stale" }, "unchanged": func(p *RuntimeOperationReplayProof) { p.AfterHash = p.BeforeHash }, "other owner": func(p *RuntimeOperationReplayProof) { p.OwnerModuleID = RuntimeModuleGit }, "other input": func(p *RuntimeOperationReplayProof) { p.TargetRefs = []string{"unrelated"} }, "missing identity": func(p *RuntimeOperationReplayProof) { p.OperationID = "" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := p.Clone()
			mutate(&bad)
			if v.MatchesReplayProof(&bad) {
				t.Fatal("unbound effect opened reviewed input")
			}
		})
	}
	for _, conclusion := range []string{RuntimeValidationInputConsistent, RuntimeValidationInputInconclusive} {
		bad := v.Clone()
		for i := range bad.Report.Checks {
			bad.Report.Checks[i].Conclusion = conclusion
		}
		if bad.Validate() == nil {
			t.Fatal("unchanged report resampling acquired effect permission")
		}
	}
	copy := v.Clone()
	copy.Binding.InputReview.Files[0].Content = "mutated"
	copy.Report.Checks[0].Reason = "mutated"
	after, _ := json.Marshal(l)
	if string(before) != string(after) {
		t.Fatal("revision compilation/clone mutated raw original")
	}
}

func TestInputRevisionSourceRestartDuplicateAndWorkspaceIsolation(t *testing.T) {
	v, l := inputRevisionFixture(t)
	s := RuntimeSemanticPlanningLedger{History: []RuntimeSemanticPlanningGeneration{{Reason: RuntimeSemanticPlanningRetirementInputRevision, Snapshot: l}}}
	if err := ValidateRuntimeInputRevisionSource(v, s); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*RuntimeValidationInputRevision){"workspace": func(v *RuntimeValidationInputRevision) { v.WorkspaceID = "other" }, "run": func(v *RuntimeValidationInputRevision) { v.RunID = "other" }, "criteria": func(v *RuntimeValidationInputRevision) { v.Binding.DefinitionRevision = "changed" }, "original report": func(v *RuntimeValidationInputRevision) { v.Report.Checks[0].Reason = "changed" }, "request": func(v *RuntimeValidationInputRevision) { v.SourceLogicalRequestID = "other" }} {
		t.Run(name, func(t *testing.T) {
			bad := v.Clone()
			mutate(bad)
			if ValidateRuntimeInputRevisionSource(bad, s) == nil {
				t.Fatal("self-consistent replacement accepted")
			}
		})
	}
	w := RuntimeImplementationWorkLedger{}
	cwi := v.Binding.CoverageWorkItemID
	pending, err := PendingRuntimeValidationInputRevision(s, w, cwi)
	if err != nil || !reflect.DeepEqual(pending, v) {
		t.Fatal(err)
	}
	w.Rounds = []RuntimeImplementationWorkRound{{CoverageWorkItemID: cwi, ScopeRequest: RuntimeImplementationWorkScopeRequest{InputRevision: v.Clone()}}}
	pending, err = PendingRuntimeValidationInputRevision(s, w, cwi)
	if err != nil || pending == nil {
		t.Fatal("pending effect was assumed complete")
	}
	w.Rounds[0].CompletedReceiptSetHash = "real-receipt-set"
	pending, err = PendingRuntimeValidationInputRevision(s, w, cwi)
	if err != nil || pending != nil {
		t.Fatal("completed effect was replayed")
	}
	raw, _ := json.Marshal(w)
	var restarted RuntimeImplementationWorkLedger
	if err := json.Unmarshal(raw, &restarted); err != nil {
		t.Fatal(err)
	}
	if pending, err = PendingRuntimeValidationInputRevision(s, restarted, cwi); err != nil || pending != nil {
		t.Fatal("restart reset revision consumption")
	}
	w.Rounds = append(w.Rounds, w.Rounds[0])
	if _, err = PendingRuntimeValidationInputRevision(s, w, cwi); err == nil {
		t.Fatal("same review funded two effect rounds")
	}
	s.History = append(s.History, s.History[0])
	if ValidateRuntimeInputRevisionSource(v, s) == nil {
		t.Fatal("duplicate source accepted")
	}
}

func TestInputRevisionRecipeIsFrozenOriginalMethodNotCurrentDefault(t *testing.T) {
	v, source := inputRevisionFixture(t, true)
	if v.Recipe == nil || v.Recipe.ID != v.Binding.ValidationRecipeID {
		t.Fatal("original owner execution method lost")
	}
	want := cloneRuntimeInputRecipe(v.Recipe)
	history := RuntimeSemanticPlanningLedger{History: []RuntimeSemanticPlanningGeneration{{Reason: RuntimeSemanticPlanningRetirementInputRevision, Snapshot: source}}}
	raw, _ := json.Marshal(history)
	var restored RuntimeSemanticPlanningLedger
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*RuntimeValidationInputRevision){
		"omission": func(v *RuntimeValidationInputRevision) { v.Recipe = nil },
		"deadline": func(v *RuntimeValidationInputRevision) { v.Recipe.TimeoutMillis = 300000 },
		"identity": func(v *RuntimeValidationInputRevision) { v.Recipe.ID = "other-method" },
		"command":  func(v *RuntimeValidationInputRevision) { v.Recipe.Command = "other-command" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := v.Clone()
			change(bad)
			if ValidateRuntimeInputRevisionSource(bad, restored) == nil {
				t.Fatal("method omission/substitution passed frozen-source reverse proof")
			}
		})
	}
	copy := v.Clone()
	copy.Recipe.Args = append(copy.Recipe.Args, "caller-mutation")
	if !reflect.DeepEqual(v.Recipe, want) || ValidateRuntimeInputRevisionSource(v, restored) != nil {
		t.Fatal("clone or current method mutation changed original source")
	}
}

func TestUndeclaredInputMethodIsNotInferredIntoFrozenHistory(t *testing.T) {
	v, source := inputRevisionFixture(t)
	if v.Recipe != nil || v.Binding.InputReview.Recipe != nil {
		t.Fatal("an undeclared method was inferred into original frozen input")
	}
	history := RuntimeSemanticPlanningLedger{History: []RuntimeSemanticPlanningGeneration{{Reason: RuntimeSemanticPlanningRetirementInputRevision, Snapshot: source}}}
	raw, _ := json.Marshal(history)
	var restored RuntimeSemanticPlanningLedger
	if err := json.Unmarshal(raw, &restored); err != nil || ValidateRuntimeInputRevisionSource(v, restored) != nil {
		t.Fatal("current compiler changed original transaction without a new declaration", err)
	}
}

func TestDeclaredInputReviewMethodRejectsCatalogDeadlineDrift(t *testing.T) {
	_, source := inputRevisionFixture(t, true)
	for _, c := range source.Manifest.OwnerCatalogs {
		for i := range c.ValidationSurfaces {
			for j := range c.ValidationSurfaces[i].ProofRequirementBindings {
				b := &c.ValidationSurfaces[i].ProofRequirementBindings[j]
				if b.InputReview == nil || b.InputReview.Recipe == nil {
					continue
				}
				b.InputReview.Recipe.TimeoutMillis = 300000
				b.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*b.InputReview, *b)
				c.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(c)
				if c.Validate() == nil {
					t.Fatal("self-hashed review changed the execution method without matching original owner recipe")
				}
				return
			}
		}
	}
	t.Fatal("fixture has no declared method")
}

func TestInputRevisionProtectionDoesNotGrantUnrelatedTargets(t *testing.T) {
	v, l := inputRevisionFixture(t)
	other := l.Manifest.OwnerCatalogs[1].Clone()
	for i := range other.ValidationSurfaces {
		other.ValidationSurfaces[i].InputTargetOwnerModuleID = RuntimeModuleFile
		other.ValidationSurfaces[i].InputTargetRefs = append(v.TargetRefs(), "other-input")
	}
	excluded := runtimeWorkInputExclusions(RuntimeModuleFile, []RuntimeOperationAdmissibility{other}, v)
	if !reflect.DeepEqual(excluded, []string{"other-input"}) {
		t.Fatalf("unrelated protection lost: %v", excluded)
	}
	p := RuntimeSemanticProofProposal{OwnerModuleID: v.OwnerModuleID, Target: RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExistingOwnerScope, OwnerScopeTargetRefs: v.TargetRefs()}}
	if err := validateRuntimeInputRevisionTargets(v, p); err != nil {
		t.Fatal(err)
	}
	p.Target.OwnerScopeTargetRefs = []string{"delivery-dependency"}
	if err := validateRuntimeInputRevisionTargets(v, p); err != nil {
		t.Fatal("input permission confined ordinary delivery work", err)
	}
	p.Target = RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyProspectiveOwnerTarget, ProspectiveTargetRefs: v.TargetRefs()}
	if validateRuntimeInputRevisionTargets(v, p) == nil {
		t.Fatal("create-only authority replaced existing input")
	}
	legacy := implementationWorkPolicyFixture()
	raw, _ := json.Marshal(legacy)
	if strings.Contains(string(raw), "inputRevision") {
		t.Fatal("empty extension changed legacy JSON")
	}
	legacy.InputRevisionProtocolRef = "unknown"
	if legacy.Validate() == nil {
		t.Fatal("unknown protocol accepted")
	}
}

func TestInputRevisionDependenciesRetainOrdinaryPolicyAndProtection(t *testing.T) {
	v, _ := inputRevisionFixture(t)
	policy := RuntimeImplementationWorkPolicy{OwnerModuleID: v.OwnerModuleID, MaxTargetsPerRound: 3,
		AllowedOperations:                    []RuntimeOperationVariantRef{{Kind: StepKindFileEdit}, {Kind: StepKindFileWrite}},
		AllowedTargetPolicies:                []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExistingOwnerScope, RuntimeOperationTargetPolicyProspectiveOwnerTarget},
		ProspectiveTargetAllOfConstraintRefs: []string{"owner-creation-constraint"}}
	work := &RuntimeSemanticImplementationWork{Scope: RuntimeImplementationWorkScopeObservation{Request: RuntimeImplementationWorkScopeRequest{CoverageWorkItemID: v.Binding.CoverageWorkItemID, Policy: policy, InputRevision: v}, Selection: RuntimeTargetSelection{TargetRefs: []string{"delivery-dependency", "other-input"}}}, ExcludedTargetRefs: []string{"other-input"}}
	proposal := RuntimeSemanticProofProposal{CoverageWorkItemID: v.Binding.CoverageWorkItemID, OwnerModuleID: v.OwnerModuleID, OperationKind: StepKindFileWrite,
		RequiredEvidenceKinds: []string{EvidenceKindStateChange}, RequiredEffectScopes: []RuntimeEffectScope{RuntimeEffectWorkspaceDurable},
		Target: RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyProspectiveOwnerTarget, ProspectiveTargetRefs: []string{"missing-delivery"}, ProspectiveConstraintRefs: policy.ProspectiveTargetAllOfConstraintRefs}}
	check := func(p RuntimeSemanticProofProposal) error {
		return validateRuntimeSemanticImplementationWorkProofSetAgainstValidatedWork(RuntimeSemanticCWIProofSet{CoverageWorkItemID: v.Binding.CoverageWorkItemID, Proposals: []RuntimeSemanticProofProposal{p}}, work)
	}
	if err := check(proposal); err != nil {
		t.Fatal("missing delivery could not return to ordinary creation", err)
	}
	for _, target := range []string{"delivery-dependency", "other-input", "outside-owner-scope"} {
		p := proposal.Clone()
		p.OperationKind = StepKindFileEdit
		p.Target = RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExistingOwnerScope, OwnerScopeTargetRefs: []string{target}}
		err := check(p)
		if (err == nil) != (target == "delivery-dependency") {
			t.Fatalf("ordinary dependency scope/protection changed for %s: %v", target, err)
		}
	}
	for _, mutate := range []func(*RuntimeSemanticProofProposal){
		func(p *RuntimeSemanticProofProposal) { p.Target.ProspectiveConstraintRefs = nil },
		func(p *RuntimeSemanticProofProposal) { p.Target.ProspectiveTargetRefs = v.TargetRefs() },
		func(p *RuntimeSemanticProofProposal) { p.OwnerModuleID = RuntimeModuleGit },
	} {
		p := proposal.Clone()
		mutate(&p)
		if check(p) == nil {
			t.Fatal("input revision bypassed ordinary owner/creation or reviewed-input constraints")
		}
	}
}

func TestInputRevisionRequiresOriginalRetiredRequest(t *testing.T) {
	v, l := inputRevisionFixture(t)
	l.StablePrefixHash = "original-stable-prefix"
	d := l.BatchDocuments[0]
	s := RuntimeCandidateRequestSession{
		LogicalRequestID: v.SourceLogicalRequestID, DocumentKind: RuntimeProviderDocumentSemanticPlan,
		ManifestHash: v.SourceManifestHash, StablePrefixHash: l.StablePrefixHash,
		State: RuntimeCandidateRequestSessionTerminal,
		ExpectedDocument: &RuntimeExpectedDocumentContract{
			LogicalRequestID: v.SourceLogicalRequestID, ManifestHash: v.SourceManifestHash,
			DefinitionSeedHash: d.DefinitionSeedHash, PlanStep: d.PlanStep,
			BatchID: d.BatchID, BatchSequence: d.BatchSequence, BatchCoverageWorkItemIDs: d.BatchCoverageWorkItemIDs,
		},
		LastOutcome: RuntimeCandidateRequestOutcome{Class: RuntimeCandidateRequestOutcomePrerequisiteStale,
			Code:      RuntimeValidationInputRevisionRetirementOutcome,
			Signature: RuntimeValidationInputRevisionRetirementOutcome + "/" + v.SourceManifestHash + "/" + v.SourceLogicalRequestID},
	}
	history := RuntimeSemanticPlanningLedger{History: []RuntimeSemanticPlanningGeneration{{Reason: RuntimeSemanticPlanningRetirementInputRevision, Snapshot: l}}}
	if err := ValidateRuntimeInputRevisionRequestSources(history, []RuntimeCandidateRequestSession{s}); err != nil {
		t.Fatal(err)
	}
	if ValidateRuntimeInputRevisionRequestSources(history, nil) == nil {
		t.Fatal("report without original request accepted")
	}
	if ValidateRuntimeInputRevisionRequestSources(history, []RuntimeCandidateRequestSession{s, s}) == nil {
		t.Fatal("ambiguous original request accepted")
	}
	for name, mutate := range map[string]func(*RuntimeCandidateRequestSession){
		"pending":             func(s *RuntimeCandidateRequestSession) { s.State = RuntimeCandidateRequestSessionDocumentComplete },
		"unsettled provider":  func(s *RuntimeCandidateRequestSession) { s.ProviderSubmitted = true },
		"missing expectation": func(s *RuntimeCandidateRequestSession) { s.ExpectedDocument = nil },
		"other request":       func(s *RuntimeCandidateRequestSession) { s.LogicalRequestID = "other" },
		"other manifest":      func(s *RuntimeCandidateRequestSession) { s.ManifestHash = "other" },
		"other prefix":        func(s *RuntimeCandidateRequestSession) { s.StablePrefixHash = "other" },
		"other batch":         func(s *RuntimeCandidateRequestSession) { s.ExpectedDocument.BatchID = "other" },
		"other criteria":      func(s *RuntimeCandidateRequestSession) { s.ExpectedDocument.DefinitionSeedHash = "other" },
		"other retirement":    func(s *RuntimeCandidateRequestSession) { s.LastOutcome.Code = "other" },
		"other signature":     func(s *RuntimeCandidateRequestSession) { s.LastOutcome.Signature = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := s.Clone()
			mutate(&bad)
			if ValidateRuntimeInputRevisionRequestSources(history, []RuntimeCandidateRequestSession{bad}) == nil {
				t.Fatal("unbound retired request accepted")
			}
		})
	}
}

func TestRuntimeImplementationWorkTerminalPurposeSelectedSkipsInputRevisionRounds(t *testing.T) {
	v, l := inputRevisionFixture(t)
	cwi := v.Binding.CoverageWorkItemID
	history := RuntimeSemanticPlanningLedger{History: []RuntimeSemanticPlanningGeneration{{
		Reason: RuntimeSemanticPlanningRetirementInputRevision, Snapshot: l,
	}}}

	// 1. No prior terminal_proof, only an InputRevision round completed -> false.
	onlyRevision := RuntimeImplementationWorkLedger{
		PurposeChoices: []RuntimeImplementationWorkPurposeChoice{
			{CoverageWorkItemID: cwi, ScopeRequestID: "req-work-1", Purpose: RuntimeImplementationWorkPurposeEffect},
			{CoverageWorkItemID: cwi, ScopeRequestID: "req-rev-1", Purpose: RuntimeImplementationWorkPurposeEffect},
		},
		Rounds: []RuntimeImplementationWorkRound{
			{CoverageWorkItemID: cwi, Ordinal: 1, ScopeRequest: RuntimeImplementationWorkScopeRequest{RequestID: "req-work-1", CoverageWorkItemID: cwi}, CompletedReceiptSetHash: "receipt-1"},
			{CoverageWorkItemID: cwi, Ordinal: 2, ScopeRequest: RuntimeImplementationWorkScopeRequest{RequestID: "req-rev-1", CoverageWorkItemID: cwi, InputRevision: v}, CompletedReceiptSetHash: "receipt-2"},
		},
	}
	if RuntimeImplementationWorkTerminalPurposeSelected(onlyRevision, history, cwi) {
		t.Fatal("expected false when no ordinary terminal_proof preceded InputRevision")
	}

	// 2. Prior ordinary terminal_proof + still-pending InputRevision -> false until revision finishes.
	pendingRevision := RuntimeImplementationWorkLedger{
		PurposeChoices: []RuntimeImplementationWorkPurposeChoice{
			{CoverageWorkItemID: cwi, ScopeRequestID: "req-work-1", Purpose: RuntimeImplementationWorkPurposeEffect},
			{CoverageWorkItemID: cwi, ScopeRequestID: "req-term-1", Purpose: RuntimeImplementationWorkPurposeTerminal},
		},
		Rounds: []RuntimeImplementationWorkRound{
			{CoverageWorkItemID: cwi, Ordinal: 1, ScopeRequest: RuntimeImplementationWorkScopeRequest{RequestID: "req-work-1", CoverageWorkItemID: cwi}, CompletedReceiptSetHash: "receipt-1"},
		},
	}
	if RuntimeImplementationWorkTerminalPurposeSelected(pendingRevision, history, cwi) {
		t.Fatal("expected false while InputRevision remains pending")
	}

	// 3. Prior ordinary terminal_proof + in-flight InputRevision round -> still false until completed.
	inFlight := pendingRevision
	inFlight.PurposeChoices = append(inFlight.PurposeChoices, RuntimeImplementationWorkPurposeChoice{
		CoverageWorkItemID: cwi, ScopeRequestID: "req-rev-1", Purpose: RuntimeImplementationWorkPurposeEffect,
	})
	inFlight.Rounds = append(inFlight.Rounds, RuntimeImplementationWorkRound{
		CoverageWorkItemID: cwi, Ordinal: 2,
		ScopeRequest: RuntimeImplementationWorkScopeRequest{RequestID: "req-rev-1", CoverageWorkItemID: cwi, InputRevision: v},
	})
	if RuntimeImplementationWorkTerminalPurposeSelected(inFlight, history, cwi) {
		t.Fatal("expected false while InputRevision round is outstanding")
	}

	// 4. Once the InputRevision round completes, prior terminal_proof is preserved (true),
	// avoiding an extra ScopePreview + coverage_order LLM call.
	completed := inFlight
	completed.Rounds[1].CompletedReceiptSetHash = "receipt-rev-1"
	if !RuntimeImplementationWorkTerminalPurposeSelected(completed, history, cwi) {
		t.Fatal("expected preserved terminal_proof after InputRevision round completed")
	}

	// 5. Unrelated CWI choices do not interfere with another CWI.
	if RuntimeImplementationWorkTerminalPurposeSelected(completed, RuntimeSemanticPlanningLedger{}, common.CoverageWorkItemID("cwi-other")) {
		t.Fatal("unrelated CWI inherited terminal_proof")
	}
}

func TestRuntimeImplementationWorkContentReviewTargetsAndSemanticValidation(t *testing.T) {
	v, l := inputRevisionFixture(t)
	cwi := v.Binding.CoverageWorkItemID
	protected := v.InputTargetRefs[0]
	selection := []string{"app.go", protected, "other_input_test.go"}
	excluded := []string{protected, "other_input_test.go"}

	rounds := []RuntimeImplementationWorkRound{{
		CoverageWorkItemID:      cwi,
		Ordinal:                 1,
		ScopeRequest:            RuntimeImplementationWorkScopeRequest{RequestID: "req-1", CoverageWorkItemID: cwi, InputRevision: v},
		CompletedReceiptSetHash: "receipt-set-1",
		WorkingBinding: &RuntimeImplementationWorkingBinding{
			Proposals: []RuntimeSemanticProofProposal{{
				CoverageWorkItemID: cwi,
				Target: RuntimeOperationTargetAuthorization{
					Policy:               RuntimeOperationTargetPolicyExistingOwnerScope,
					OwnerScopeTargetRefs: []string{protected},
				},
			}},
		},
	}}

	got := RuntimeImplementationWorkContentReviewTargets(selection, excluded, rounds, cwi, "")
	if !reflect.DeepEqual(got, []string{protected}) {
		t.Fatalf("review targets = %v, want [%s]", got, protected)
	}
	// Passing scopeRequestID == "req-1" (validating Round 1 itself) yields no prior round.
	if selfGot := RuntimeImplementationWorkContentReviewTargets(selection, excluded, rounds, cwi, "req-1"); selfGot != nil {
		t.Fatalf("round 1 self review targets = %v, want nil", selfGot)
	}
	// If prior round only edited ordinary non-excluded file, review targets must be nil.
	ordinaryRounds := []RuntimeImplementationWorkRound{{
		CoverageWorkItemID:      cwi,
		Ordinal:                 1,
		ScopeRequest:            RuntimeImplementationWorkScopeRequest{RequestID: "req-ord-1", CoverageWorkItemID: cwi},
		CompletedReceiptSetHash: "receipt-set-ord-1",
		WorkingBinding: &RuntimeImplementationWorkingBinding{
			Proposals: []RuntimeSemanticProofProposal{{
				CoverageWorkItemID: cwi,
				Target: RuntimeOperationTargetAuthorization{
					Policy:               RuntimeOperationTargetPolicyExistingOwnerScope,
					OwnerScopeTargetRefs: []string{"app.go"},
				},
			}},
		},
	}}
	if ordGot := RuntimeImplementationWorkContentReviewTargets(selection, excluded, ordinaryRounds, cwi, ""); ordGot != nil {
		t.Fatalf("ordinary prior round review targets = %v, want nil", ordGot)
	}

	// Verify PurposeChoiceOnly semantic work validation requires ReviewSnapshots when PreviousRound touched an excluded target.
	m, _ := progressPurposeFixture(t)
	w := m.ProofObligations[0].ImplementationWork
	shellCatalog := l.Manifest.OwnerCatalogs[1].Clone()
	w.MutationInputCatalogs = []RuntimeOperationAdmissibility{shellCatalog}
	w.ExcludedTargetRefs = []string{protected}
	w.Scope.Selection.Disposition = RuntimeTargetSelectionScope
	w.Scope.Selection.TargetRefs = normalizeStrings(append(w.Scope.Selection.TargetRefs, protected))
	w.Scope.Selection.CandidateTargetRefs = normalizeStrings(append([]string(nil), w.Scope.Selection.TargetRefs...))
	w.Scope.Selection.CandidateCount = len(w.Scope.Selection.TargetRefs)
	w.Scope.Request.ManifestBinding.Manifest.TargetRefs = normalizeStrings(append(w.Scope.Request.ManifestBinding.Manifest.TargetRefs, protected))
	w.Scope.Request.RequestID = implementationWorkScopeRequestID(w.Scope.Request)
	w.Scope.Selection.PrerequisiteID = w.Scope.Request.RequestID
	w.Scope.Selection.SnapshotID = StableRuntimeTargetSelectionSnapshotID(w.Scope.Selection)
	w.Scope.Observation.PrerequisiteID = w.Scope.Request.RequestID
	w.Scope.Observation.ContentHash = w.Scope.Selection.SnapshotID
	w.Scope.Observation.ObservationID = StableRuntimePrerequisiteObservationID(w.Scope.Observation)
	w.Scope.Content.ExcludedTargetRefs = []string{protected}
	w.Ordinal = 2
	w.PrecedingReceiptSetHash = "receipt-set-1"
	w.PreviousRound = &RuntimeImplementationRoundReviewSource{
		Ordinal:        1,
		DispatchID:     "dispatch-1",
		ReceiptSetHash: "receipt-set-1",
		IntentBinding: &RuntimeImplementationWorkIntentBinding{
			Source: RuntimeImplementationWorkPurposeChoice{CoverageWorkItemID: w.Scope.Request.CoverageWorkItemID},
			Intent: &RuntimeImplementationIntent{SelectedRequirementRefs: []string{"req-1"}},
		},
		Before: []TargetSnapshot{workContentSnapshot(protected, "package checks\n")},
	}

	missingReview := w.Clone()
	if err := missingReview.Validate(); err == nil {
		t.Fatal("accepted PurposeChoiceOnly work missing ReviewSnapshots for previous round excluded target")
	}

	w.Scope.Content.ReviewSnapshots = []TargetSnapshot{workContentSnapshot(protected, "package checks // revised\n")}
	if err := w.Validate(); err != nil {
		t.Fatalf("rejected valid PurposeChoiceOnly work with ReviewSnapshots: %v", err)
	}
}

func TestRuntimeImplementationWorkReopensInvalidatePriorTerminalPurposeAndVerifySources(t *testing.T) {
	cwi := common.CoverageWorkItemID("cwi-1")
	otherCWI := common.CoverageWorkItemID("cwi-other")
	ledger := RuntimeImplementationWorkLedger{
		PurposeChoices: []RuntimeImplementationWorkPurposeChoice{
			{CoverageWorkItemID: cwi, ScopeRequestID: "req-1", Purpose: RuntimeImplementationWorkPurposeTerminal},
			{CoverageWorkItemID: otherCWI, ScopeRequestID: "req-other", Purpose: RuntimeImplementationWorkPurposeTerminal},
		},
	}
	if !RuntimeImplementationWorkTerminalPurposeSelected(ledger, RuntimeSemanticPlanningLedger{}, cwi) {
		t.Fatal("expected initial terminal_proof before reopen")
	}
	ledger.Reopens = []RuntimeImplementationWorkReopen{{
		CoverageWorkItemID:      cwi,
		TriggerEvidenceID:       "evidence-rej-1",
		TriggerEvidenceHash:     "hash-rej-1",
		RouteID:                 "reopen-work",
		RouteHash:               "hash-route-1",
		AfterPurposeChoiceCount: len(ledger.PurposeChoices),
	}}
	if RuntimeImplementationWorkTerminalPurposeSelected(ledger, RuntimeSemanticPlanningLedger{}, cwi) {
		t.Fatal("expected reopen to invalidate pre-reopen terminal_proof")
	}
	if !RuntimeImplementationWorkTerminalPurposeSelected(ledger, RuntimeSemanticPlanningLedger{}, otherCWI) {
		t.Fatal("reopen on one CWI leaked onto another CWI")
	}
	ledger.PurposeChoices = append(ledger.PurposeChoices, RuntimeImplementationWorkPurposeChoice{
		CoverageWorkItemID: cwi, ScopeRequestID: "req-2", Purpose: RuntimeImplementationWorkPurposeTerminal,
	})
	if !RuntimeImplementationWorkTerminalPurposeSelected(ledger, RuntimeSemanticPlanningLedger{}, cwi) {
		t.Fatal("expected post-reopen terminal_proof to select terminal phase")
	}

	// Reverse-proof check on ValidateRuntimeImplementationWorkState with 0 rounds + Reopens.
	in := workCompilerSessionFixture(t)
	route := RuntimeValidationFailureRepairRoute{
		ID: "reopen-work", TriggerOwnerModuleID: RuntimeModuleShell, TriggerOperationKind: RuntimeBlockKindManagedValidationSession,
		TriggerDiagnosticClass: ValidationDiagnosticTestFailed, TriggerEvidenceTargetType: ValidationEvidenceTargetValidationOutput,
		TriggerOwnerDiagnosticCode: "owner_check_failed", RepairEvidenceKind: EvidenceKindStateChange,
		RepairOwnerModuleID: RuntimeModuleFile, RepairOperationKinds: []string{StepKindFileWrite},
		RepairTargetPolicy: RuntimeOperationTargetPolicyExistingOwnerScope, RepairTargetRole: "deliverable_implementation",
		RepairDeclarationTargetSelectorRef: "file/workspace_deliverable", RepairDeclarationTargetSelectorOwnerRef: "software-dev",
		RepairDeclarationTargetSelectorSubjectRef: "dodItem_implementation", RepairOperationTargetSelectorRef: "workspace-relative-existing-file-target",
		ReopenImplementationWork: true,
	}
	convergence := RuntimeValidationFailureRepairConvergence{
		ID: "repair", Routes: []RuntimeValidationFailureRepairRoute{route}, RequireFreshValidation: true, MaxAttempts: 2,
	}
	focus := in.Sources.Focuses[0].Clone()
	focus.ValidationFailureRepairConvergence = &convergence
	focus = focus.Normalized()
	rejected := EvidenceFact{ID: "ev-rej-1", Kind: EvidenceKindValidation, Revision: "ev-rev-1"}
	state := RuntimeStateRecord{
		Definition: in.Definition,
		Facts: RuntimeFacts{
			WorkspaceID:       in.Sources.WorkspaceID,
			RunID:             in.Sources.RunID,
			DefinitionSeed:    in.Sources.Seed,
			DefinitionFocuses: []RuntimeDefinitionFocus{focus},
			Evidence:          EvidenceLedger{Rejected: []EvidenceFact{rejected}},
			Activation:        RuntimeActivationContext{ExecutionContract: in.Execution},
		},
		ImplementationWork: RuntimeImplementationWorkLedger{
			Reopens: []RuntimeImplementationWorkReopen{{
				CoverageWorkItemID:      in.Sources.Focuses[0].CoverageWorkItemIDs[0],
				TriggerEvidenceID:       rejected.ID,
				TriggerEvidenceHash:     StableRuntimeEvidenceFactHash(rejected),
				RouteID:                 route.ID,
				RouteHash:               StableRuntimeValidationFailureRepairRouteHash(route),
				AfterPurposeChoiceCount: 0,
			}},
		},
	}
	if err := ValidateRuntimeImplementationWorkState(state.Definition, state.Facts, state.ImplementationWork, state.SemanticPlanning, nil, nil, nil, nil, state.ExecutionBudget); err != nil {
		t.Fatalf("valid reopen with 0 rounds rejected: %v", err)
	}
	for name, mutate := range map[string]func(*RuntimeStateRecord){
		"forged trigger hash": func(r *RuntimeStateRecord) { r.ImplementationWork.Reopens[0].TriggerEvidenceHash = "forged" },
		"forged route hash":   func(r *RuntimeStateRecord) { r.ImplementationWork.Reopens[0].RouteHash = "forged" },
		"non-reopen route": func(r *RuntimeStateRecord) {
			f := r.Facts.DefinitionFocuses[0].Clone()
			c := f.ValidationFailureRepairConvergence.Clone()
			c.Routes[0].ReopenImplementationWork = false
			f.ValidationFailureRepairConvergence = &c
			r.Facts.DefinitionFocuses[0] = f
			r.ImplementationWork.Reopens[0].RouteHash = StableRuntimeValidationFailureRepairRouteHash(c.Routes[0])
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad := state.Clone()
			mutate(&bad)
			if err := ValidateRuntimeImplementationWorkState(bad.Definition, bad.Facts, bad.ImplementationWork, bad.SemanticPlanning, nil, nil, nil, nil, bad.ExecutionBudget); err == nil {
				t.Fatalf("forged reopen %s accepted", name)
			}
		})
	}
}

func TestFailedSourceInputsRevisionTripleGateCapacityAndOmitEmpty(t *testing.T) {
	plain, _ := inputRevisionFixture(t)
	rawPlain, err := json.Marshal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawPlain), "FailedSourceInputs") {
		t.Fatal("empty FailedSourceInputs leaked into JSON despite omitempty")
	}

	buildLedger := func(surfaceHas, failedHas, depConflictHas bool, sourceInputFailure string, duplicateInBinding bool) (RuntimeSemanticPlanningLedger, RuntimeValidationInputReviewFile) {
		_, baseLedger := inputRevisionFixture(t)
		m := baseLedger.Manifest.Clone()
		d := baseLedger.BatchDocuments[0].Clone()
		failedTarget := "delivery/lint_test.go"
		if duplicateInBinding {
			failedTarget = plain.Binding.InputReview.Files[0].TargetRef
		}
		failedBody := "package delivery\nimport \"testing\"\nfunc TestLint(t *testing.T){t.Fatal(\"lint conflict\")}\n"
		failedFile := RuntimeValidationInputReviewFile{
			TargetRef:   failedTarget,
			Content:     failedBody,
			ContentHash: RuntimeValidationInputContentHash(failedBody),
		}
		for i := range m.OwnerCatalogs {
			c := &m.OwnerCatalogs[i]
			for j := range c.ValidationSurfaces {
				s := &c.ValidationSurfaces[j]
				if s.ID == plain.Binding.ValidationRecipeID && surfaceHas && !duplicateInBinding {
					s.InputTargetRefs = normalizeStrings(append(s.InputTargetRefs, failedTarget))
				}
			}
			c.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(*c)
		}
		if failedHas {
			m.FailureInputReview = &RuntimeValidationFailureInputReview{
				SubjectHash: plain.Binding.InputReview.Hash,
				Feedback: RuntimeSemanticExecutionFeedback{
					CoverageWorkItemID: plain.Binding.CoverageWorkItemID,
					Validation: &RuntimeValidationExecutionFeedback{
						RecipeID:           plain.Binding.ValidationRecipeID,
						CheckFailures:      []RuntimeValidationCheckFailure{{CheckRef: plain.Binding.RequiredCheckRefs[0], DiagnosticHash: "diag-1"}},
						SourceInputFailure: sourceInputFailure,
						FailedSourceInputs: []RuntimeValidationInputReviewFile{failedFile},
					},
				},
			}
		}
		m.Hash = StableRuntimeSemanticPlanManifestHash(m)
		d.ManifestHash = m.Hash
		if depConflictHas {
			for pi := range d.Proposals {
				if d.Proposals[pi].ValidationInputReview != nil {
					d.Proposals[pi].ValidationInputReview.Checks[0].DependencyTargetRefs = []string{failedTarget}
				}
			}
		}
		return RuntimeSemanticPlanningLedger{
			Phase:            RuntimeSemanticPlanningProofBatchDocumentAccepted,
			Manifest:         &m,
			LogicalRequestID: baseLedger.LogicalRequestID,
			ActiveBatchID:    d.BatchID,
			BatchDocuments:   []RuntimeSemanticPlanDocument{d},
		}, failedFile
	}

	t.Run("positive triple gate, replay proof, source match, capacity isolation", func(t *testing.T) {
		l, failedFile := buildLedger(true, true, true, "", false)
		v, err := CompileRuntimeValidationInputRevision(l)
		if err != nil {
			t.Fatalf("CompileRuntimeValidationInputRevision failed: %v", err)
		}
		if !reflect.DeepEqual(v.FailedSourceInputs, []RuntimeValidationInputReviewFile{failedFile}) || !v.TargetsInput([]string{failedFile.TargetRef}) {
			t.Fatalf("triple-gated FailedSourceInputs missing: %+v targets=%v", v.FailedSourceInputs, v.InputTargetRefs)
		}
		if err := v.Validate(); err != nil {
			t.Fatalf("valid FailedSourceInputs revision failed Validate: %v", err)
		}
		history := RuntimeSemanticPlanningLedger{History: []RuntimeSemanticPlanningGeneration{{Reason: RuntimeSemanticPlanningRetirementInputRevision, Snapshot: l}}}
		if err := ValidateRuntimeInputRevisionSource(v, history); err != nil {
			t.Fatalf("ValidateRuntimeInputRevisionSource rejected FailedSourceInputs revision: %v", err)
		}
		p := &RuntimeOperationReplayProof{
			OwnerModuleID:           v.OwnerModuleID,
			OperationID:             "edit",
			TargetRefs:              []string{failedFile.TargetRef},
			BeforeHash:              failedFile.ContentHash,
			AfterHash:               RuntimeValidationInputContentHash("updated project test"),
			AdmissibilitySnapshotID: "file-catalog",
		}
		if !v.MatchesReplayProof(p) {
			t.Fatal("MatchesReplayProof rejected valid FailedSourceInputs edit")
		}
		badProof := p.Clone()
		badProof.BeforeHash = "wrong-preimage"
		if v.MatchesReplayProof(&badProof) {
			t.Fatal("MatchesReplayProof accepted wrong preimage hash")
		}

		// Capacity stays isolated between primary InputReview corpus and FailedSourceInputs.
		nearMax := strings.Repeat("a", RuntimeValidationInputReviewMaxBytes-16)
		v.Binding.InputReview.Files[0].Content = nearMax
		v.Binding.InputReview.Files[0].ContentHash = RuntimeValidationInputContentHash(nearMax)
		v.Binding.InputReview.Hash = StableRuntimeValidationInputReviewSubjectHash(*v.Binding.InputReview, v.Binding)
		capView := v.Capacity()
		if capView.Bytes != len(nearMax) || capView.RemainingBytes != 16 || capView.FileCount != len(v.Binding.InputReview.Files) {
			t.Fatalf("FailedSourceInputs polluted primary Capacity envelope: %+v", capView)
		}
		largeFailedPost := RuntimeValidationInputReviewFile{TargetRef: failedFile.TargetRef, Content: strings.Repeat("b", 1024)}
		if !capView.PostimageFits(largeFailedPost) {
			t.Fatalf("FailedSourceInputs postimage wrongly constrained by primary RemainingBytes: %+v", capView)
		}
		overDiag := RuntimeValidationInputReviewFile{TargetRef: failedFile.TargetRef, Content: strings.Repeat("b", RuntimeValidationDiagnosticSourceMaxBytes+1)}
		if capView.PostimageFits(overDiag) {
			t.Fatal("FailedSourceInputs postimage exceeded diagnostic max bytes but was accepted")
		}
		overPrimary := RuntimeValidationInputReviewFile{TargetRef: v.Binding.InputReview.Files[0].TargetRef, Content: nearMax + strings.Repeat("x", 17)}
		if capView.PostimageFits(overPrimary) {
			t.Fatal("primary postimage exceeded primary remaining bytes")
		}
	})

	for _, name := range []string{"missing_surface_target", "missing_failed_source", "missing_dependency_finding", "source_input_failure_nonempty", "duplicate_in_binding"} {
		t.Run("negative_"+name, func(t *testing.T) {
			var l RuntimeSemanticPlanningLedger
			switch name {
			case "missing_surface_target":
				l, _ = buildLedger(false, true, true, "", false)
			case "missing_failed_source":
				l, _ = buildLedger(true, false, true, "", false)
			case "missing_dependency_finding":
				l, _ = buildLedger(true, true, false, "", false)
			case "source_input_failure_nonempty":
				l, _ = buildLedger(true, true, true, "native_source_timeout", false)
			case "duplicate_in_binding":
				l, _ = buildLedger(true, true, true, "", true)
			}
			v, err := CompileRuntimeValidationInputRevision(l)
			if err != nil {
				t.Fatalf("CompileRuntimeValidationInputRevision failed unexpectedly on primary conflict: %v", err)
			}
			if len(v.FailedSourceInputs) != 0 {
				t.Fatalf("%s unexpectedly unlocked FailedSourceInputs: %+v", name, v.FailedSourceInputs)
			}
		})
	}

	t.Run("negative_owner_observation_with_failed_sources", func(t *testing.T) {
		v, _ := buildLedger(true, true, true, "", false)
		compiled, err := CompileRuntimeValidationInputRevision(v)
		if err != nil {
			t.Fatal(err)
		}
		compiled.OwnerObservation = &RuntimeValidationInputRevisionObservation{}
		if compiled.Validate() == nil {
			t.Fatal("Validate accepted OwnerObservation carrying FailedSourceInputs")
		}
	})

	t.Run("negative_validate_rejects_manually_duplicated_binding_file", func(t *testing.T) {
		l, _ := buildLedger(true, true, true, "", false)
		compiled, err := CompileRuntimeValidationInputRevision(l)
		if err != nil {
			t.Fatal(err)
		}
		dup := compiled.Binding.InputReview.Files[0]
		compiled.FailedSourceInputs = append(compiled.FailedSourceInputs, dup)
		compiled.Report.Checks[0].DependencyTargetRefs = normalizeStrings(append(compiled.Report.Checks[0].DependencyTargetRefs, dup.TargetRef))
		compiled.InputTargetRefs = normalizeStrings(append(compiled.InputTargetRefs, dup.TargetRef))
		if compiled.Validate() == nil {
			t.Fatal("Validate accepted FailedSourceInputs duplicating Binding.InputReview.Files")
		}
	})
}
