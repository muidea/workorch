package llm

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestChangeReviewLocalReferencesAreExactAndRejectMissingForeignAndDuplicateSources(t *testing.T) {
	body := "完整当前事实\r\n"
	f := rc.RuntimeValidationInputReviewFile{TargetRef: "resource", Content: body, ContentHash: rc.RuntimeValidationInputContentHash(body)}
	context := &rc.RuntimeChangeReviewContext{WorkspaceID: "ws", RunID: "run", DefinitionRevision: "definition", Current: []rc.RuntimeValidationInputReviewFile{f}}
	sources := []runtimeChangeReviewBodySource{{"C3.workContext.content.snapshots[0].Content", f}}
	for _, name := range []string{"exact", "missing", "duplicate", "foreign", "changed-body", "changed-target"} {
		t.Run(name, func(t *testing.T) {
			c := context.Clone()
			refs := compactChangeReviewFiles(c, sources)
			if len(refs) != 1 || c.Current[0].Content != "" || context.Current[0].Content != body {
				t.Fatal("not lossless/detached")
			}
			src := append([]runtimeChangeReviewBodySource(nil), sources...)
			switch name {
			case "missing":
				src = nil
			case "duplicate":
				refs = append(refs, refs[0])
			case "foreign":
				refs[0].Source = "another-request/source"
			case "changed-body":
				src[0].file.Content += "tampered"
			case "changed-target":
				src[0].file.TargetRef = "foreign"
			}
			err := expandChangeReviewFiles(c, refs, src)
			if name == "exact" {
				if err != nil || !reflect.DeepEqual(c, context) {
					t.Fatal("lossy reference", err)
				}
			} else if err == nil {
				t.Fatal("invalid reference reached provider")
			}
		})
	}
}

func TestChangeReviewRenderedIntegrityAndFrozenRecovery(t *testing.T) {
	r, base := frozenProviderFixture(t)
	c := &rc.RuntimeChangeReviewContext{WorkspaceID: r.SemanticContext.WorkspaceID, RunID: r.SemanticContext.RunID, DefinitionRevision: r.SemanticContext.Definition.Revision}
	for _, s := range r.SemanticContext.WorkContext.Content.Snapshots {
		c.Current = append(c.Current, rc.RuntimeValidationInputReviewFile{TargetRef: s.TargetRef, ContentHash: s.ContentHash, Content: s.Content})
	}
	preimage := rc.RuntimeValidationInputReviewFile{TargetRef: c.Current[0].TargetRef, Content: strings.Repeat("exact auxiliary preimage\r\n", 100)}
	preimage.ContentHash = rc.RuntimeValidationInputContentHash(preimage.Content)
	body := c.Current[0].Content
	op := rc.RuntimeOperation{ID: "auxiliary", Kind: rc.StepKindFileEdit, TargetRefs: []string{preimage.TargetRef}, Parameters: []rc.OperationParameter{{Name: "oldText", String: &preimage.Content}, {Name: "newText", String: &body}}}
	c.Changes = []rc.RuntimeChangeReviewOperation{{Operation: op, OperationHash: rc.StableRuntimeOperationHash(op), ExecutionKey: "original-key", Fence: 1, DispatchID: "original-dispatch", OperationID: op.ID, OwnerModuleID: rc.RuntimeModuleFile, ReceiptRef: "runtime-receipt/original-key", ReceiptHash: "original-receipt-hash", TargetRef: preimage.TargetRef, BeforeHash: preimage.ContentHash, AfterHash: c.Current[0].ContentHash, Baseline: &preimage}}
	r.SemanticContext.ChangeReview = c
	p, err := runtimeProviderRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 2; i++ {
		if base.PromptContext.Sections[i].Content != p.PromptContext.Sections[i].Content {
			t.Fatalf("volatile change facts moved into C%d", i)
		}
	}
	metrics := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[5], p.PromptContext)
	var expanded runtimeSemanticTailProjection
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[5].Content), &expanded); err != nil {
		t.Fatal(err)
	}
	reviewSources := semanticSharedFileBodySourcesFromJSON([]byte(p.PromptContext.Sections[3].Content))
	if err := expandChangeReviewFiles(expanded.ChangeReview, expanded.ChangeReviewFileRefs, reviewSources); err != nil {
		t.Fatal(err)
	}
	if err := expandChangeReviewBaselinesAndValues(expanded.ChangeReview, expanded.ChangeReviewBaselineRefs, expanded.ChangeReviewValueRefs, reviewSources); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(expanded.ChangeReview, c) {
		t.Fatal("rendered projection lost original auxiliary preimage or operation")
	}
	refCount := len(expanded.ChangeReviewFileRefs) + len(expanded.ChangeReviewBaselineRefs) + len(expanded.ChangeReviewValueRefs)
	expanded.ChangeReviewFileRefs = nil
	expanded.ChangeReviewBaselineRefs = nil
	expanded.ChangeReviewValueRefs = nil
	expandedJSON, _ := json.Marshal(expanded)
	if metrics.LocalReferences != refCount || metrics.BodyBytes != len(p.PromptContext.Sections[5].Content) || metrics.ExpandedBytes != len(expandedJSON) {
		t.Fatal("actual/expanded accounting is not exact", metrics)
	}
	var tail runtimeSemanticTailProjection
	if json.Unmarshal([]byte(p.PromptContext.Sections[5].Content), &tail) != nil || len(tail.ChangeReviewFileRefs) != len(c.Current) || len(tail.ChangeReviewValueRefs) == 0 {
		t.Fatal("body duplicated instead of exactly referenced")
	}
	for _, mutate := range []string{"omitted", "foreign", "changed", "lost-ref", "lost-value-ref", "foreign-value-ref", "mixed-value", "instruction"} {
		candidate := p
		prompt := *p.PromptContext
		prompt.Sections = append(prompt.Sections[:0:0], p.PromptContext.Sections...)
		candidate.PromptContext = &prompt
		var v runtimeSemanticTailProjection
		json.Unmarshal([]byte(prompt.Sections[5].Content), &v)
		switch mutate {
		case "omitted":
			v.ChangeReview = nil
		case "foreign":
			v.ChangeReview.WorkspaceID = "other-workspace"
		case "changed":
			v.ChangeReview.Current[0].ContentHash = "another-version"
		case "lost-ref":
			v.ChangeReviewFileRefs = nil
		case "lost-value-ref":
			v.ChangeReviewValueRefs = nil
		case "foreign-value-ref":
			v.ChangeReviewValueRefs[0].SourceIndex = len(v.ChangeReview.Changes)
		case "mixed-value":
			v.ChangeReview.Changes[0].Operation.Parameters[0].String = &body
		case "instruction":
			prompt.Sections[4].Content = strings.Replace(prompt.Sections[4].Content, "change_review", "removed_rule", 1)
		}
		if mutate != "instruction" {
			raw, _ := json.Marshal(v)
			prompt.Sections[5].Content = string(raw)
		}
		if validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, 0, nil, nil, candidate.ContextBudget, candidate.PromptContext) == nil {
			t.Fatal("corrupt source/instruction admitted", mutate)
		}
	}
	frozen, ref, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	r.FrozenInput, r.FrozenInputRef = frozen, ref
	original, _ := json.Marshal(sectionMessages(p, false))
	r.SemanticContext.ChangeReview.Current[0].Content = "new current fact must wait for a new request"
	r.SemanticContext.ChangeReview.Changes[0].Baseline.Content = "new preimage must wait for a new request"
	replay, err := runtimeProviderRequestForSubmission(r)
	if err != nil {
		t.Fatal(err)
	}
	actual, _ := json.Marshal(sectionMessages(replay, false))
	if !bytes.Equal(original, actual) {
		t.Fatal("recovery rewrote frozen source or requested fresh model sampling")
	}
}

