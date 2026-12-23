package workorchruntimecontract

import (
	"slices"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func deterministicAssessmentFixture(t *testing.T) (
	RuntimeLineageAssertionSources,
	RuntimeDecision,
	RuntimeCandidateContractManifest,
	RuntimeAssessmentAuthorityInput,
) {
	t.Helper()
	sources := historicalAcceptanceProofFixture(t)
	focus := sources.Facts.Focus.Normalized()
	binding := focus.CoverageEvidenceBindings[0]
	priorRef := RuntimeCWIBindingRef{
		BindingID:            binding.ID + "-prior",
		BindingHash:          binding.Hash + "-prior",
		FocusID:              focus.ID,
		SemanticManifestHash: sources.Semantic.Manifest.Hash,
	}
	reopenTrigger := "obs-stale-regression-1"
	for i := range sources.Facts.Coverage {
		row := &sources.Facts.Coverage[i]
		if row.ID != "current" {
			continue
		}
		currRef := RuntimeCWIBindingRefForCoverageBinding(binding, sources.Semantic.Manifest.Hash)
		row.State = RuntimeCoverageItemStateOpen
		row.CWIConvergenceState = RuntimeCWIConvergenceStateBound
		row.LastAssessmentID = ""
		row.EvidenceRefs = nil
		row.BindingLineage = []RuntimeCWIBindingRef{priorRef, currRef}
		row.ReopenLineage = []RuntimeCWIReopenLineage{{
			PreviousBindingRef: priorRef,
			TriggerRef:         reopenTrigger,
			Reason:             "owner dependency observation no longer matches original evidence applicability",
		}}
		row.ReopenedByEvidenceRefs = []string{reopenTrigger}
	}

	cutoff := sources.Facts.Evidence.Accepted[1].Revision
	if EvidenceRevisionAfter(sources.Facts.EvidenceRevision, cutoff) {
		cutoff = sources.Facts.EvidenceRevision
	} else {
		sources.Facts.EvidenceRevision = cutoff
	}

	source, err := RuntimeAssessmentSourceProjection(sources.Facts, focus.ID, focus.CoverageWorkItemIDs)
	if err != nil {
		t.Fatal(err)
	}
	authorityFocus := focus.Normalized()
	authorityFocus.SliceID = source.SliceID
	authorityFocus.AssessmentScope = source.AssessmentScope
	authorityFocus.AssessmentID = source.AssessmentID
	authorityFocus.AssessmentText = source.AssessmentText

	catalogIdentities := RuntimeOperationAdmissibilityCatalogIdentities(sources.Facts.Resources.OperationAdmissibilities)
	identity := RuntimeEquivalentAuthorityInputIdentity{
		DefinitionRevision:           sources.Facts.DefinitionRevision,
		FocusHash:                    StableRuntimeAuthorityFocusHash(authorityFocus),
		EvidenceRevision:             cutoff,
		CapabilityStateHash:          "capabilities-det-assess",
		CatalogRevisionHash:          StableRuntimeOperationAdmissibilityCatalogIdentityHash(catalogIdentities),
		ApplicabilityObservationHash: StableRuntimeEvidenceApplicabilitySemanticHash(sources.Facts.EvidenceApplicabilityDependencyPool, sources.Facts.EvidenceApplicabilityObservations),
	}
	authorityID := StableRuntimeEquivalentAuthorityInputID(identity)
	reqOutput := RequiredOutputContract{
		CoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), focus.CoverageWorkItemIDs...),
	}.Normalized()
	decision := RuntimeDecision{
		State:          ConvergenceStateNeedAssessment,
		Focus:          focus,
		RequiredOutput: reqOutput,
		AuthoritySnapshot: AuthoritySnapshot{
			WorkspaceID:        sources.Facts.WorkspaceID,
			RunID:              sources.Facts.RunID,
			State:              ConvergenceStateNeedAssessment,
			FocusID:            focus.ID,
			RequiredOutputHash: StableRequiredOutputHash(reqOutput),
			AuthorityInput:     identity,
			AuthorityInputID:   authorityID,
			DefinitionRevision: sources.Facts.DefinitionRevision,
			EvidenceRevision:   cutoff,
		},
	}
	decision.AuthoritySnapshot.ID = StableAuthoritySnapshotIDForTransaction(
		sources.Facts.WorkspaceID, sources.Facts.RunID, decision.AuthorityTransaction(),
	)
	authorityInput := RuntimeAssessmentAuthorityInput{
		AuthorityInput:                         identity,
		Purpose:                                RuntimeAssessmentPurposeDefinitionProof,
		SourceSliceID:                          source.SliceID,
		SourceScope:                            source.AssessmentScope,
		SourceID:                               source.AssessmentID,
		SourceText:                             source.AssessmentText,
		Focus:                                  authorityFocus,
		CatalogIdentities:                      catalogIdentities,
		OperationAdmissibilities:               RuntimeAssessmentRequiredOperationAdmissibilities(sources.Facts.Resources.OperationAdmissibilities, authorityFocus.RequiredOwnerFacts),
		ApplicabilityObservationCount:          len(sources.Facts.EvidenceApplicabilityObservations),
		ApplicabilityObservationPrefixHash:     StableRuntimeEvidenceApplicabilityPrefixHash(sources.Facts.EvidenceApplicabilityDependencyPool, sources.Facts.EvidenceApplicabilityObservations),
		ApplicabilityReconciliationRequestHash: sources.Reconciliation.RequestHash,
		ApplicabilityResourceMutationEvidenceRevision: sources.Facts.ResourceMutationEvidenceRevision,
	}.Normalized()

	manifest, err := BuildRuntimeCandidateContractManifest(decision, RuntimeCandidateManifestOwnerFacts{
		AssessmentPurpose:             RuntimeAssessmentPurposeDefinitionProof,
		AssessmentPurposeManifestHash: sources.Semantic.Manifest.Hash,
	})
	if err != nil {
		t.Fatal(err)
	}
	return sources, decision, manifest, authorityInput
}

