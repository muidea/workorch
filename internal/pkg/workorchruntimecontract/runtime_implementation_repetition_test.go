package workorchruntimecontract

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestImplementationRepetitionUsesFullOriginalStateNotRevisionsOrModelClaims(t *testing.T) {
	m, _ := progressPurposeFixture(t)
	w := m.ProofObligations[0].ImplementationWork
	preview := RuntimeImplementationWorkScopePreview{Request: w.Scope.Request, Observation: &w.Scope}
	round := RuntimeImplementationWorkRound{WorkspaceID: m.WorkspaceID, RunID: m.RunID, CoverageWorkItemID: w.Scope.Request.CoverageWorkItemID, PolicyHash: w.PolicyHash, ScopeRequest: w.Scope.Request, ScopeObservation: &w.Scope, CompletedReceiptSetHash: "trusted-original-set"}
	rounds := []RuntimeImplementationWorkRound{round}
	if got := RuntimeImplementationRepeatedWorkStates(preview, rounds); got != 1 {
		t.Fatal(got)
	}
	changed := preview.Clone()
	changed.Request.AuthoritySnapshotID = "another-authority"
	changed.Request.RequestID = "another-request"
	changed.Observation.Content.ManifestRevision = "another-tree-revision"
	if got := RuntimeImplementationRepeatedWorkStates(changed, rounds); got != 1 {
		t.Fatal("identity refreshed repeat guard", got)
	}
	changed.Request.Policy.MaxInputRevisionsPerCWI = 4
	changed.Request.Policy.MaxTargetsPerRound = 2
	if got := RuntimeImplementationRepeatedWorkStates(changed, rounds); got != 1 {
		t.Fatal("method metadata reset physical guard", got)
	}
	foreign := changed.Clone()
	foreign.Request.Policy.OwnerModuleID = "another-owner"
	if got := RuntimeImplementationRepeatedWorkStates(foreign, rounds); got != 0 {
		t.Fatal("borrowed another owner's state", got)
	}
	foreign = changed.Clone()
	foreign.Request.Policy.TargetSelectorSubjectRef = "another-scope"
	if got := RuntimeImplementationRepeatedWorkStates(foreign, rounds); got != 1 {
		t.Fatal("declaration name reset physical guard", got)
	}
	foreign.Observation.Content.Snapshots[0].TargetRef = "another-physical-target"
	if got := RuntimeImplementationRepeatedWorkStates(foreign, rounds); got != 0 {
		t.Fatal("borrowed another physical scope", got)
	}
	raw, _ := json.Marshal(rounds)
	var restored []RuntimeImplementationWorkRound
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if got := RuntimeImplementationRepeatedWorkStates(changed, restored); got != 1 {
		t.Fatal("restart reset guard", got)
	}
	changed.Observation.Content.Snapshots[0] = workContentSnapshot(changed.Observation.Content.Snapshots[0].TargetRef, "different actual content")
	if got := RuntimeImplementationRepeatedWorkStates(changed, restored); got != 0 {
		t.Fatal("different content consumed repeat guard", got)
	}
	for _, field := range []string{"workspace", "run", "cwi", "failed", "unfinished"} {
		r := round.Clone()
		switch field {
		case "workspace":
			r.WorkspaceID = "foreign"
		case "run":
			r.RunID = "foreign"
		case "cwi":
			r.CoverageWorkItemID = "foreign"
		case "failed":
			r.FailedReceiptHash = "failure"
		case "unfinished":
			r.CompletedReceiptSetHash = ""
		}
		if got := RuntimeImplementationRepeatedWorkStates(preview, []RuntimeImplementationWorkRound{r}); got != 0 {
			t.Fatal("borrowed repeat source", field, got)
		}
	}
}

func TestImplementationProofRequestRetainsSemanticGapsWithoutCredit(t *testing.T) {
	m, d := reviewedImplementationPurposeFixture(t, false)
	d.ImplementationPurpose = RuntimeImplementationWorkPurposeTerminal
	d.ImplementationIntent.SelectedRequirementRefs = nil
	assertImplementationSchemaAndParser(t, m, d, true)
	if !d.ImplementationIntent.RequirementReviews[0].WorkRequired || d.ImplementationIntent.PreviousRoundReview.Outcome != "partial" {
		t.Fatal("proof request rewrote known gap")
	}
	if RuntimeImplementationWorkObservationFailure(RuntimeImplementationWorkPurposeChoice{Purpose: d.ImplementationPurpose}, d.ImplementationIntent) != nil {
		t.Fatal("early check became failure before real validation")
	}
}