func TestChangeReviewCompactsAndValidatesExcludedReviewSnapshots(t *testing.T) {
	r := runtimeSemanticProviderTestRequest(t)
	ctx := &r.SemanticContext
	target := "checks/input_test.go"
	mainTarget := "main.go"
	manifestTargets := []string{target, mainTarget}
	beforeBody := strings.Repeat("before input body\r\n", 40)
	afterBody := strings.Repeat("after input body\r\n", 40)
	mainBody := "original work bytes"
	snap := func(ref, body string) rc.TargetSnapshot {
		return rc.TargetSnapshot{
			TargetRef:    ref,
			Content:      body,
			ContentHash:  rc.RuntimeValidationInputContentHash(body),
			ContentState: rc.SnapshotContentStateComplete,
			Size:         int64(len(body)),
		}
	}

	policy := rc.RuntimeImplementationWorkPolicy{
		ProtocolRef:                 rc.RuntimeImplementationWorkProtocolV1,
		OwnerModuleID:               rc.RuntimeModuleFile,
		AllowedOperations:           []rc.RuntimeOperationVariantRef{{Kind: rc.StepKindFileWrite}},
		AllowedTargetPolicies:       []rc.RuntimeOperationTargetPolicy{rc.RuntimeOperationTargetPolicyExistingOwnerScope},
		TargetSelectorRef:           "work-scope",
		TargetSelectorOwnerRef:      "profile/work",
		TargetSelectorSubjectRef:    "implementation",
		TargetSelectorCandidateRefs: manifestTargets,
		MaxRepeatedWorkStates:       2,
		MaxTargetsPerRound:          1,
		RequireFreshObservation:     true,
		RequireFreshValidation:      true,
		ProtectValidationInputs:     true,
	}
	ctx.Activation.ExecutionContract.ProfileContracts = []rc.RuntimeProfileContract{{
		ID: "work",
		EvidenceRequirements: []rc.RuntimeProfileEvidenceRequirement{{
			ID:                       "*",
			Scope:                    "dodItem",
			RequiredEvidenceKinds:    []string{rc.EvidenceKindValidation},
			AcceptedStepKinds:        []string{rc.RuntimeBlockKindManagedValidationSession},
			ImplementationWorkPolicy: &policy,
		}},
	}}
	item := ctx.DefinitionSeed.CoverageItems[0]
	focus := rc.RuntimeDefinitionFocus{
		ID:                       "focus-work",
		SliceID:                  item.SliceID,
		AssessmentScope:          item.SourceScope,
		AssessmentID:             item.SourceID,
		AssessmentText:           item.TargetText,
		CoverageWorkItemIDs:      []common.CoverageWorkItemID{item.ID},
		EvidenceDeclarationRef:   "definition/dodItem/" + item.SourceID,
		RequiredEvidenceKinds:    []string{rc.EvidenceKindValidation},
		AcceptedStepKinds:        []string{rc.RuntimeBlockKindManagedValidationSession},
		ImplementationWorkPolicy: &policy,
	}

	fileCatalog := r.SemanticManifest.OwnerCatalogs[0].Clone()
	fileCatalog.SelectorRefs = []string{"work-scope"}
	fileCatalog.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	shellCatalog := inputProtectionProviderCatalog()
	shellCatalog.ValidationSurfaces[0].InputTargetRefs = []string{target}
	shellCatalog.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)

	manifestObs := rc.RuntimePrerequisiteObservation{
		PrerequisiteID: "manifest-work",
		Kind:           rc.PrerequisiteKindManifest,
		OwnerModuleID:  rc.RuntimeModuleFile,
		ContentHash:    fileCatalog.ObservedRevision,
		Dependencies: []rc.RuntimeFreshnessDependency{{
			OwnerModuleID: rc.RuntimeModuleFile,
			Domain:        rc.RuntimeResourceWorkspaceTree,
			SubjectRef:    "workspace_deliverable",
			Revision:      fileCatalog.ObservedRevision,
		}},
	}
	manifestObs.ObservationID = rc.StableRuntimePrerequisiteObservationID(manifestObs)
	scopeRequest, err := rc.CompileRuntimeImplementationWorkScopeRequest(
		ctx.WorkspaceID,
		ctx.RunID,
		"authority-work",
		ctx.DefinitionSeed,
		[]rc.RuntimeDefinitionFocus{focus},
		ctx.Activation.ExecutionContract.ProfileContracts,
		item.ID,
		rc.RuntimeWorkspaceManifestBinding{
			Manifest:    rc.WorkspaceManifest{Revision: fileCatalog.ObservedRevision, TargetRefs: manifestTargets},
			Observation: manifestObs,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	selection := rc.RuntimeTargetSelection{
		PrerequisiteID:        scopeRequest.RequestID,
		OwnerModuleID:         policy.OwnerModuleID,
		TargetRole:            "implementation_work",
		SelectorRef:           policy.TargetSelectorRef,
		SelectorOwnerRef:      policy.TargetSelectorOwnerRef,
		SelectorSubjectRef:    policy.TargetSelectorSubjectRef,
		SelectorCandidateRefs: policy.TargetSelectorCandidateRefs,
		Disposition:           rc.RuntimeTargetSelectionScope,
		TargetRefs:            manifestTargets,
		CandidateTargetRefs:   manifestTargets,
		CandidateCount:        len(manifestTargets),
		ObservedRevision:      fileCatalog.ObservedRevision,
	}
	selection.SnapshotID = rc.StableRuntimeTargetSelectionSnapshotID(selection)
	selectionObs := manifestObs
	selectionObs.PrerequisiteID = scopeRequest.RequestID
	selectionObs.Kind = rc.PrerequisiteKindTargetSelection
	selectionObs.ContentHash = selection.SnapshotID
	selectionObs.ObservationID = rc.StableRuntimePrerequisiteObservationID(selectionObs)

	priorScope := rc.RuntimeImplementationWorkScopeObservation{
		Request:     scopeRequest,
		Selection:   selection,
		Observation: selectionObs,
		Content: &rc.RuntimeImplementationWorkContent{
			ProtocolRef:      rc.RuntimeImplementationWorkContentV1,
			ManifestRevision: selection.ObservedRevision,
			Snapshots:        []rc.TargetSnapshot{snap(target, beforeBody), snap(mainTarget, mainBody)},
		},
	}
	priorRound := rc.RuntimeImplementationWorkRound{
		WorkspaceID:             ctx.WorkspaceID,
		RunID:                   ctx.RunID,
		StartupInputHash:        ctx.Definition.StartupInputHash,
		DefinitionSeedHash:      ctx.DefinitionSeed.Hash,
		CoverageWorkItemID:      item.ID,
		PolicyHash:              rc.StableRuntimeImplementationWorkPolicyHash(policy),
		Ordinal:                 1,
		DispatchID:              "dispatch-1",
		CompletedReceiptSetHash: "receipt-set-1",
		ScopeRequest:            scopeRequest,
		ScopeObservation:        &priorScope,
	}
	priorRound.Hash = rc.StableRuntimeImplementationWorkRoundHash(priorRound)
	priorIntent := &rc.RuntimeImplementationIntent{
		DeclarationRef:          focus.EvidenceDeclarationRef,
		ContentHash:             priorScope.Content.Hash(),
		SelectedRequirementRefs: []string{"req-1"},
	}
	priorRound.WorkingBinding = &rc.RuntimeImplementationWorkingBinding{
		IntentBinding: &rc.RuntimeImplementationWorkIntentBinding{
			Source: rc.RuntimeImplementationWorkPurposeChoice{
				CoverageWorkItemID:   item.ID,
				ScopeRequestID:       scopeRequest.RequestID,
				SemanticManifestHash: "prior-manifest-hash",
				LogicalRequestID:     "prior-logical-req",
				DocumentHash:         "prior-doc-hash",
				Purpose:              rc.RuntimeImplementationWorkPurposeEffect,
			},
			Intent: priorIntent,
		},
		Proposals: []rc.RuntimeSemanticProofProposal{{
			CoverageWorkItemID: item.ID,
			Target: rc.RuntimeOperationTargetAuthorization{
				Policy:               rc.RuntimeOperationTargetPolicyExistingOwnerScope,
				OwnerScopeTargetRefs: []string{target},
			},
		}},
	}

	scope := rc.RuntimeImplementationWorkScopeObservation{
		Request:     scopeRequest,
		Selection:   selection,
		Observation: selectionObs,
		Content: &rc.RuntimeImplementationWorkContent{
			ProtocolRef:        rc.RuntimeImplementationWorkContentV1,
			ManifestRevision:   selection.ObservedRevision,
			ExcludedTargetRefs: []string{target},
			Snapshots:          []rc.TargetSnapshot{snap(mainTarget, mainBody)},
			ReviewSnapshots:    []rc.TargetSnapshot{snap(target, afterBody)},
		},
	}
	manifest, err := rc.CompileRuntimeSemanticImplementationPurposeManifest(
		ctx.WorkspaceID,
		ctx.RunID,
		ctx.Definition,
		ctx.DefinitionSeed,
		[]rc.RuntimeDefinitionFocus{focus},
		ctx.Activation.ExecutionContract,
		[]rc.RuntimeOperationAdmissibility{fileCatalog, shellCatalog},
		rc.RuntimeImplementationWorkScopePreview{Request: scopeRequest, Observation: &scope},
		[]rc.RuntimeImplementationWorkRound{priorRound}, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	r.SemanticManifest = manifest
	ctx.PlanStep = rc.RuntimeSemanticPlanStepCoverageOrder
	ctx.BatchID = ""
	ctx.BatchSequence = 0
	ctx.BatchCoverageWorkItemIDs = nil

	beforeHash := rc.RuntimeValidationInputContentHash(beforeBody)
	afterHash := rc.RuntimeValidationInputContentHash(afterBody)
	mainHash := rc.RuntimeValidationInputContentHash(mainBody)
	op := rc.RuntimeOperation{
		ID:         "edit-input-round-1",
		Kind:       rc.StepKindFileEdit,
		TargetRefs: []string{target},
		Parameters: []rc.OperationParameter{
			{Name: "oldText", String: &beforeBody},
			{Name: "newText", String: &afterBody},
		},
	}
	ctx.WorkContext = &rc.RuntimeSemanticWorkContext{
		Content: scope.Content.Clone(),
		PriorRounds: []rc.RuntimeSemanticWorkRound{{
			Ordinal:        1,
			DispatchID:     priorRound.DispatchID,
			ReceiptSetHash: priorRound.CompletedReceiptSetHash,
			Intent:         priorIntent.Clone(),
			Targets: []rc.RuntimeSemanticWorkTarget{{
				OperationID: op.ID,
				TargetRefs:  []string{target},
				ReceiptRef:  "runtime-receipt/exec-round-1",
				ReceiptHash: "receipt-hash-1",
			}},
		}},
	}
	ctx.CoverageProgress, err = rc.BuildRuntimeSemanticCoverageProgress(
		*ctx,
		manifest,
		rc.RuntimeFacts{
			WorkspaceID:        ctx.WorkspaceID,
			RunID:              ctx.RunID,
			DefinitionRevision: ctx.Definition.Revision,
			DefinitionSeed:     ctx.DefinitionSeed,
			EvidenceRevision:   "evidence-1",
			Coverage:           rc.InitialRuntimeCoverageFacts(ctx.DefinitionSeed.CoverageItems),
		},
		1,
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx.ExecutionHistory, err = rc.BuildRuntimeSemanticExecutionHistory(*ctx, manifest, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	budget, err := rc.BuildRuntimeExecutionBudgetView(ctx.WorkspaceID, ctx.RunID, 1, rc.RuntimeExecutionBudgetLedger{Policy: rc.DefaultRuntimeExecutionBudgetPolicy()}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx.ExecutionBudget, err = rc.BuildRuntimeSemanticExecutionBudget(*ctx, manifest, budget, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.StablePrefixHash = rc.StableRuntimeCandidatePrefixHashWithExecutionContract(ctx.Definition, ctx.Activation.ExecutionContract)
	if r.RequestIdentity.LogicalRequestID == "" {
		r.RequestIdentity.LogicalRequestID = "frozen-logical"
	}
	expectedDoc := rc.RuntimeExpectedDocumentContract{
		SchemaVersion:           rc.RuntimeExpectedDocumentSchemaCurrent,
		DocumentKind:            r.DocumentKind,
		PlanStep:                ctx.PlanStep,
		SemanticContextEncoding: rc.RuntimeSemanticContextEncoding,
		ManifestHash:            manifest.Hash,
		DefinitionSeedHash:      manifest.DefinitionSeedHash,
		LogicalRequestID:        r.RequestIdentity.LogicalRequestID,
		StablePrefixHash:        r.StablePrefixHash,
		MaxOutputTokens:         ctx.ProviderCeiling.EffectiveMaxOutputTokens,
		MaxRecoveryAttempts:     1,
	}
	expectedDoc.Hash = rc.StableRuntimeExpectedDocumentHash(expectedDoc)
	r.ExpectedDocument = &expectedDoc

	preimage := rc.RuntimeValidationInputReviewFile{TargetRef: target, ContentHash: beforeHash, Content: beforeBody}
	ctx.ChangeReview = &rc.RuntimeChangeReviewContext{
		WorkspaceID:        ctx.WorkspaceID,
		RunID:              ctx.RunID,
		DefinitionRevision: ctx.Definition.Revision,
		Current: []rc.RuntimeValidationInputReviewFile{
			{TargetRef: mainTarget, ContentHash: mainHash, Content: mainBody},
			{TargetRef: target, ContentHash: afterHash, Content: afterBody},
		},
		Changes: []rc.RuntimeChangeReviewOperation{{
			Operation:     op,
			OperationHash: rc.StableRuntimeOperationHash(op),
			ExecutionKey:  "exec-round-1",
			Fence:         1,
			DispatchID:    priorRound.DispatchID,
			OperationID:   op.ID,
			OwnerModuleID: rc.RuntimeModuleFile,
			ReceiptRef:    "runtime-receipt/exec-round-1",
			ReceiptHash:   "receipt-hash-1",
			TargetRef:     target,
			BeforeHash:    beforeHash,
			AfterHash:     afterHash,
			Baseline:      &preimage,
		}},
	}

	p, err := runtimeProviderRequest(r)
	if err != nil {
		t.Fatalf("runtimeProviderRequest with ReviewSnapshots: %v", err)
	}
	if !strings.Contains(p.PromptContext.Sections[4].Content, `"reviewSnapshots":`) || !strings.Contains(p.PromptContext.Sections[4].Content, `"reviewSnapshotObservations":`) {
		t.Fatalf("C3 missing reviewSnapshots/reviewSnapshotObservations: %s", p.PromptContext.Sections[4].Content)
	}
	var tail runtimeSemanticTailProjection
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[5].Content), &tail); err != nil {
		t.Fatal(err)
	}
	foundReviewRef := false
	for _, ref := range tail.ChangeReviewFileRefs {
		if strings.HasPrefix(ref.Source, "C3.runtime-shared-files.sharedFiles[") && strings.HasSuffix(ref.Source, "].content") && tail.ChangeReview.Current[ref.Current].TargetRef == target {
			foundReviewRef = true
		}
	}
	if !foundReviewRef {
		t.Fatalf("C4 ChangeReviewFileRefs = %+v, want ref to C3.runtime-shared-files.sharedFiles[*].content for %s", tail.ChangeReviewFileRefs, target)
	}
	if err := validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, 0, nil, nil, p.ContextBudget, p.PromptContext); err != nil {
		t.Fatalf("validateRuntimeSemanticContextIntegrity rejected ReviewSnapshots ChangeReview: %v", err)
	}
	frozen, ref, err := freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	r.FrozenInput, r.FrozenInputRef = frozen, ref
	original, _ := json.Marshal(sectionMessages(p, false))
	replay, err := runtimeProviderRequestForSubmission(r)
	if err != nil {
		t.Fatal(err)
	}
	actual, _ := json.Marshal(sectionMessages(replay, false))
	if !bytes.Equal(original, actual) {
		t.Fatal("freeze/replay altered frozen ReviewSnapshots ChangeReview provider messages")
	}
}

func TestMultiRoundLargeFileCompactsPreviousRoundBeforeAndBaselineWithExactSegments(t *testing.T) {
	r := runtimeSemanticProviderTestRequest(t)
	ctx := &r.SemanticContext
	ceiling := *ctx.ProviderCeiling
	ceiling.ContextWindowTokens = 200000
	ceiling.MaxInputTokens = 190000
	ceiling.MaxBytes = 512 * 1024
	ctx.ProviderCeiling = &ceiling
	target := "checks/input_test.go"
	mainTarget := "main.go"
	manifestTargets := []string{target, mainTarget}

	// Build a large (~65 KB) Go test file and derive round-0 baseline, round-1 before, and current round-2 bodies
	// differing only in localized hunks (mimicking Round 4 coverage_order on input_test.go).
	var baseLines []string
	for i := 0; i < 900; i++ {
		baseLines = append(baseLines, strings.ReplaceAll("func TestRow_IDX(t *testing.T) { if \"中文行数_IDX\" == \"\" { t.Fatal(\"empty\") } }", "IDX", strings.Repeat("0", 3)+string(rune('a'+i%26))))
	}
	round0Body := strings.Join(baseLines, "\r\n") + "\r\n"
	round1Lines := append([]string(nil), baseLines...)
	round1Lines[120] = "// round-1 edit added\r\n" + round1Lines[120]
	round1Body := strings.Join(round1Lines, "\r\n") + "\r\n"
	round2Lines := append([]string(nil), round1Lines...)
	round2Lines[680] = "// round-2 edit added\r\n" + round2Lines[680]
	currentBody := strings.Join(round2Lines, "\r\n") + "\r\n"
	mainBody := "package main\n"

	snap := func(ref, body string) rc.TargetSnapshot {
		return rc.TargetSnapshot{
			TargetRef:    ref,
			Content:      body,
			ContentHash:  rc.RuntimeValidationInputContentHash(body),
			ContentState: rc.SnapshotContentStateComplete,
			Size:         int64(len(body)),
		}
	}

	policy := rc.RuntimeImplementationWorkPolicy{
		ProtocolRef:                 rc.RuntimeImplementationWorkProtocolV1,
		OwnerModuleID:               rc.RuntimeModuleFile,
		AllowedOperations:           []rc.RuntimeOperationVariantRef{{Kind: rc.StepKindFileWrite}},
		AllowedTargetPolicies:       []rc.RuntimeOperationTargetPolicy{rc.RuntimeOperationTargetPolicyExistingOwnerScope},
		TargetSelectorRef:           "work-scope",
		TargetSelectorOwnerRef:      "profile/work",
		TargetSelectorSubjectRef:    "implementation",
		TargetSelectorCandidateRefs: manifestTargets,
		MaxRepeatedWorkStates:       3,
		MaxTargetsPerRound:          1,
		RequireFreshObservation:     true,
		RequireFreshValidation:      true,
		ProtectValidationInputs:     true,
	}
	ctx.Activation.ExecutionContract.ProfileContracts = []rc.RuntimeProfileContract{{
		ID: "work",
		EvidenceRequirements: []rc.RuntimeProfileEvidenceRequirement{{
			ID:                       "*",
			Scope:                    "dodItem",
			RequiredEvidenceKinds:    []string{rc.EvidenceKindValidation},
			AcceptedStepKinds:        []string{rc.RuntimeBlockKindManagedValidationSession},
			ImplementationWorkPolicy: &policy,
		}},
	}}
	item := ctx.DefinitionSeed.CoverageItems[0]
	focus := rc.RuntimeDefinitionFocus{
		ID:                       "focus-work",
		SliceID:                  item.SliceID,
		AssessmentScope:          item.SourceScope,
		AssessmentID:             item.SourceID,
		AssessmentText:           item.TargetText,
		CoverageWorkItemIDs:      []common.CoverageWorkItemID{item.ID},
		EvidenceDeclarationRef:   "definition/dodItem/" + item.SourceID,
		RequiredEvidenceKinds:    []string{rc.EvidenceKindValidation},
		AcceptedStepKinds:        []string{rc.RuntimeBlockKindManagedValidationSession},
		ImplementationWorkPolicy: &policy,
	}

	fileCatalog := r.SemanticManifest.OwnerCatalogs[0].Clone()
	fileCatalog.SelectorRefs = []string{"work-scope"}
	fileCatalog.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(fileCatalog)
	shellCatalog := inputProtectionProviderCatalog()
	shellCatalog.ValidationSurfaces[0].InputTargetOwnerModuleID = ""
	shellCatalog.ValidationSurfaces[0].InputTargetRefs = nil
	shellCatalog.SnapshotID = rc.StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)

	manifestObs := rc.RuntimePrerequisiteObservation{
		PrerequisiteID: "manifest-work",
		Kind:           rc.PrerequisiteKindManifest,
		OwnerModuleID:  rc.RuntimeModuleFile,
		ContentHash:    fileCatalog.ObservedRevision,
		Dependencies: []rc.RuntimeFreshnessDependency{{
			OwnerModuleID: rc.RuntimeModuleFile,
			Domain:        rc.RuntimeResourceWorkspaceTree,
			SubjectRef:    "workspace_deliverable",
			Revision:      fileCatalog.ObservedRevision,
		}},
	}
	manifestObs.ObservationID = rc.StableRuntimePrerequisiteObservationID(manifestObs)
	scopeRequest, err := rc.CompileRuntimeImplementationWorkScopeRequest(
		ctx.WorkspaceID, ctx.RunID, "authority-work", ctx.DefinitionSeed,
		[]rc.RuntimeDefinitionFocus{focus}, ctx.Activation.ExecutionContract.ProfileContracts, item.ID,
		rc.RuntimeWorkspaceManifestBinding{Manifest: rc.WorkspaceManifest{Revision: fileCatalog.ObservedRevision, TargetRefs: manifestTargets}, Observation: manifestObs},
	)
	if err != nil {
		t.Fatal(err)
	}
	selection := rc.RuntimeTargetSelection{
		PrerequisiteID: scopeRequest.RequestID, OwnerModuleID: policy.OwnerModuleID, TargetRole: "implementation_work",
		SelectorRef: policy.TargetSelectorRef, SelectorOwnerRef: policy.TargetSelectorOwnerRef, SelectorSubjectRef: policy.TargetSelectorSubjectRef,
		SelectorCandidateRefs: policy.TargetSelectorCandidateRefs, Disposition: rc.RuntimeTargetSelectionScope,
		TargetRefs: manifestTargets, CandidateTargetRefs: manifestTargets, CandidateCount: len(manifestTargets), ObservedRevision: fileCatalog.ObservedRevision,
	}
	selection.SnapshotID = rc.StableRuntimeTargetSelectionSnapshotID(selection)
	selectionObs := manifestObs
	selectionObs.PrerequisiteID = scopeRequest.RequestID
	selectionObs.Kind = rc.PrerequisiteKindTargetSelection
	selectionObs.ContentHash = selection.SnapshotID
	selectionObs.ObservationID = rc.StableRuntimePrerequisiteObservationID(selectionObs)

	priorScope1 := rc.RuntimeImplementationWorkScopeObservation{
		Request: scopeRequest, Selection: selection, Observation: selectionObs,
		Content: &rc.RuntimeImplementationWorkContent{
			ProtocolRef: rc.RuntimeImplementationWorkContentV1, ManifestRevision: selection.ObservedRevision,
			Snapshots: []rc.TargetSnapshot{snap(target, round0Body), snap(mainTarget, mainBody)},
		},
	}
	priorRound1 := rc.RuntimeImplementationWorkRound{
		WorkspaceID: ctx.WorkspaceID, RunID: ctx.RunID, StartupInputHash: ctx.Definition.StartupInputHash, DefinitionSeedHash: ctx.DefinitionSeed.Hash,
		CoverageWorkItemID: item.ID, PolicyHash: rc.StableRuntimeImplementationWorkPolicyHash(policy), Ordinal: 1,
		DispatchID: "dispatch-1", CompletedReceiptSetHash: "receipt-set-1", ScopeRequest: scopeRequest, ScopeObservation: &priorScope1,
	}
	priorRound1.Hash = rc.StableRuntimeImplementationWorkRoundHash(priorRound1)
	priorIntent1 := &rc.RuntimeImplementationIntent{DeclarationRef: focus.EvidenceDeclarationRef, ContentHash: priorScope1.Content.Hash(), SelectedRequirementRefs: []string{"req-1"}}
	priorRound1.WorkingBinding = &rc.RuntimeImplementationWorkingBinding{
		IntentBinding: &rc.RuntimeImplementationWorkIntentBinding{
			Source: rc.RuntimeImplementationWorkPurposeChoice{CoverageWorkItemID: item.ID, ScopeRequestID: scopeRequest.RequestID, SemanticManifestHash: "prior-manifest-hash-1", LogicalRequestID: "prior-logical-req-1", DocumentHash: "prior-doc-hash-1", Purpose: rc.RuntimeImplementationWorkPurposeEffect},
			Intent: priorIntent1,
		},
		Proposals: []rc.RuntimeSemanticProofProposal{{CoverageWorkItemID: item.ID, Target: rc.RuntimeOperationTargetAuthorization{Policy: rc.RuntimeOperationTargetPolicyExistingOwnerScope, OwnerScopeTargetRefs: []string{target}}}},
	}

	priorScope := rc.RuntimeImplementationWorkScopeObservation{
		Request: scopeRequest, Selection: selection, Observation: selectionObs,
		Content: &rc.RuntimeImplementationWorkContent{
			ProtocolRef: rc.RuntimeImplementationWorkContentV1, ManifestRevision: selection.ObservedRevision,
			Snapshots: []rc.TargetSnapshot{snap(target, round1Body), snap(mainTarget, mainBody)},
		},
	}
	priorRound := rc.RuntimeImplementationWorkRound{
		WorkspaceID: ctx.WorkspaceID, RunID: ctx.RunID, StartupInputHash: ctx.Definition.StartupInputHash, DefinitionSeedHash: ctx.DefinitionSeed.Hash,
		CoverageWorkItemID: item.ID, PolicyHash: rc.StableRuntimeImplementationWorkPolicyHash(policy), Ordinal: 2,
		PrecedingReceiptSetHash: priorRound1.CompletedReceiptSetHash,
		DispatchID:              "dispatch-2", CompletedReceiptSetHash: "receipt-set-2", ScopeRequest: scopeRequest, ScopeObservation: &priorScope,
	}
	priorRound.Hash = rc.StableRuntimeImplementationWorkRoundHash(priorRound)
	priorIntent := &rc.RuntimeImplementationIntent{DeclarationRef: focus.EvidenceDeclarationRef, ContentHash: priorScope.Content.Hash(), SelectedRequirementRefs: []string{"req-1"}}
	priorRound.WorkingBinding = &rc.RuntimeImplementationWorkingBinding{
		IntentBinding: &rc.RuntimeImplementationWorkIntentBinding{
			Source: rc.RuntimeImplementationWorkPurposeChoice{CoverageWorkItemID: item.ID, ScopeRequestID: scopeRequest.RequestID, SemanticManifestHash: "prior-manifest-hash", LogicalRequestID: "prior-logical-req", DocumentHash: "prior-doc-hash", Purpose: rc.RuntimeImplementationWorkPurposeEffect},
			Intent: priorIntent,
		},
		Proposals: []rc.RuntimeSemanticProofProposal{{CoverageWorkItemID: item.ID, Target: rc.RuntimeOperationTargetAuthorization{Policy: rc.RuntimeOperationTargetPolicyExistingOwnerScope, OwnerScopeTargetRefs: []string{target}}}},
	}

	currentScope := rc.RuntimeImplementationWorkScopeObservation{
		Request: scopeRequest, Selection: selection, Observation: selectionObs,
		Content: &rc.RuntimeImplementationWorkContent{
			ProtocolRef: rc.RuntimeImplementationWorkContentV1, ManifestRevision: selection.ObservedRevision,
			Snapshots: []rc.TargetSnapshot{snap(target, currentBody), snap(mainTarget, mainBody)},
		},
	}
	manifest, err := rc.CompileRuntimeSemanticImplementationPurposeManifest(
		ctx.WorkspaceID, ctx.RunID, ctx.Definition, ctx.DefinitionSeed, []rc.RuntimeDefinitionFocus{focus}, ctx.Activation.ExecutionContract,
		[]rc.RuntimeOperationAdmissibility{fileCatalog, shellCatalog}, rc.RuntimeImplementationWorkScopePreview{Request: scopeRequest, Observation: &currentScope}, []rc.RuntimeImplementationWorkRound{priorRound1, priorRound}, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	r.SemanticManifest = manifest
	ctx.PlanStep = rc.RuntimeSemanticPlanStepCoverageOrder
	ctx.BatchID = ""
	ctx.BatchSequence = 0
	ctx.BatchCoverageWorkItemIDs = nil

	old1, new1 := round0Body[0:174], round1Body[0:174]
	old2, new2 := round1Body[870:1044], currentBody[870:1044]
	op1 := rc.RuntimeOperation{ID: "edit-1", Kind: rc.StepKindFileEdit, TargetRefs: []string{target}, Parameters: []rc.OperationParameter{{Name: "oldText", String: &old1}, {Name: "newText", String: &new1}}}
	op2 := rc.RuntimeOperation{ID: "edit-2", Kind: rc.StepKindFileEdit, TargetRefs: []string{target}, Parameters: []rc.OperationParameter{{Name: "oldText", String: &old2}, {Name: "newText", String: &new2}}}
	ctx.WorkContext = &rc.RuntimeSemanticWorkContext{
		Content: currentScope.Content.Clone(),
		PriorRounds: []rc.RuntimeSemanticWorkRound{
			{
				Ordinal: 1, DispatchID: priorRound1.DispatchID, ReceiptSetHash: priorRound1.CompletedReceiptSetHash, Intent: priorIntent1.Clone(),
				Targets: []rc.RuntimeSemanticWorkTarget{{OperationID: op1.ID, TargetRefs: []string{target}, ReceiptRef: "runtime-receipt/exec-1", ReceiptHash: "receipt-1"}},
			},
			{
				Ordinal: 2, DispatchID: priorRound.DispatchID, ReceiptSetHash: priorRound.CompletedReceiptSetHash, Intent: priorIntent.Clone(),
				Targets: []rc.RuntimeSemanticWorkTarget{{OperationID: op2.ID, TargetRefs: []string{target}, ReceiptRef: "runtime-receipt/exec-2", ReceiptHash: "receipt-2"}},
			},
		},
	}
	ctx.CoverageProgress, err = rc.BuildRuntimeSemanticCoverageProgress(*ctx, manifest, rc.RuntimeFacts{WorkspaceID: ctx.WorkspaceID, RunID: ctx.RunID, DefinitionRevision: ctx.Definition.Revision, DefinitionSeed: ctx.DefinitionSeed, EvidenceRevision: "evidence-1", Coverage: rc.InitialRuntimeCoverageFacts(ctx.DefinitionSeed.CoverageItems)}, 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx.ExecutionHistory, err = rc.BuildRuntimeSemanticExecutionHistory(*ctx, manifest, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	budget, err := rc.BuildRuntimeExecutionBudgetView(ctx.WorkspaceID, ctx.RunID, 1, rc.RuntimeExecutionBudgetLedger{Policy: rc.DefaultRuntimeExecutionBudgetPolicy()}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx.ExecutionBudget, err = rc.BuildRuntimeSemanticExecutionBudget(*ctx, manifest, budget, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.StablePrefixHash = rc.StableRuntimeCandidatePrefixHashWithExecutionContract(ctx.Definition, ctx.Activation.ExecutionContract)
	r.RequestIdentity.LogicalRequestID = "logical-multi-round"
	expectedDoc := rc.RuntimeExpectedDocumentContract{
		SchemaVersion: rc.RuntimeExpectedDocumentSchemaCurrent, DocumentKind: r.DocumentKind, PlanStep: ctx.PlanStep,
		SemanticContextEncoding: rc.RuntimeSemanticContextEncoding, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		LogicalRequestID: r.RequestIdentity.LogicalRequestID, StablePrefixHash: r.StablePrefixHash,
		MaxOutputTokens: ctx.ProviderCeiling.EffectiveMaxOutputTokens, MaxRecoveryAttempts: 1,
	}
	expectedDoc.Hash = rc.StableRuntimeExpectedDocumentHash(expectedDoc)
	r.ExpectedDocument = &expectedDoc

	round0Hash := rc.RuntimeValidationInputContentHash(round0Body)
	round1Hash := rc.RuntimeValidationInputContentHash(round1Body)
	currentHash := rc.RuntimeValidationInputContentHash(currentBody)
	mainHash := rc.RuntimeValidationInputContentHash(mainBody)
	preimage := rc.RuntimeValidationInputReviewFile{TargetRef: target, ContentHash: round0Hash, Content: round0Body}
	ctx.ChangeReview = &rc.RuntimeChangeReviewContext{
		WorkspaceID: ctx.WorkspaceID, RunID: ctx.RunID, DefinitionRevision: ctx.Definition.Revision,
		Current: []rc.RuntimeValidationInputReviewFile{
			{TargetRef: target, ContentHash: currentHash, Content: currentBody},
			{TargetRef: mainTarget, ContentHash: mainHash, Content: mainBody},
		},
		Changes: []rc.RuntimeChangeReviewOperation{
			{Operation: op1, OperationHash: rc.StableRuntimeOperationHash(op1), ExecutionKey: "exec-1", Fence: 1, DispatchID: "d1", OperationID: op1.ID, OwnerModuleID: rc.RuntimeModuleFile, ReceiptRef: "runtime-receipt/exec-1", ReceiptHash: "receipt-1", TargetRef: target, BeforeHash: round0Hash, AfterHash: round1Hash, Baseline: &preimage},
			{Operation: op2, OperationHash: rc.StableRuntimeOperationHash(op2), ExecutionKey: "exec-2", Fence: 2, DispatchID: "d2", OperationID: op2.ID, OwnerModuleID: rc.RuntimeModuleFile, ReceiptRef: "runtime-receipt/exec-2", ReceiptHash: "receipt-2", TargetRef: target, BeforeHash: round1Hash, AfterHash: currentHash},
		},
	}

	p, err := runtimeProviderRequest(r)
	if err != nil {
		t.Fatalf("runtimeProviderRequest: %v", err)
	}
	// Verify C3 previousRound.before was compacted with segments without adding a duplicate copy to sharedFiles.
	var c3Shared runtimeSemanticSharedFilesWire
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[3].Content), &c3Shared); err != nil {
		t.Fatal(err)
	}
	if len(c3Shared.SharedFiles) != 2 {
		t.Fatalf("expected 2 unique sharedFiles (no duplicate previousRound.before copy), got %d", len(c3Shared.SharedFiles))
	}
	var c3Wire runtimeSemanticAuthoritySectionWire
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[4].Content), &c3Wire); err != nil {
		t.Fatal(err)
	}
	foundPrevSegRef := false
	for _, ref := range c3Wire.SharedFileRefs {
		if ref.Scope == semanticSharedFileScopePreviousRoundBefore && len(ref.Segments) > 0 {
			foundPrevSegRef = true
		}
	}
	if !foundPrevSegRef {
		t.Fatalf("expected previous_round_before segmented ref in C3 SharedFileRefs: %+v", c3Wire.SharedFileRefs)
	}
	if prev := c3Wire.Manifest.ImplementationPurpose.PreviousRound; prev == nil || prev.Before[0].Content != "" {
		t.Fatalf("expected C3 previousRound.before inline content cleared")
	}

	// Verify C4 changeReview.changes[0].baseline was compacted with segments and metrics show expansion.
	var c4Tail runtimeSemanticTailProjection
	if err := json.Unmarshal([]byte(p.PromptContext.Sections[5].Content), &c4Tail); err != nil {
		t.Fatal(err)
	}
	if len(c4Tail.ChangeReviewBaselineRefs) != 1 || len(c4Tail.ChangeReviewBaselineRefs[0].Segments) == 0 {
		t.Fatalf("expected segmented ChangeReviewBaselineRefs in C4, got %+v", c4Tail.ChangeReviewBaselineRefs)
	}
	if c4Tail.ChangeReview.Changes[0].Baseline.Content != "" {
		t.Fatalf("expected C4 baseline inline content cleared")
	}

	c3Metrics := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[4], p.PromptContext)
	c4Metrics := runtimeProviderContextSectionMetrics(p.PromptContext.Sections[5], p.PromptContext)
	if c3Metrics.ExpandedBytes <= c3Metrics.BodyBytes+len(round1Body)/2 {
		t.Fatalf("C3 metrics did not reflect massive segment savings: %+v", c3Metrics)
	}
	if c4Metrics.ExpandedBytes <= c4Metrics.BodyBytes+len(round0Body)/2 {
		t.Fatalf("C4 metrics did not reflect massive segment savings: %+v", c4Metrics)
	}

	// Verify full integrity gate accepts exact lossless reconstruction.
	if err := validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, 0, nil, nil, p.ContextBudget, p.PromptContext); err != nil {
		t.Fatalf("integrity rejected lossless segment reconstruction: %v", err)
	}

	// Verify C3.previous_round_before and C4.changeReviewBaselineRefs reject tampered segment / hash.
	t.Run("reject_tampered_c3_segment", func(t *testing.T) {
		badPrompt := *p.PromptContext
		badPrompt.Sections = append([]llmmodels.PromptSection(nil), p.PromptContext.Sections...)
		var w runtimeSemanticAuthoritySectionWire
		_ = json.Unmarshal([]byte(badPrompt.Sections[4].Content), &w)
		for i := range w.SharedFileRefs {
			if w.SharedFileRefs[i].Scope == semanticSharedFileScopePreviousRoundBefore && len(w.SharedFileRefs[i].Segments) > 0 {
				w.SharedFileRefs[i].Segments[0].End--
			}
		}
		badBytes, _ := json.Marshal(w)
		badPrompt.Sections[4].Content = string(badBytes)
		if validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, 0, nil, nil, p.ContextBudget, &badPrompt) == nil {
			t.Fatal("tampered C3 previous_round_before segment bypassed integrity gate")
		}
	})
	t.Run("reject_tampered_c4_baseline_segment", func(t *testing.T) {
		badPrompt := *p.PromptContext
		badPrompt.Sections = append([]llmmodels.PromptSection(nil), p.PromptContext.Sections...)
		var tail runtimeSemanticTailProjection
		_ = json.Unmarshal([]byte(badPrompt.Sections[5].Content), &tail)
		tail.ChangeReviewBaselineRefs[0].Segments[0].End--
		badBytes, _ := json.Marshal(tail)
		badPrompt.Sections[5].Content = string(badBytes)
		if validateRuntimeSemanticContextIntegrity(r.SemanticContext, r.SemanticManifest, 0, nil, nil, p.ContextBudget, &badPrompt) == nil {
			t.Fatal("tampered C4 changeReviewBaselineRefs segment bypassed integrity gate")
		}
	})
}