func TestCompileRuntimeDeterministicAssessmentCandidatePositiveAndCarryover(t *testing.T) {
	sources, decision, manifest, authorityInput := deterministicAssessmentFixture(t)

	candidate, compiled, ok := CompileRuntimeDeterministicAssessmentCandidate(
		sources.Facts, decision, manifest, authorityInput, sources.Completed, sources.ProofLineage, sources,
	)
	if !ok || compiled == nil {
		t.Fatalf("expected deterministic assessment compilation to succeed, ok=%t compiled=%+v", ok, compiled)
	}
	if compiled.Rule != RuntimeDeterministicAssessmentRuleOwnerProofSatisfied ||
		compiled.ManifestHash != manifest.Hash ||
		compiled.CoverageWorkItemID != "current" ||
		compiled.FocusID != decision.Focus.ID ||
		compiled.ReopenTriggerRef != "obs-stale-regression-1" ||
		compiled.PriorSettlementRef != "original-assessment" ||
		len(compiled.AcceptedEvidenceIDs) == 0 {
		t.Fatalf("unexpected compiled assessment metadata: %+v", compiled)
	}
	if candidate.Assessment == nil || candidate.Assessment.Disposition != AssessmentDispositionSatisfied ||
		!slices.Contains(candidate.Assessment.CoverageWorkItemIDs, common.CoverageWorkItemID("current")) {
		t.Fatalf("unexpected compiled assessment candidate: %+v", candidate)
	}
	if err := compiled.Validate(); err != nil {
		t.Fatalf("compiled assessment Validate(): %v", err)
	}
	if err := ValidateRuntimeCandidateAgainstManifest(manifest, candidate); err != nil {
		t.Fatalf("compiled assessment rejected by manifest validator: %v", err)
	}
	if err := candidate.ValidateWithActivation(decision, RuntimeActivationForFacts(sources.Facts)); err != nil {
		t.Fatalf("compiled assessment rejected by activation validator: %v", err)
	}

	// Retired ordinary predecessor carryover also counts as immutable prior settlement provenance.
	carryoverSources, carryDecision, carryManifest, carryAuth := deterministicAssessmentFixture(t)
	carryoverSources.Facts.Assessments = nil
	for i := range carryoverSources.Facts.Coverage {
		if carryoverSources.Facts.Coverage[i].ID == "current" {
			carryoverSources.Facts.Coverage[i].PredecessorCarryover = &RuntimePredecessorCarryoverProof{
				PredecessorRunID: "run-prev",
				OriginRunID:      "run-origin-42",
				Active:           false,
			}
		}
	}
	_, carryCompiled, carryOK := CompileRuntimeDeterministicAssessmentCandidate(
		carryoverSources.Facts, carryDecision, carryManifest, carryAuth, carryoverSources.Completed, carryoverSources.ProofLineage, carryoverSources,
	)
	if !carryOK || carryCompiled == nil || carryCompiled.PriorSettlementRef != "carryover/run-origin-42" {
		t.Fatalf("expected carryover prior settlement fallback to succeed, ok=%t compiled=%+v", carryOK, carryCompiled)
	}

	// Clean first-time Wave 0 settlement compiles without reopen/prior-settlement lineage.
	firstSources, firstDecision, firstManifest, firstAuth := deterministicAssessmentFixture(t)
	firstSources.Facts.Assessments = nil
	firstSources.Facts.Coverage[1].ReopenLineage = nil
	firstSources.Facts.Coverage[1].ReopenedByEvidenceRefs = nil
	firstCandidate, firstCompiled, firstOK := CompileRuntimeDeterministicAssessmentCandidate(
		firstSources.Facts, firstDecision, firstManifest, firstAuth, firstSources.Completed, firstSources.ProofLineage, firstSources,
	)
	if !firstOK || firstCompiled == nil || firstCompiled.Rule != RuntimeDeterministicAssessmentRuleOwnerProofSatisfied ||
		firstCompiled.ReopenTriggerRef != "" || firstCompiled.PriorSettlementRef != "" || firstCompiled.Validate() != nil {
		t.Fatalf("expected clean first-time deterministic assessment to succeed, ok=%t compiled=%+v", firstOK, firstCompiled)
	}
	if err := ValidateRuntimeCandidateAgainstManifest(firstManifest, firstCandidate); err != nil {
		t.Fatalf("first-time compiled assessment rejected by manifest validator: %v", err)
	}

	// Post-repair clean settlement (no active gap or directive) also compiles when owner proofs pass.
	postRepairSources, postRepairDecision, postRepairManifest, postRepairAuth := deterministicAssessmentFixture(t)
	postRepairSources.Facts.Assessments = nil
	postRepairSources.Facts.Coverage[1].ReopenLineage = nil
	postRepairSources.Facts.Coverage[1].ReopenedByEvidenceRefs = nil
	postRepairSources.Facts.Repair.FocusID = postRepairDecision.Focus.ID
	postRepairSources.Facts.Repair.RepairAttempts = 1
	postRepairSources.Facts.Repair.ActiveGap = nil
	postRepairSources.Facts.RepairDirective = nil
	_, postRepairCompiled, postRepairOK := CompileRuntimeDeterministicAssessmentCandidate(
		postRepairSources.Facts, postRepairDecision, postRepairManifest, postRepairAuth, postRepairSources.Completed, postRepairSources.ProofLineage, postRepairSources,
	)
	if !postRepairOK || postRepairCompiled == nil || postRepairCompiled.Validate() != nil {
		t.Fatalf("expected post-repair clean deterministic assessment to succeed, ok=%t compiled=%+v", postRepairOK, postRepairCompiled)
	}

	// Half-pair provenance is rejected by Validate().
	badHalf := firstCompiled.Clone()
	badHalf.ReopenTriggerRef = "obs-only"
	if err := badHalf.Validate(); err == nil {
		t.Fatal("expected Validate() to reject ReopenTriggerRef without PriorSettlementRef")
	}
	badRule := firstCompiled.Clone()
	badRule.Rule = "regression_revalidation_satisfied"
	if err := badRule.Validate(); err == nil {
		t.Fatal("expected Validate() to reject legacy rule name")
	}
}