func TestImplementationRepetitionComparesReviewSnapshots(t *testing.T) {
	m, _ := progressPurposeFixture(t)
	w := m.ProofObligations[0].ImplementationWork
	w.Scope.Content.ExcludedTargetRefs = []string{"checks/input_test.go"}
	w.Scope.Content.ReviewSnapshots = []TargetSnapshot{workContentSnapshot("checks/input_test.go", "package checks // round 1\n")}
	preview := RuntimeImplementationWorkScopePreview{Request: w.Scope.Request, Observation: &w.Scope}
	round := RuntimeImplementationWorkRound{
		WorkspaceID: m.WorkspaceID, RunID: m.RunID,
		CoverageWorkItemID: w.Scope.Request.CoverageWorkItemID, PolicyHash: w.PolicyHash,
		ScopeRequest: w.Scope.Request, ScopeObservation: &w.Scope,
		CompletedReceiptSetHash: "trusted-original-set",
	}
	rounds := []RuntimeImplementationWorkRound{round}
	if got := RuntimeImplementationRepeatedWorkStates(preview, rounds); got != 1 {
		t.Fatalf("identical ReviewSnapshots count = %d, want 1", got)
	}
	changed := preview.Clone()
	changed.Observation.Content.ReviewSnapshots[0] = workContentSnapshot("checks/input_test.go", "package checks // round 2\n")
	if got := RuntimeImplementationRepeatedWorkStates(changed, rounds); got != 0 {
		t.Fatalf("changed ReviewSnapshots count = %d, want 0", got)
	}
}