func TestNeedAssessmentChangeReviewBaselineCompactsViaSegments(t *testing.T) {
	lines := make([]string, 300)
	for i := range lines {
		lines[i] = strings.ReplaceAll("line ITEM body with deterministic utf8 中文 content", "ITEM", strings.Repeat("x", 4)+string(rune('a'+i%26)))
	}
	currentBody := strings.Join(lines, "\n") + "\n"
	baseLines := append([]string(nil), lines...)
	baseLines[100] = "original before line 100"
	baselineBody := strings.Join(baseLines, "\n") + "\n"

	opOld, opNew := "original", "changed"
	op := rc.RuntimeOperation{
		ID: "op-edit", Kind: rc.StepKindFileEdit, TargetRefs: []string{"big.go"},
		Parameters: []rc.OperationParameter{{Name: "oldText", String: &opOld}, {Name: "newText", String: &opNew}},
	}
	baseHash := rc.RuntimeValidationInputContentHash(baselineBody)
	curHash := rc.RuntimeValidationInputContentHash(currentBody)
	c := &rc.RuntimeChangeReviewContext{
		WorkspaceID: "ws", RunID: "run", DefinitionRevision: "def-1",
		Current: []rc.RuntimeValidationInputReviewFile{{TargetRef: "big.go", ContentHash: curHash, Content: currentBody}},
		Changes: []rc.RuntimeChangeReviewOperation{{
			Operation: op, OperationHash: rc.StableRuntimeOperationHash(op), ExecutionKey: "exec-1", Fence: 1,
			DispatchID: "d1", OperationID: op.ID, OwnerModuleID: rc.RuntimeModuleFile, ReceiptRef: "runtime-receipt/exec-1",
			ReceiptHash: "r1", TargetRef: "big.go", BeforeHash: baseHash, AfterHash: curHash,
			Baseline: &rc.RuntimeValidationInputReviewFile{TargetRef: "big.go", ContentHash: baseHash, Content: baselineBody},
		}},
	}
	wire := compactCandidateAuthorityChangeReview(c)
	finalizeCandidateAuthorityChangeReview(wire, nil)
	if len(wire.BaselineRefs) != 1 || len(wire.BaselineRefs[0].Segments) == 0 || wire.Changes[0].Baseline.Content != "" {
		t.Fatalf("expected need_assessment baseline segmented ref, got %+v", wire)
	}
	expanded, err := expandCandidateAuthorityChangeReview(wire, nil)
	if err != nil || !reflect.DeepEqual(expanded, c) {
		t.Fatalf("need_assessment baseline segment roundtrip failed: err=%v equal=%v", err, reflect.DeepEqual(expanded, c))
	}
}