func TestCompileRuntimeDeterministicAssessmentCandidateFallbacks(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*RuntimeLineageAssertionSources, *RuntimeDecision, *RuntimeCandidateContractManifest, *RuntimeAssessmentAuthorityInput)
	}{
		{
			name: "non need_assessment state",
			mutate: func(_ *RuntimeLineageAssertionSources, d *RuntimeDecision, m *RuntimeCandidateContractManifest, _ *RuntimeAssessmentAuthorityInput) {
				d.State = ConvergenceStateNeedValidation
				m.State = ConvergenceStateNeedValidation
			},
		},
		{
			name: "owner fact acquisition purpose",
			mutate: func(_ *RuntimeLineageAssertionSources, _ *RuntimeDecision, _ *RuntimeCandidateContractManifest, a *RuntimeAssessmentAuthorityInput) {
				a.Purpose = RuntimeAssessmentPurposeOwnerFactAcquisition
			},
		},
		{
			name: "state_change only without managed validation proof",
			mutate: func(_ *RuntimeLineageAssertionSources, d *RuntimeDecision, _ *RuntimeCandidateContractManifest, _ *RuntimeAssessmentAuthorityInput) {
				for bi := range d.Focus.CoverageEvidenceBindings {
					for pi := range d.Focus.CoverageEvidenceBindings[bi].Proofs {
						d.Focus.CoverageEvidenceBindings[bi].Proofs[pi].EvidenceKind = EvidenceKindStateChange
						d.Focus.CoverageEvidenceBindings[bi].Proofs[pi].ValidationRecipeID = ""
						d.Focus.CoverageEvidenceBindings[bi].Proofs[pi].ValidationCheckAttestations = nil
					}
				}
			},
		},
		{
			name: "mixed managed and unreviewed validation proof",
			mutate: func(_ *RuntimeLineageAssertionSources, d *RuntimeDecision, _ *RuntimeCandidateContractManifest, _ *RuntimeAssessmentAuthorityInput) {
				d.Focus.CoverageEvidenceBindings[0].Proofs = append(
					d.Focus.CoverageEvidenceBindings[0].Proofs,
					CoverageEvidenceProof{EvidenceKind: EvidenceKindValidation},
				)
			},
		},
		{
			name: "active repair gap on current focus",
			mutate: func(s *RuntimeLineageAssertionSources, d *RuntimeDecision, _ *RuntimeCandidateContractManifest, _ *RuntimeAssessmentAuthorityInput) {
				s.Facts.Repair.FocusID = d.Focus.ID
				s.Facts.Repair.ActiveGap = &RuntimeAssessmentGap{Reason: "still open"}
			},
		},
		{
			name: "active repair directive present",
			mutate: func(s *RuntimeLineageAssertionSources, d *RuntimeDecision, _ *RuntimeCandidateContractManifest, _ *RuntimeAssessmentAuthorityInput) {
				s.Facts.RepairDirective = &RuntimeRepairDirective{FocusID: d.Focus.ID}
			},
		},
		{
			name: "runtime failure fact present",
			mutate: func(s *RuntimeLineageAssertionSources, _ *RuntimeDecision, _ *RuntimeCandidateContractManifest, _ *RuntimeAssessmentAuthorityInput) {
				s.Facts.Failure = &FailureFact{Class: FailureClassExecutionFailure, Code: "validation_failed"}
			},
		},
		{
			name: "already settled CWI",
			mutate: func(s *RuntimeLineageAssertionSources, _ *RuntimeDecision, _ *RuntimeCandidateContractManifest, _ *RuntimeAssessmentAuthorityInput) {
				s.Facts.Coverage[1].State = RuntimeCoverageItemStateSatisfied
				s.Facts.Coverage[1].CWIConvergenceState = RuntimeCWIConvergenceStateSettled
			},
		},
		{
			name: "historical behavior CWI excluded",
			mutate: func(s *RuntimeLineageAssertionSources, _ *RuntimeDecision, _ *RuntimeCandidateContractManifest, _ *RuntimeAssessmentAuthorityInput) {
				s.Facts.Coverage[1].HistoricalBehavior = &RuntimeHistoricalBehaviorCompletion{Source: RuntimeHistoricalAcceptanceSource{AcceptanceCoverageWorkItemID: "ordinary-consumer"}}
			},
		},
		{
			name: "incomplete proof fails evaluation",
			mutate: func(s *RuntimeLineageAssertionSources, _ *RuntimeDecision, _ *RuntimeCandidateContractManifest, _ *RuntimeAssessmentAuthorityInput) {
				s.Facts.Evidence.Accepted[1].Quality = common.EvidenceQualitySkipped
			},
		},
		{
			name: "missing owner fact requirement fails evaluation",
			mutate: func(_ *RuntimeLineageAssertionSources, _ *RuntimeDecision, _ *RuntimeCandidateContractManifest, a *RuntimeAssessmentAuthorityInput) {
				a.Focus.RequiredOwnerFacts = []RuntimeOwnerFactRequirement{{
					OwnerModuleID: RuntimeModuleShell,
					FactKind:      RuntimeOwnerFactSelectableValidationSurface,
					OperationKind: RuntimeBlockKindManagedValidationSession,
				}}
				a.Focus = a.Focus.Normalized()
				a.AuthorityInput.FocusHash = StableRuntimeAuthorityFocusHash(a.Focus)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, d, m, a := deterministicAssessmentFixture(t)
			tc.mutate(&s, &d, &m, &a)
			if _, compiled, ok := CompileRuntimeDeterministicAssessmentCandidate(
				s.Facts, d, m, a, s.Completed, s.ProofLineage, s,
			); ok || compiled != nil {
				t.Fatalf("expected deterministic assessment fallback (%s) to return false, got compiled=%+v", tc.name, compiled)
			}
		})
	}
}