func TestRuntimeImplementationUnverifiedEffectRoundsAndCheckpointContract(t *testing.T) {
	m, d := progressPurposeFixture(t)
	w := m.ProofObligations[0].ImplementationWork
	cwi := w.Scope.Request.CoverageWorkItemID
	w.Scope.Request.Policy.MaxUnverifiedEffectRounds = 2
	w.Scope.Request.Policy = w.Scope.Request.Policy.Normalized()
	w.Scope.Request.RequestID = implementationWorkScopeRequestID(w.Scope.Request)
	w.Scope.Selection.PrerequisiteID = w.Scope.Request.RequestID
	w.Scope.Selection.SnapshotID = StableRuntimeTargetSelectionSnapshotID(w.Scope.Selection)
	w.Scope.Observation.PrerequisiteID = w.Scope.Request.RequestID
	w.Scope.Observation.ContentHash = w.Scope.Selection.SnapshotID
	w.Scope.Observation.ObservationID = StableRuntimePrerequisiteObservationID(w.Scope.Observation)
	w.PolicyHash = StableRuntimeImplementationWorkPolicyHash(w.Scope.Request.Policy)
	preview := RuntimeImplementationWorkScopePreview{Request: w.Scope.Request, Observation: &w.Scope}
	w.RoundHash = implementationWorkRawHash("implementation-purpose-preview:", preview)

	revReq := w.Scope.Request.Clone()
	revReq.RequestID = "rev-req-1"
	revReq.InputRevision = &RuntimeValidationInputRevision{
		OwnerModuleID:   RuntimeModuleFile,
		InputTargetRefs: []string{"checks/input_test.go"},
		Recipe:          &RuntimeValidationRecipe{ID: "recipe-1", Command: "go", Args: []string{"test", "./..."}},
	}
	rounds := []RuntimeImplementationWorkRound{{
		WorkspaceID: m.WorkspaceID, RunID: m.RunID, CoverageWorkItemID: cwi,
		ScopeRequest: revReq,
	}}
	choices := []RuntimeImplementationWorkPurposeChoice{
		{CoverageWorkItemID: cwi, ScopeRequestID: "eff-1", Purpose: RuntimeImplementationWorkPurposeEffect},
		{CoverageWorkItemID: "other-cwi", ScopeRequestID: "eff-other", Purpose: RuntimeImplementationWorkPurposeEffect},
	}
	if got := RuntimeImplementationUnverifiedEffectRounds(preview, rounds, choices, nil); got != 1 {
		t.Fatalf("unverified rounds with foreign CWI = %d, want 1", got)
	}

	// Completed InputRevision effect counts toward the post-edit checkpoint once preview.Request.InputRevision == nil.
	choices = append(choices, RuntimeImplementationWorkPurposeChoice{CoverageWorkItemID: cwi, ScopeRequestID: "rev-req-1", Purpose: RuntimeImplementationWorkPurposeEffect})
	if got := RuntimeImplementationUnverifiedEffectRounds(preview, rounds, choices, nil); got != 2 {
		t.Fatalf("unverified rounds after ordinary + InputRevision effect = %d, want 2", got)
	}
	// While an InputRevision itself is active, checkpoint returns 0 so required revision is not blocked.
	activeRevPreview := preview
	activeRevPreview.Request.InputRevision = revReq.InputRevision
	if got := RuntimeImplementationUnverifiedEffectRounds(activeRevPreview, rounds, choices, nil); got != 0 {
		t.Fatalf("active InputRevision unverified rounds = %d, want 0", got)
	}

	// terminal_proof resets counter; subsequent reopen watermark also resets counter for unbounded waves.
	afterTerm := append(append([]RuntimeImplementationWorkPurposeChoice(nil), choices...),
		RuntimeImplementationWorkPurposeChoice{CoverageWorkItemID: cwi, ScopeRequestID: "term-1", Purpose: RuntimeImplementationWorkPurposeTerminal},
		RuntimeImplementationWorkPurposeChoice{CoverageWorkItemID: cwi, ScopeRequestID: "eff-3", Purpose: RuntimeImplementationWorkPurposeEffect},
	)
	if got := RuntimeImplementationUnverifiedEffectRounds(preview, rounds, afterTerm, nil); got != 1 {
		t.Fatalf("unverified rounds after terminal_proof + 1 effect = %d, want 1", got)
	}
	reopens := []RuntimeImplementationWorkReopen{{CoverageWorkItemID: cwi, AfterPurposeChoiceCount: len(choices)}}
	if got := RuntimeImplementationUnverifiedEffectRounds(preview, rounds, choices, reopens); got != 0 {
		t.Fatalf("unverified rounds after reopen watermark = %d, want 0", got)
	}

	// Checkpoint disabled EffectAvailable WITHOUT exhausting RepeatedWorkStates:
	// schema + validator MUST allow terminal_proof / implementation_inconclusive and reject BOTH implementation_effect AND implementation_stalled.
	checkpointWork := w.Clone()
	checkpointWork.RepeatedWorkStates = 0
	checkpointWork.UnverifiedEffectRounds = 2
	checkpointWork.UnverifiedEffectCheckpointRequired = true
	checkpointWork.EffectAvailable = false
	mCheckpoint := m.Clone()
	mCheckpoint.ProofObligations[0].ImplementationWork = &checkpointWork
	mCheckpoint.Hash = StableRuntimeSemanticPlanManifestHash(mCheckpoint)
	if err := mCheckpoint.Validate(); err != nil {
		t.Fatalf("checkpoint manifest rejected: %v", err)
	}

	for _, disallowed := range []RuntimeImplementationWorkPurpose{RuntimeImplementationWorkPurposeEffect, RuntimeImplementationWorkPurposeStalled} {
		badDoc := d.Clone()
		badDoc.ManifestHash = mCheckpoint.Hash
		badDoc.ImplementationPurpose = disallowed
		if disallowed == RuntimeImplementationWorkPurposeStalled {
			badDoc.ImplementationIntent.SelectedRequirementRefs = nil
		}
		if err := badDoc.ValidateAgainstManifest(mCheckpoint); err == nil {
			t.Fatalf("checkpoint accepted disallowed purpose %q", disallowed)
		}
		schemaRaw, err := RuntimeSemanticPlanJSONSchemaForRequest(mCheckpoint, RuntimeSemanticPlanStepCoverageOrder, "", 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		var schema map[string]any
		if err := json.Unmarshal([]byte(schemaRaw), &schema); err != nil {
			t.Fatal(err)
		}
		enumRaw := schema["properties"].(map[string]any)["implementationPurpose"].(map[string]any)["enum"].([]any)
		for _, value := range enumRaw {
			if value == string(disallowed) {
				t.Fatalf("checkpoint JSON schema enum %v unexpectedly included %q", enumRaw, disallowed)
			}
		}
	}

	goodDoc := d.Clone()
	goodDoc.ManifestHash = mCheckpoint.Hash
	goodDoc.ImplementationPurpose = RuntimeImplementationWorkPurposeTerminal
	goodDoc.ImplementationIntent.SelectedRequirementRefs = nil
	assertImplementationSchemaAndParser(t, mCheckpoint, goodDoc, true)

	// Contrast: repeated-state exhaustion still permits implementation_stalled.
	mStalled, stalledDoc := reviewedImplementationPurposeFixture(t, true)
	assertImplementationSchemaAndParser(t, mStalled, stalledDoc, true)

	// Combined condition: when BOTH UnverifiedEffectCheckpointRequired AND
	// RepeatedStateExhausted() hold, schema and validator allow terminal_proof,
	// implementation_stalled, and implementation_inconclusive while keeping
	// implementation_effect disallowed.
	mCombined := mStalled.Clone()
	combinedWork := mCombined.ProofObligations[0].ImplementationWork
	combinedWork.Scope.Request.Policy.MaxUnverifiedEffectRounds = 2
	combinedWork.Scope.Request.Policy = combinedWork.Scope.Request.Policy.Normalized()
	combinedWork.Scope.Request.RequestID = implementationWorkScopeRequestID(combinedWork.Scope.Request)
	combinedWork.Scope.Selection.PrerequisiteID = combinedWork.Scope.Request.RequestID
	combinedWork.Scope.Selection.SnapshotID = StableRuntimeTargetSelectionSnapshotID(combinedWork.Scope.Selection)
	combinedWork.Scope.Observation.PrerequisiteID = combinedWork.Scope.Request.RequestID
	combinedWork.Scope.Observation.ContentHash = combinedWork.Scope.Selection.SnapshotID
	combinedWork.Scope.Observation.ObservationID = StableRuntimePrerequisiteObservationID(combinedWork.Scope.Observation)
	combinedWork.PolicyHash = StableRuntimeImplementationWorkPolicyHash(combinedWork.Scope.Request.Policy)
	combinedWork.RoundHash = implementationWorkRawHash("implementation-purpose-preview:", RuntimeImplementationWorkScopePreview{Request: combinedWork.Scope.Request, Observation: &combinedWork.Scope})
	combinedWork.UnverifiedEffectRounds = 2
	combinedWork.UnverifiedEffectCheckpointRequired = true
	combinedWork.EffectAvailable = false
	mCombined.Hash = StableRuntimeSemanticPlanManifestHash(mCombined)
	if err := mCombined.Validate(); err != nil {
		t.Fatalf("combined checkpoint+stalled manifest rejected: %v", err)
	}
	combinedStalledDoc := stalledDoc.Clone()
	combinedStalledDoc.ManifestHash = mCombined.Hash
	combinedStalledDoc.ImplementationPurpose = RuntimeImplementationWorkPurposeStalled
	combinedStalledDoc.ImplementationIntent.SelectedRequirementRefs = nil
	assertImplementationSchemaAndParser(t, mCombined, combinedStalledDoc, true)

	combinedTermDoc := stalledDoc.Clone()
	combinedTermDoc.ManifestHash = mCombined.Hash
	combinedTermDoc.ImplementationPurpose = RuntimeImplementationWorkPurposeTerminal
	combinedTermDoc.ImplementationIntent.SelectedRequirementRefs = nil
	assertImplementationSchemaAndParser(t, mCombined, combinedTermDoc, true)

	combinedEffectDoc := stalledDoc.Clone()
	combinedEffectDoc.ManifestHash = mCombined.Hash
	combinedEffectDoc.ImplementationPurpose = RuntimeImplementationWorkPurposeEffect
	combinedEffectDoc.ImplementationIntent.SelectedRequirementRefs = []string{combinedEffectDoc.ImplementationIntent.RequirementReviews[0].RequirementRef}
	if err := combinedEffectDoc.ValidateAgainstManifest(mCombined); err == nil {
		t.Fatal("combined checkpoint+stalled manifest unexpectedly allowed implementation_effect")
	}

	// Disabled checkpoint (MaxUnverifiedEffectRounds == 0): counter must remain 0
	// even with multiple ordinary implementation_effect choices, and non-zero
	// UnverifiedEffectRounds is rejected by Validate().
	disabledWork := w.Clone()
	disabledWork.Scope.Request.Policy.MaxUnverifiedEffectRounds = 0
	disabledWork.Scope.Request.Policy = disabledWork.Scope.Request.Policy.Normalized()
	disabledWork.Scope.Request.RequestID = implementationWorkScopeRequestID(disabledWork.Scope.Request)
	disabledWork.Scope.Selection.PrerequisiteID = disabledWork.Scope.Request.RequestID
	disabledWork.Scope.Selection.SnapshotID = StableRuntimeTargetSelectionSnapshotID(disabledWork.Scope.Selection)
	disabledWork.Scope.Observation.PrerequisiteID = disabledWork.Scope.Request.RequestID
	disabledWork.Scope.Observation.ContentHash = disabledWork.Scope.Selection.SnapshotID
	disabledWork.Scope.Observation.ObservationID = StableRuntimePrerequisiteObservationID(disabledWork.Scope.Observation)
	disabledWork.PolicyHash = StableRuntimeImplementationWorkPolicyHash(disabledWork.Scope.Request.Policy)
	disabledPreview := RuntimeImplementationWorkScopePreview{Request: disabledWork.Scope.Request, Observation: &disabledWork.Scope}
	if got := RuntimeImplementationUnverifiedEffectRounds(disabledPreview, rounds, choices, nil); got != 0 {
		t.Fatalf("disabled checkpoint unverified rounds = %d, want 0", got)
	}
	disabledWork.UnverifiedEffectRounds = 0
	disabledWork.UnverifiedEffectCheckpointRequired = false
	disabledWork.EffectAvailable = true
	disabledWork.RoundHash = implementationWorkRawHash("implementation-purpose-preview:", disabledPreview)
	if err := disabledWork.Validate(); err != nil {
		t.Fatalf("disabled checkpoint work Validate failed: %v", err)
	}
	badDisabled := disabledWork.Clone()
	badDisabled.UnverifiedEffectRounds = 1
	if err := badDisabled.Validate(); err == nil {
		t.Fatal("Validate() unexpectedly accepted non-zero UnverifiedEffectRounds when MaxUnverifiedEffectRounds == 0")
	}
}

func TestImplementationRepeatedWorkPriorOrdinalsMultiStepAndValidation(t *testing.T) {
	m, _ := progressPurposeFixture(t)
	w := m.ProofObligations[0].ImplementationWork
	cwi := w.Scope.Request.CoverageWorkItemID

	makeRound := func(ordinal int, body string, failed bool) RuntimeImplementationWorkRound {
		obs := w.Scope.Clone()
		obs.Content.Snapshots[0] = workContentSnapshot(obs.Content.Snapshots[0].TargetRef, body)
		r := RuntimeImplementationWorkRound{
			WorkspaceID: m.WorkspaceID, RunID: m.RunID,
			CoverageWorkItemID: cwi, PolicyHash: w.PolicyHash,
			Ordinal:      ordinal,
			ScopeRequest: w.Scope.Request, ScopeObservation: &obs,
			CompletedReceiptSetHash: "trusted-set-" + string(rune('0'+ordinal)),
		}
		if failed {
			r.FailedReceiptHash = "failed-receipt"
		}
		return r
	}

	previewA := RuntimeImplementationWorkScopePreview{Request: w.Scope.Request, Observation: &w.Scope}
	previewA.Observation = new(RuntimeImplementationWorkScopeObservation)
	*previewA.Observation = w.Scope.Clone()
	previewA.Observation.Content.Snapshots[0] = workContentSnapshot(w.Scope.Content.Snapshots[0].TargetRef, "state A")

	// Multi-step cycle A -> B -> C -> A: rounds 1 and 3 match state A; round 2 is B, round 4 is failed A, round 5 is zero-ordinal.
	rounds := []RuntimeImplementationWorkRound{
		makeRound(3, "state A", false),
		makeRound(1, "state A", false),
		makeRound(2, "state B", false),
		makeRound(4, "state A", true),
		makeRound(0, "state A", false),
	}
	foreign := makeRound(2, "state A", false)
	foreign.CoverageWorkItemID = "other-cwi"
	rounds = append(rounds, foreign)

	got := RuntimeImplementationRepeatedWorkOrdinals(previewA, rounds)
	want := []int{1, 3}
	if !slices.Equal(got, want) {
		t.Fatalf("RuntimeImplementationRepeatedWorkOrdinals = %v, want %v", got, want)
	}

	// Empty when no completed state matches.
	previewD := previewA.Clone()
	previewD.Observation.Content.Snapshots[0] = workContentSnapshot(w.Scope.Content.Snapshots[0].TargetRef, "state D")
	if noMatch := RuntimeImplementationRepeatedWorkOrdinals(previewD, rounds); noMatch != nil {
		t.Fatalf("expected nil ordinals for unvisited state D, got %v", noMatch)
	}

	// RuntimeSemanticWorkContext.Validate accepts valid RepeatedWorkPriorOrdinals and rejects malformed combinations.
	validWork := w.Clone()
	validWork.Ordinal = 4
	validWork.PrecedingReceiptSetHash = "trusted-set-3"
	validWork.PreviousRound = &RuntimeImplementationRoundReviewSource{
		Ordinal: 3, DispatchID: "d-3", ReceiptSetHash: "trusted-set-3",
		IntentBinding: &RuntimeImplementationWorkIntentBinding{
			Intent: &RuntimeImplementationIntent{DeclarationRef: "decl", ContentHash: "h", RemainingWork: "rem"},
			Source: RuntimeImplementationWorkPurposeChoice{CoverageWorkItemID: cwi},
		},
		Before: w.Scope.Content.Snapshots,
	}
	validWork.RepeatedWorkStates = 2
	validWork.EffectAvailable = false
	validManifest := m.Clone()
	validManifest.ProofObligations[0].ImplementationWork = &validWork
	validCtx := &RuntimeSemanticWorkContext{
		Content: validWork.Scope.Content.Clone(),
		PriorRounds: []RuntimeSemanticWorkRound{
			{Ordinal: 1, DispatchID: "d-1", ReceiptSetHash: "s-1", Targets: []RuntimeSemanticWorkTarget{{OperationID: "op-1", TargetRefs: []string{"target.txt"}, ReceiptRef: "r-1", ReceiptHash: "h-1"}}},
			{Ordinal: 2, DispatchID: "d-2", ReceiptSetHash: "s-2", Targets: []RuntimeSemanticWorkTarget{{OperationID: "op-2", TargetRefs: []string{"target.txt"}, ReceiptRef: "r-2", ReceiptHash: "h-2"}}},
			{Ordinal: 3, DispatchID: "d-3", ReceiptSetHash: "trusted-set-3", Intent: validWork.PreviousRound.IntentBinding.Intent.Clone(), Targets: []RuntimeSemanticWorkTarget{{OperationID: "op-3", TargetRefs: []string{"target.txt"}, ReceiptRef: "r-3", ReceiptHash: "h-3"}}},
		},
		RepeatedWorkPriorOrdinals: []int{1, 3},
	}
	if err := validCtx.Validate(validManifest); err != nil {
		t.Fatalf("valid RepeatedWorkPriorOrdinals in WorkContext rejected: %v", err)
	}

	for name, mutate := range map[string]func(*RuntimeSemanticPlanManifest, *RuntimeSemanticWorkContext){
		"unsorted": func(_ *RuntimeSemanticPlanManifest, c *RuntimeSemanticWorkContext) {
			c.RepeatedWorkPriorOrdinals = []int{3, 1}
		},
		"duplicate": func(_ *RuntimeSemanticPlanManifest, c *RuntimeSemanticWorkContext) {
			c.RepeatedWorkPriorOrdinals = []int{1, 1}
		},
		"zero_ordinal": func(_ *RuntimeSemanticPlanManifest, c *RuntimeSemanticWorkContext) {
			c.RepeatedWorkPriorOrdinals = []int{0, 1}
		},
		"not_prior": func(_ *RuntimeSemanticPlanManifest, c *RuntimeSemanticWorkContext) {
			c.RepeatedWorkPriorOrdinals = []int{1, 4}
		},
		"exceeds_count": func(_ *RuntimeSemanticPlanManifest, c *RuntimeSemanticWorkContext) {
			c.RepeatedWorkPriorOrdinals = []int{1, 2, 3}
		},
		"zero_repeat_cnt": func(m *RuntimeSemanticPlanManifest, _ *RuntimeSemanticWorkContext) {
			m.ProofObligations[0].ImplementationWork.RepeatedWorkStates = 0
			m.ProofObligations[0].ImplementationWork.EffectAvailable = true
		},
		"non_choice_round": func(m *RuntimeSemanticPlanManifest, _ *RuntimeSemanticWorkContext) {
			pw := m.ProofObligations[0].ImplementationWork
			pw.PurposeChoiceOnly = false
			pw.PreviousRound = nil
			pw.EffectAvailable = false
			pw.RepeatedWorkStates = 0
		},
	} {
		t.Run(name, func(t *testing.T) {
			invalidManifest := validManifest.Clone()
			invalidCtx := validCtx.Clone()
			mutate(&invalidManifest, invalidCtx)
			if err := invalidCtx.Validate(invalidManifest); err == nil {
				t.Fatalf("WorkContext.Validate() unexpectedly accepted invalid RepeatedWorkPriorOrdinals case %s", name)
			}
		})
	}
}