func TestValidateRuntimeCompiledAssessmentAttemptAndMutualExclusion(t *testing.T) {
	_, decision, manifest, authorityInput := deterministicAssessmentFixture(t)
	sources, _, _, _ := deterministicAssessmentFixture(t)
	candidate, compiled, ok := CompileRuntimeDeterministicAssessmentCandidate(
		sources.Facts, decision, manifest, authorityInput, sources.Completed, sources.ProofLineage, sources,
	)
	if !ok || compiled == nil {
		t.Fatal("expected deterministic assessment compile to succeed")
	}

	tx := decision.AuthorityTransaction()
	contractID := StableAuthorityContractID(sources.Facts.WorkspaceID, sources.Facts.RunID, tx)
	dispatch := RuntimeDispatchRecord{
		ID:                    "dispatch-assess-1",
		WorkspaceID:           sources.Facts.WorkspaceID,
		RunID:                 sources.Facts.RunID,
		Transaction:           tx,
		State:                 RuntimeDispatchStateCommitted,
		CandidateManifestHash: manifest.Hash,
		CandidateHash:         compiled.CandidateHash,
		Candidate:             candidate,
		CoverageBindings:      CloneCoverageEvidenceBindings(manifest.Bindings),
	}
	dispatch.DispatchAuthorityHash = StableRuntimeDispatchAuthorityHash(dispatch)
	acceptedAttempt := RuntimeCandidateAttemptRecord{
		AuthorityContractID:          contractID,
		Transaction:                  tx,
		Attempt:                      0,
		StablePrefixHash:             "prefix-assess",
		ManifestHash:                 manifest.Hash,
		LogicalRequestID:             "",
		CompiledAssessment:           compiled,
		State:                        RuntimeCandidateAttemptStateAccepted,
		CandidateHash:                compiled.CandidateHash,
		DispatchID:                   dispatch.ID,
		TargetAuthorizationHash:      StableRuntimeDispatchOperationTargetAuthorizationsHash(dispatch.OperationTargetAuthorizations),
		AdmissionCoverageBindings:    CloneCoverageEvidenceBindings(manifest.Bindings),
		AdmissionCoverageBindingHash: StableRuntimeCoverageEvidenceBindingSnapshotHash(manifest.Bindings),
		DispatchAuthorityHash:        dispatch.DispatchAuthorityHash,
	}.Clone()

	if err := ValidateRuntimeCompiledAssessmentAttempt(acceptedAttempt, dispatch); err != nil {
		t.Fatalf("ValidateRuntimeCompiledAssessmentAttempt failed: %v", err)
	}
	if err := ValidateRuntimeCandidateAttemptRecords([]RuntimeCandidateAttemptRecord{acceptedAttempt}); err != nil {
		t.Fatalf("ValidateRuntimeCandidateAttemptRecords failed: %v", err)
	}

	// Mutual exclusion with CompiledValidation.
	both := acceptedAttempt.Clone()
	both.CompiledValidation = &RuntimeCompiledValidationAttempt{
		Rule:               RuntimeDeterministicValidationRuleSingleSealedRecipe,
		ManifestHash:       manifest.Hash,
		CandidateHash:      compiled.CandidateHash,
		BindingID:          manifest.Bindings[0].ID,
		ValidationRecipeID: "recipe/validate",
		CandidateManifest:  compiled.CandidateManifest,
	}
	if err := ValidateRuntimeCandidateAttemptRecords([]RuntimeCandidateAttemptRecord{both}); err == nil || !strings.Contains(err.Error(), "both compiled validation and compiled assessment") {
		t.Fatalf("expected mutual exclusion error, got %v", err)
	}
	if err := ValidateRuntimeCompiledAssessmentAttempt(both, dispatch); err == nil {
		t.Fatal("expected ValidateRuntimeCompiledAssessmentAttempt to reject mixed attempt")
	}

	// Tampered candidate disposition.
	badDisp := dispatch.Clone()
	badDisp.Candidate.Assessment.Disposition = AssessmentDispositionRepairableGap
	if err := ValidateRuntimeCompiledAssessmentAttempt(acceptedAttempt, badDisp); err == nil {
		t.Fatal("expected tampered candidate disposition to be rejected")
	}

	// Tampered manifest hash.
	badManifest := acceptedAttempt.Clone()
	badManifest.CompiledAssessment.CandidateManifest.TargetRefs = []string{"tampered"}
	if err := ValidateRuntimeCompiledAssessmentAttempt(badManifest, dispatch); err == nil {
		t.Fatal("expected tampered CandidateManifest to be rejected")
	}

	// RuntimeRawEqual detects field change and nil vs non-nil.
	changed := acceptedAttempt.Clone()
	changed.CompiledAssessment.CandidateHash = "cand-other"
	if RuntimeRawEqual([]RuntimeCandidateAttemptRecord{acceptedAttempt}, []RuntimeCandidateAttemptRecord{changed}) {
		t.Fatal("expected RuntimeRawEqual to detect CompiledAssessment change")
	}
	nilCompiled := acceptedAttempt.Clone()
	nilCompiled.CompiledAssessment = nil
	if RuntimeRawEqual([]RuntimeCandidateAttemptRecord{acceptedAttempt}, []RuntimeCandidateAttemptRecord{nilCompiled}) {
		t.Fatal("expected RuntimeRawEqual to detect nil vs non-nil CompiledAssessment")
	}
}
