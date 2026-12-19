package workorchruntimecontract

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/muidea/workorch/internal/pkg/common"
)

func compiledProofBatchForManifest(m RuntimeSemanticPlanManifest, coverageID common.CoverageWorkItemID) RuntimeSemanticPlanBatch {
	return RuntimeSemanticPlanBatch{
		BatchID:                    "batch-singleton-1",
		ManifestHash:               m.Hash,
		DefinitionSeedHash:         m.DefinitionSeedHash,
		CoverageOrderHash:          "runtime-semantic-plan-order-test",
		Sequence:                   0,
		CoverageWorkItemIDs:        []common.CoverageWorkItemID{coverageID},
		PendingCoverageWorkItemIDs: nil,
		RequestLogicalID:           "req-singleton-1",
		State:                      RuntimeSemanticPlanBatchRequesting,
	}.Normalized()
}

func TestCompileRuntimeSingletonProofBatchExactOwnerFactAcquisitionPositive(t *testing.T) {
	baseManifest, _, _ := semanticMissingOwnerFactAcquisitionFixture(t)

	for _, withSingleCandidate := range []bool{false, true} {
		name := "selector_only"
		if withSingleCandidate {
			name = "single_candidate_target"
		}
		t.Run(name, func(t *testing.T) {
			manifest := baseManifest.Clone()
			for idx := range manifest.OwnerCatalogs {
				catalog := &manifest.OwnerCatalogs[idx]
				if catalog.OwnerModuleID != RuntimeModuleFile {
					continue
				}
				catalog.TargetRefs = []string{"validation-readiness.sh"}
				for vIdx := range catalog.OperationVariants {
					if catalog.OperationVariants[vIdx].Kind == StepKindFileWrite {
						catalog.OperationVariants[vIdx].AllowedTargetPolicies = []RuntimeOperationTargetPolicy{
							RuntimeOperationTargetPolicyExactTarget,
							RuntimeOperationTargetPolicyExistingOwnerScope,
						}
						catalog.OperationVariants[vIdx].ConstraintRefs = nil
					}
				}
				catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
			}
			obligation := &manifest.ProofObligations[0]
			obligation.OwnerFactAcquisition.AcquisitionTargetPolicy = RuntimeOperationTargetPolicyExistingOwnerScope
			obligation.OwnerFactAcquisition.ProspectiveSatisfactionContractRef = ""
			obligation.OwnerFactAcquisition.ProspectiveTargetSatisfactionConstraint = nil
			obligation.OwnerFactAcquisition.AcquisitionConstraintRefs = nil
			obligation.OwnerFactAcquisition.OwnerCatalogSnapshotID = manifest.OwnerCatalogs[0].SnapshotID
			obligation.OwnerFactAcquisition.OwnerCatalogObservedRevision = manifest.OwnerCatalogs[0].ObservedRevision
			if !withSingleCandidate {
				obligation.DeclarationTargetSelectorCandidateRefs = nil
			} else {
				obligation.DeclarationTargetSelectorCandidateRefs = []string{"validation-readiness.sh"}
			}
			manifest.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{
				RuntimeOperationTargetPolicyExactTarget,
				RuntimeOperationTargetPolicyExistingOwnerScope,
			}
			manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)

			batch := compiledProofBatchForManifest(manifest, obligation.CoverageWorkItemID)
			doc, rule, ok := CompileRuntimeSingletonProofBatch(manifest, batch)
			if !ok {
				t.Fatalf("expected deterministic existing-scope acquisition compilation, manifest=%+v", manifest.ProofObligations[0].OwnerFactAcquisition)
			}
			if rule != RuntimeSemanticCompiledProofBatchRuleSingletonExactOwnerFactAcquisition {
				t.Fatalf("rule = %q, want %q", rule, RuntimeSemanticCompiledProofBatchRuleSingletonExactOwnerFactAcquisition)
			}
			if err := doc.ValidateAgainstManifest(manifest); err != nil {
				t.Fatalf("compiled doc failed manifest validation: %v", err)
			}
			compiled := NewRuntimeSemanticCompiledProofBatch(manifest, batch, rule, doc)
			if err := compiled.Validate(&manifest, &batch, &doc); err != nil {
				t.Fatalf("compiled provenance validate: %v", err)
			}
			if withSingleCandidate {
				if len(doc.Proposals[0].Target.OwnerScopeTargetRefs) != 1 || doc.Proposals[0].Target.OwnerScopeTargetRefs[0] != "validation-readiness.sh" {
					t.Fatalf("expected OwnerScopeTargetRefs with candidate ref, got %+v", doc.Proposals[0].Target)
				}
			} else if len(doc.Proposals[0].Target.OwnerScopeTargetRefs) != 0 {
				t.Fatalf("expected nil OwnerScopeTargetRefs without candidate refs, got %+v", doc.Proposals[0].Target)
			}
		})
	}
}

func validationSingletonTestManifest(t *testing.T, targetRefs, selectorRefs []string, extraSurface bool, inputReview *RuntimeValidationInputReviewSubject) RuntimeSemanticPlanManifest {
	t.Helper()
	base, _, _, _ := semanticIndependentProofSetFixture(t)
	manifest := base.Clone()

	// Keep only the single Shell catalog and validation obligation.
	var shellCatalog RuntimeOperationAdmissibility
	for _, cat := range manifest.OwnerCatalogs {
		if cat.OwnerModuleID == RuntimeModuleShell {
			shellCatalog = cat.Clone()
			break
		}
	}
	shellCatalog.TargetRefs = append([]string(nil), targetRefs...)
	shellCatalog.SelectorRefs = append([]string(nil), selectorRefs...)
	requirement := runtimeValidationProofRequirementForTest(
		t, manifest.DefinitionRevision, manifest.CoverageItems[0],
		semanticTestDeclarationRef("cwi-001"), "recipe/validate", []string{"check/validate"},
	)
	surface := bindRuntimeValidationSurfaceForTest(RuntimeValidationSurface{
		ID: "recipe/validate", OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
		Readiness: RuntimeValidationSurfaceReady, InputSchemaHash: "semantic-binding-input-schema", InputBindingRef: "semantic-binding-input",
		EffectScope: RuntimeEffectEphemeralSession, IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
	}, requirement)
	if inputReview != nil {
		cloned := inputReview.Clone()
		surface.ProofRequirementBindings[0].InputReview = &cloned
	}
	shellCatalog.ValidationSurfaces = []RuntimeValidationSurface{surface}
	shellCatalog.ValidationRecipeRefs = []string{"recipe/validate"}
	if extraSurface {
		otherReq := runtimeValidationProofRequirementForTest(
			t, manifest.DefinitionRevision, manifest.CoverageItems[0],
			semanticTestDeclarationRef("cwi-001"), "recipe/validate-alt", []string{"check/validate"},
		)
		other := bindRuntimeValidationSurfaceForTest(RuntimeValidationSurface{
			ID: "recipe/validate-alt", OwnerModuleID: RuntimeModuleShell, OperationKind: RuntimeBlockKindManagedValidationSession,
			Readiness: RuntimeValidationSurfaceReady, InputSchemaHash: "semantic-binding-input-schema", InputBindingRef: "semantic-binding-input-alt",
			EffectScope: RuntimeEffectEphemeralSession, IdempotencyClass: RuntimeOperationIdempotencyAtMostOnce,
		}, otherReq)
		shellCatalog.ValidationSurfaces = append(shellCatalog.ValidationSurfaces, other)
		shellCatalog.ValidationRecipeRefs = append(shellCatalog.ValidationRecipeRefs, "recipe/validate-alt")
		requirement.ValidationRecipeID = ""
	}
	shellCatalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(shellCatalog)

	manifest.AllowedOwnerModuleIDs = []string{RuntimeModuleShell}
	manifest.AllowedOperationKinds = []string{RuntimeBlockKindManagedValidationSession}
	manifest.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{
		RuntimeOperationTargetPolicyExactTarget,
		RuntimeOperationTargetPolicyExistingOwnerScope,
	}
	if len(targetRefs) == 0 {
		manifest.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExistingOwnerScope}
	}
	manifest.OwnerCatalogs = []RuntimeOperationAdmissibility{shellCatalog}
	obligation := manifest.ProofObligations[0].Clone()
	obligation.RequiredEvidenceKinds = []string{EvidenceKindValidation}
	obligation.DeclarationAcceptedStepKinds = []string{RuntimeBlockKindManagedValidationSession}
	obligation.ValidationProofRequirement = &requirement
	manifest.ProofObligations = []RuntimeSemanticProofObligation{obligation}
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	return manifest
}

func TestCompileRuntimeSingletonProofBatchUniqueDirectValidationSurfacePositive(t *testing.T) {
	t.Run("existing_owner_scope_single_selector", func(t *testing.T) {
		manifest := validationSingletonTestManifest(t, nil, []string{"workspace-validation-target"}, false, nil)
		batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
		doc, rule, ok := CompileRuntimeSingletonProofBatch(manifest, batch)
		if !ok {
			t.Fatal("expected deterministic unique validation surface compilation with single selector")
		}
		if rule != RuntimeSemanticCompiledProofBatchRuleSingletonUniqueDirectValidationSurface {
			t.Fatalf("rule = %q", rule)
		}
		if doc.Proposals[0].Target.Policy != RuntimeOperationTargetPolicyExistingOwnerScope ||
			!sameStrings(doc.Proposals[0].Target.OwnerSelectorRefs, []string{"workspace-validation-target"}) {
			t.Fatalf("unexpected target = %+v", doc.Proposals[0].Target)
		}
		if err := doc.ValidateAgainstManifest(manifest); err != nil {
			t.Fatalf("compiled doc failed manifest validation: %v", err)
		}
		compiled := NewRuntimeSemanticCompiledProofBatch(manifest, batch, rule, doc)
		if err := compiled.Validate(&manifest, &batch, &doc); err != nil {
			t.Fatalf("compiled provenance validate: %v", err)
		}
	})

	t.Run("exact_target_single_target", func(t *testing.T) {
		manifest := validationSingletonTestManifest(t, []string{"main.go"}, nil, false, nil)
		batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
		doc, rule, ok := CompileRuntimeSingletonProofBatch(manifest, batch)
		if !ok {
			t.Fatal("expected deterministic unique validation surface compilation with single exact target")
		}
		if rule != RuntimeSemanticCompiledProofBatchRuleSingletonUniqueDirectValidationSurface {
			t.Fatalf("rule = %q", rule)
		}
		if doc.Proposals[0].Target.Policy != RuntimeOperationTargetPolicyExactTarget ||
			!sameStrings(doc.Proposals[0].Target.ExactTargetRefs, []string{"main.go"}) {
			t.Fatalf("unexpected target = %+v", doc.Proposals[0].Target)
		}
		if err := doc.ValidateAgainstManifest(manifest); err != nil {
			t.Fatalf("compiled doc failed manifest validation: %v", err)
		}
		compiled := NewRuntimeSemanticCompiledProofBatch(manifest, batch, rule, doc)
		if err := compiled.Validate(&manifest, &batch, &doc); err != nil {
			t.Fatalf("compiled provenance validate: %v", err)
		}
	})
}

func TestCompileRuntimeSingletonProofBatchNegativeGuards(t *testing.T) {
	t.Run("multi_cwi_batch", func(t *testing.T) {
		manifest := validationSingletonTestManifest(t, []string{"main.go"}, nil, false, nil)
		secondItem := manifest.CoverageItems[0]
		secondItem.ID = "cwi-002"
		manifest.CoverageItems = append(manifest.CoverageItems, secondItem)
		secondObligation := manifest.ProofObligations[0].Clone()
		secondObligation.CoverageWorkItemID = "cwi-002"
		manifest.ProofObligations = append(manifest.ProofObligations, secondObligation)
		manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)

		batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
		batch.CoverageWorkItemIDs = []common.CoverageWorkItemID{"cwi-001", "cwi-002"}
		if _, _, ok := CompileRuntimeSingletonProofBatch(manifest, batch); ok {
			t.Fatal("multi-CWI batch must not deterministically compile")
		}
	})

	t.Run("prospective_owner_fact_acquisition", func(t *testing.T) {
		manifest, _, _ := semanticMissingOwnerFactAcquisitionFixture(t)
		batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
		if _, _, ok := CompileRuntimeSingletonProofBatch(manifest, batch); ok {
			t.Fatal("prospective owner-fact acquisition must require LLM target selection")
		}
	})

	t.Run("ambiguous_multiple_surfaces", func(t *testing.T) {
		manifest := validationSingletonTestManifest(t, []string{"main.go"}, nil, true, nil)
		batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
		if _, _, ok := CompileRuntimeSingletonProofBatch(manifest, batch); ok {
			t.Fatal("ambiguous multiple direct surfaces must not compile deterministically")
		}
	})

	t.Run("validation_input_review_required", func(t *testing.T) {
		manifest := validationSingletonTestManifest(t, []string{"main.go"}, nil, false, &RuntimeValidationInputReviewSubject{
			ProtocolRef: "shell/validation-input-review/v1",
			Hash:        "sha256-subject",
		})
		batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
		if _, _, ok := CompileRuntimeSingletonProofBatch(manifest, batch); ok {
			t.Fatal("surface requiring validation input review must use LLM")
		}
	})

	t.Run("failure_input_review_active", func(t *testing.T) {
		manifest := validationSingletonTestManifest(t, []string{"main.go"}, nil, false, nil)
		manifest.FailureInputReview = &RuntimeValidationFailureInputReview{
			SubjectHash: "sha256-failure-subject",
			Feedback: RuntimeSemanticExecutionFeedback{
				CoverageWorkItemID: "cwi-001",
			},
		}
		manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
		batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
		if _, _, ok := CompileRuntimeSingletonProofBatch(manifest, batch); ok {
			t.Fatal("active failure input review must not deterministically compile")
		}
	})

	t.Run("implementation_work_obligation", func(t *testing.T) {
		manifest := validationSingletonTestManifest(t, []string{"main.go"}, nil, false, nil)
		manifest.ProofObligations[0].ImplementationWork = &RuntimeSemanticImplementationWork{
			PurposeChoiceOnly: true,
		}
		manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
		batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
		if _, _, ok := CompileRuntimeSingletonProofBatch(manifest, batch); ok {
			t.Fatal("implementation-work obligation must not deterministically compile")
		}
	})

	t.Run("validation_failure_repair_obligation", func(t *testing.T) {
		manifest := validationSingletonTestManifest(t, []string{"main.go"}, nil, false, nil)
		manifest.ProofObligations[0].ValidationFailureRepair = &RuntimeSemanticValidationFailureRepair{
			ConvergenceID: "repair-1",
			RouteID:       "route-1",
		}
		manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
		batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
		if _, _, ok := CompileRuntimeSingletonProofBatch(manifest, batch); ok {
			t.Fatal("validation-failure-repair obligation must not deterministically compile")
		}
	})

	t.Run("historical_acceptance_obligation", func(t *testing.T) {
		manifest := validationSingletonTestManifest(t, []string{"main.go"}, nil, false, nil)
		manifest.ProofObligations[0].HistoricalAcceptance = &RuntimeHistoricalAcceptanceSource{
			HistoricalCoverageWorkItemID: manifest.CoverageItems[0].ID,
			AcceptanceCoverageWorkItemID: manifest.CoverageItems[0].ID,
		}
		manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
		batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
		if _, _, ok := CompileRuntimeSingletonProofBatch(manifest, batch); ok {
			t.Fatal("historical-acceptance obligation must not deterministically compile")
		}
	})

	t.Run("ambiguous_targets_and_selectors", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			targets   []string
			selectors []string
		}{
			{name: "two_targets", targets: []string{"a.go", "b.go"}},
			{name: "two_selectors", selectors: []string{"sel-1", "sel-2"}},
			{name: "both_target_and_selector", targets: []string{"a.go"}, selectors: []string{"sel-1"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				manifest := validationSingletonTestManifest(t, tc.targets, tc.selectors, false, nil)
				batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
				if _, _, ok := CompileRuntimeSingletonProofBatch(manifest, batch); ok {
					t.Fatalf("ambiguous catalog (%v / %v) must not compile", tc.targets, tc.selectors)
				}
			})
		}
	})
}

func TestRuntimeSemanticCompiledProofBatchRejectsForgedProvenance(t *testing.T) {
	manifest := validationSingletonTestManifest(t, []string{"main.go"}, nil, false, nil)
	batch := compiledProofBatchForManifest(manifest, manifest.CoverageItems[0].ID)
	doc, rule, ok := CompileRuntimeSingletonProofBatch(manifest, batch)
	if !ok {
		t.Fatal("expected valid compiled doc")
	}
	compiled := NewRuntimeSemanticCompiledProofBatch(manifest, batch, rule, doc)

	wrongRule := *compiled
	wrongRule.Rule = RuntimeSemanticCompiledProofBatchRuleSingletonExactOwnerFactAcquisition
	if wrongRule.Validate(&manifest, &batch, &doc) == nil {
		t.Fatal("accepted mismatched compiled rule")
	}

	wrongManifest := *compiled
	wrongManifest.ManifestHash = "foreign-manifest"
	if wrongManifest.Validate(&manifest, &batch, &doc) == nil {
		t.Fatal("accepted foreign manifest hash")
	}

	wrongBatch := *compiled
	wrongBatch.BatchID = "foreign-batch"
	if wrongBatch.Validate(&manifest, &batch, &doc) == nil {
		t.Fatal("accepted foreign batch identity")
	}

	wrongDocHash := *compiled
	wrongDocHash.DocumentHash = "foreign-doc-hash"
	if wrongDocHash.Validate(&manifest, &batch, &doc) == nil {
		t.Fatal("accepted foreign document hash")
	}

	alteredDoc := doc.Clone()
	alteredDoc.Proposals[0].Target.ExactTargetRefs = []string{"other.go"}
	if compiled.Validate(&manifest, &batch, &alteredDoc) == nil {
		t.Fatal("accepted altered document")
	}

	orderDoc := RuntimeSemanticPlanDocument{
		SchemaVersion: RuntimeSemanticPlanDocumentSchemaCurrent, ManifestHash: manifest.Hash, DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep: RuntimeSemanticPlanStepCoverageOrder, CoverageOrder: []common.CoverageWorkItemID{manifest.CoverageItems[0].ID},
	}
	orderDoc.SchemaVersion = RuntimeSemanticPlanDocumentSchemaCurrent
	batch.CoverageOrderHash = StableRuntimeSemanticPlanCoverageOrderHash(orderDoc)
	doc, rule, ok = CompileRuntimeSingletonProofBatch(manifest, batch)
	if !ok {
		t.Fatal("expected compiled doc for coverage order test")
	}
	compiled = NewRuntimeSemanticCompiledProofBatch(manifest, batch, rule, doc)
	batch.DocumentHash = StableRuntimeSemanticPlanDocumentHash(doc)
	batch.State = RuntimeSemanticPlanBatchDocumentComplete
	batch.Hash = StableRuntimeSemanticPlanBatchHash(batch)

	requiredWithCompiled := RuntimeSemanticPlanningLedger{
		SchemaVersion:        RuntimeSemanticPlanningLedgerSchemaCurrent,
		DefinitionSeedHash:   manifest.DefinitionSeedHash,
		Phase:                RuntimeSemanticPlanningRequired,
		CompiledProofBatches: []RuntimeSemanticCompiledProofBatch{*compiled},
	}
	if requiredWithCompiled.Validate() == nil {
		t.Fatal("accepted non-empty CompiledProofBatches in Required phase")
	}

	dupCompiledLedger := RuntimeSemanticPlanningLedger{
		SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
		DefinitionSeedHash:    manifest.DefinitionSeedHash,
		Manifest:              &manifest,
		StablePrefixHash:      "prefix-1",
		LogicalRequestID:      "req-singleton-1",
		CoverageOrderDocument: &orderDoc,
		Document:              &orderDoc,
		DocumentHash:          StableRuntimeSemanticPlanDocumentHash(orderDoc),
		Batches:               []RuntimeSemanticPlanBatch{batch},
		BatchDocuments:        []RuntimeSemanticPlanDocument{doc},
		ActiveBatchID:         batch.BatchID,
		NextBatchSequence:     1,
		CompiledProofBatches:  []RuntimeSemanticCompiledProofBatch{*compiled, *compiled},
		Phase:                 RuntimeSemanticPlanningProofBatchDocumentAccepted,
	}
	if dupCompiledLedger.Validate() == nil {
		t.Fatal("accepted duplicate BatchID in CompiledProofBatches")
	}
}

func reusedReviewSingletonManifestFixture(t *testing.T, inputBody string) (RuntimeSemanticPlanManifest, RuntimeSemanticPlanDocument, RuntimeValidationProofRequirementBinding, RuntimeValidationInputReview) {
	t.Helper()
	manifest := validationSingletonTestManifest(t, []string{"main.go"}, nil, false, nil)
	catalog := &manifest.OwnerCatalogs[0]
	surface := &catalog.ValidationSurfaces[0]
	binding := surface.ProofRequirementBindings[0].Clone()
	subject := RuntimeValidationInputReviewSubject{
		ProtocolRef: RuntimeValidationInputReviewProtocol,
		Files: []RuntimeValidationInputReviewFile{{
			TargetRef:   "checks/input_test.go",
			Content:     inputBody,
			ContentHash: RuntimeValidationInputContentHash(inputBody),
		}},
	}
	subject.Hash = StableRuntimeValidationInputReviewSubjectHash(subject, binding)
	binding.InputReview = &subject
	surface.ProofRequirementBindings[0] = binding.Clone()
	catalog.ValidationRecipes = []RuntimeValidationRecipe{{
		ID: binding.ValidationRecipeID, AdapterRef: "owner/review", Command: "check",
		InputReviewProtocolRef: RuntimeValidationInputReviewProtocol,
	}}
	catalog.SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(*catalog)
	manifest.Hash = StableRuntimeSemanticPlanManifestHash(manifest)
	if err := manifest.Validate(); err != nil {
		t.Fatalf("manifest validate: %v", err)
	}
	orderDoc := RuntimeSemanticPlanDocument{
		SchemaVersion:      RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       manifest.Hash,
		DefinitionSeedHash: manifest.DefinitionSeedHash,
		PlanStep:           RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      []common.CoverageWorkItemID{manifest.CoverageItems[0].ID},
	}
	review := RuntimeValidationInputReview{SubjectHash: subject.Hash}
	for _, check := range binding.RequiredCheckRefs {
		review.Checks = append(review.Checks, RuntimeValidationInputCheckReview{
			RequiredCheckRef: check,
			Conclusion:       RuntimeValidationInputConsistent,
			Reason:           "Preserves the original requirement without skipping or waiving checks.",
			InputTargetRefs:  []string{"checks/input_test.go"},
			Obligations: []RuntimeValidationInputObligationReview{{
				CriterionText:   manifest.CoverageItems[0].TargetText,
				Finding:         RuntimeValidationInputCovered,
				Reason:          "Original criterion verified",
				InputTargetRefs: []string{"checks/input_test.go"},
			}},
		})
	}
	return manifest, orderDoc, binding, review
}

func TestCompileRuntimeSingletonProofBatchReusesCommittedConsistentInputReview(t *testing.T) {
	manifest1, orderDoc1, _, consistentReview := reusedReviewSingletonManifestFixture(t, "package checks\n// stable input\n")
	cwi := manifest1.CoverageItems[0].ID
	orderHash1 := StableRuntimeSemanticPlanCoverageOrderHash(orderDoc1)

	batch1 := compiledProofBatchForManifest(manifest1, cwi)
	batch1.CoverageOrderHash = orderHash1
	batch1.State = RuntimeSemanticPlanBatchRequesting
	batch1.Hash = StableRuntimeSemanticPlanBatchHash(batch1)
	variant1, ok := compileRuntimeSingletonVariantID(manifest1.OwnerCatalogs[0], RuntimeBlockKindManagedValidationSession)
	if !ok {
		t.Fatal("missing singleton variant")
	}
	doc1 := RuntimeSemanticPlanDocument{
		SchemaVersion:            RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:             manifest1.Hash,
		DefinitionSeedHash:       manifest1.DefinitionSeedHash,
		PlanStep:                 RuntimeSemanticPlanStepProofBatch,
		BatchID:                  batch1.BatchID,
		BatchSequence:            0,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{cwi},
		Proposals: []RuntimeSemanticProofProposal{{
			CoverageWorkItemID:    cwi,
			OwnerModuleID:         RuntimeModuleShell,
			OperationKind:         RuntimeBlockKindManagedValidationSession,
			OperationVariantID:    variant1,
			Target:                RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"main.go"}},
			RequiredEvidenceKinds: []string{EvidenceKindValidation},
			RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectEphemeralSession},
			ValidationRecipeID:    manifest1.OwnerCatalogs[0].ValidationSurfaces[0].ID,
			DeclarationRef:        RuntimeSemanticCurrentDeclarationRef(manifest1.ProofObligations[0]),
			ValidationInputReview: &consistentReview,
		}},
	}.Normalized()
	if err := doc1.ValidateAgainstManifest(manifest1); err != nil {
		t.Fatalf("source doc1 invalid: %v", err)
	}
	batch1.DocumentHash = StableRuntimeSemanticPlanDocumentHash(doc1)
	batch1.State = RuntimeSemanticPlanBatchFeasibilityPending
	batch1.Hash = StableRuntimeSemanticPlanBatchHash(batch1)

	gen1 := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 10,
		Reason:                 RuntimeSemanticPlanningRetirementCWIReopened,
		ReopenedCoverageIDs:    []common.CoverageWorkItemID{cwi},
		ReopenTriggerRefs:      []string{"receipt/source-edited"},
		Snapshot: RuntimeSemanticPlanningLedger{
			SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
			DefinitionSeedHash:    manifest1.DefinitionSeedHash,
			Manifest:              &manifest1,
			StablePrefixHash:      "prefix-1",
			LogicalRequestID:      "req-gen-1",
			CoverageOrderDocument: &orderDoc1,
			Document:              &orderDoc1,
			DocumentHash:          StableRuntimeSemanticPlanDocumentHash(orderDoc1),
			Batches:               []RuntimeSemanticPlanBatch{batch1},
			BatchDocuments:        []RuntimeSemanticPlanDocument{doc1},
			ActiveBatchID:         batch1.BatchID,
			NextBatchSequence:     1,
			FeasibilityBatchID:    StableRuntimeSemanticFeasibilityBatchID(manifest1, doc1),
			Phase:                 RuntimeSemanticPlanningFeasibilityRequired,
		},
	}

	// Same input body in a later generation compiles deterministically without calling LLM.
	manifest2, orderDoc2, _, _ := reusedReviewSingletonManifestFixture(t, "package checks\n// stable input\n")
	// Perturb non-review catalog revision so manifest2 has a distinct ManifestHash.
	manifest2.OwnerCatalogs[0].ObservedRevision = "shell-policy-v2"
	manifest2.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(manifest2.OwnerCatalogs[0])
	manifest2.Hash = StableRuntimeSemanticPlanManifestHash(manifest2)
	orderDoc2.ManifestHash = manifest2.Hash
	batch2 := compiledProofBatchForManifest(manifest2, cwi)
	batch2.CoverageOrderHash = StableRuntimeSemanticPlanCoverageOrderHash(orderDoc2)
	batch2.RequestLogicalID = "req-gen-2"

	doc2, compiled2, ok := CompileRuntimeSingletonProofBatchWithHistory(manifest2, batch2, []RuntimeSemanticPlanningGeneration{gen1})
	if !ok || compiled2 == nil {
		t.Fatal("expected deterministic reuse of committed consistent ValidationInputReview")
	}
	if compiled2.Rule != RuntimeSemanticCompiledProofBatchRuleSingletonUniqueDirectValidationSurfaceReusedReview ||
		compiled2.ReusedInputReviewManifestHash != manifest1.Hash ||
		compiled2.ReusedInputReviewDocumentHash != StableRuntimeSemanticPlanDocumentHash(doc1) ||
		compiled2.ReusedInputReviewSubjectHash != consistentReview.SubjectHash {
		t.Fatalf("unexpected compiled provenance: %+v", compiled2)
	}
	if !reflect.DeepEqual(doc2.Proposals[0].ValidationInputReview, &consistentReview) {
		t.Fatalf("reused review body mismatch: %+v", doc2.Proposals[0].ValidationInputReview)
	}
	if err := compiled2.ValidateWithHistory(&manifest2, &batch2, &doc2, []RuntimeSemanticPlanningGeneration{gen1}); err != nil {
		t.Fatalf("ValidateWithHistory failed: %v", err)
	}

	batch2.DocumentHash = StableRuntimeSemanticPlanDocumentHash(doc2)
	batch2.State = RuntimeSemanticPlanBatchFeasibilityPending
	batch2.Hash = StableRuntimeSemanticPlanBatchHash(batch2)
	ledger2 := RuntimeSemanticPlanningLedger{
		SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
		DefinitionSeedHash:    manifest2.DefinitionSeedHash,
		History:               []RuntimeSemanticPlanningGeneration{gen1},
		Manifest:              &manifest2,
		StablePrefixHash:      "prefix-2",
		LogicalRequestID:      "req-gen-2",
		CoverageOrderDocument: &orderDoc2,
		Document:              &orderDoc2,
		DocumentHash:          StableRuntimeSemanticPlanDocumentHash(orderDoc2),
		Batches:               []RuntimeSemanticPlanBatch{batch2},
		BatchDocuments:        []RuntimeSemanticPlanDocument{doc2},
		CompiledProofBatches:  []RuntimeSemanticCompiledProofBatch{*compiled2},
		ActiveBatchID:         batch2.BatchID,
		NextBatchSequence:     1,
		FeasibilityBatchID:    StableRuntimeSemanticFeasibilityBatchID(manifest2, doc2),
		Phase:                 RuntimeSemanticPlanningFeasibilityRequired,
	}
	if err := ledger2.Validate(); err != nil {
		t.Fatalf("active ledger with reused-review compiled batch failed Validate: %v", err)
	}

	// Retiring gen2 into History and compiling gen3 must preserve cold JSON round-trip validation
	// and keep gen3 pointing 1-hop to gen1 (anti-chaining).
	gen2 := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 20,
		Reason:                 RuntimeSemanticPlanningRetirementCWIReopened,
		ReopenedCoverageIDs:    []common.CoverageWorkItemID{cwi},
		ReopenTriggerRefs:      []string{"receipt/source-edited-2"},
		Snapshot:               ledger2.WithoutHistory().CloneRaw(),
	}
	ledger3 := ledger2.CloneRaw()
	ledger3.History = []RuntimeSemanticPlanningGeneration{gen1, gen2}
	rawJSON, err := json.Marshal(ledger3)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded RuntimeSemanticPlanningLedger
	if err := json.Unmarshal(rawJSON, &reloaded); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.Validate(); err != nil {
		t.Fatalf("fresh cold load of ledger with historical reused-review compiled batch failed: %v", err)
	}

	// Anti-chaining: only passing gen2 (compiled) as preceding history must fail both compile & validate.
	if _, _, chained := CompileRuntimeSingletonProofBatchWithHistory(manifest2, batch2, []RuntimeSemanticPlanningGeneration{gen2}); chained {
		t.Fatal("compiled proof batch chained onto another compiled batch instead of original provider review")
	}
	if compiled2.ValidateWithHistory(&manifest2, &batch2, &doc2, []RuntimeSemanticPlanningGeneration{gen2}) == nil {
		t.Fatal("ValidateWithHistory allowed chaining onto a compiled generation")
	}

	// Negative: 1-byte SubjectHash drift, changed RequirementHash, non-consistent conclusion,
	// FailureInputReview != nil, or forged provenance are all rejected.
	driftedManifest, driftedOrder, _, _ := reusedReviewSingletonManifestFixture(t, "package checks\n// 1-byte edited input\n")
	driftedBatch := compiledProofBatchForManifest(driftedManifest, cwi)
	driftedBatch.CoverageOrderHash = StableRuntimeSemanticPlanCoverageOrderHash(driftedOrder)
	if _, _, reused := CompileRuntimeSingletonProofBatchWithHistory(driftedManifest, driftedBatch, []RuntimeSemanticPlanningGeneration{gen1}); reused {
		t.Fatal("reused committed review after input file content changed")
	}

	reqChanged := manifest2.Clone()
	reqChanged.ProofObligations[0].ValidationProofRequirement.RequiredCheckRefs = []string{"check/validate", "check/extra"}
	reqChanged.ProofObligations[0].ValidationProofRequirement.Hash = StableRuntimeValidationProofRequirementHash(*reqChanged.ProofObligations[0].ValidationProofRequirement)
	reqChanged.Hash = StableRuntimeSemanticPlanManifestHash(reqChanged)
	if _, _, reused := CompileRuntimeSingletonProofBatchWithHistory(reqChanged, compiledProofBatchForManifest(reqChanged, cwi), []RuntimeSemanticPlanningGeneration{gen1}); reused {
		t.Fatal("reused committed review across changed RequirementHash")
	}

	failureReviewManifest := manifest2.Clone()
	failureReviewManifest.FailureInputReview = &RuntimeValidationFailureInputReview{SubjectHash: "review-failure"}
	failureReviewManifest.Hash = StableRuntimeSemanticPlanManifestHash(failureReviewManifest)
	if _, _, reused := CompileRuntimeSingletonProofBatchWithHistory(failureReviewManifest, compiledProofBatchForManifest(failureReviewManifest, cwi), []RuntimeSemanticPlanningGeneration{gen1}); reused {
		t.Fatal("compiled singleton proof batch during FailureInputReview")
	}

	nonConsistentGen := gen1.Clone()
	badReview := consistentReview.Clone()
	badReview.Checks[0].Conclusion = RuntimeValidationInputConflict
	badReview.Checks[0].Obligations[0].Finding = RuntimeValidationInputConflicting
	nonConsistentDoc := nonConsistentGen.Snapshot.BatchDocuments[0].Clone()
	nonConsistentDoc.Proposals[0].ValidationInputReview = &badReview
	nonConsistentGen.Snapshot.BatchDocuments[0] = nonConsistentDoc
	nonConsistentGen.Snapshot.Batches[0].DocumentHash = StableRuntimeSemanticPlanDocumentHash(nonConsistentDoc)
	nonConsistentGen.Snapshot.Batches[0].Hash = StableRuntimeSemanticPlanBatchHash(nonConsistentGen.Snapshot.Batches[0])
	if _, _, reused := CompileRuntimeSingletonProofBatchWithHistory(manifest2, batch2, []RuntimeSemanticPlanningGeneration{nonConsistentGen}); reused {
		t.Fatal("reused non-consistent review")
	}

	forged := *compiled2
	forged.ReusedInputReviewDocumentHash = "forged-doc-hash"
	if forged.ValidateWithHistory(&manifest2, &batch2, &doc2, []RuntimeSemanticPlanningGeneration{gen1}) == nil {
		t.Fatal("accepted forged ReusedInputReviewDocumentHash")
	}

	// Multi-file catalog with SelectorRefs must reuse prior committed selector target when consistent review matches.
	multiTarget := manifest2.Clone()
	multiTarget.OwnerCatalogs[0].TargetRefs = []string{"a.go", "b.go", "c.go"}
	multiTarget.OwnerCatalogs[0].SelectorRefs = []string{"workspace-validation-target"}
	multiTarget.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(multiTarget.OwnerCatalogs[0])
	multiTarget.Hash = StableRuntimeSemanticPlanManifestHash(multiTarget)
	multiBatch := compiledProofBatchForManifest(multiTarget, cwi)
	multiBatch.CoverageOrderHash = StableRuntimeSemanticPlanCoverageOrderHash(orderDoc2)

	// Without prior review (1st time), multi-file catalog still requires LLM.
	if _, _, compiledNoHist := CompileRuntimeSingletonProofBatchWithHistory(multiTarget, multiBatch, nil); compiledNoHist {
		t.Fatal("multi-file catalog compiled without prior committed review")
	}
	// With matching gen1 review (whose Target uses OwnerSelectorRefs: ["workspace-validation-target"]), deterministically reuse!
	gen1Selector := gen1.Clone()
	selManifest := gen1Selector.Snapshot.Manifest.Clone()
	selManifest.OwnerCatalogs[0].TargetRefs = []string{"a.go", "b.go", "c.go"}
	selManifest.OwnerCatalogs[0].SelectorRefs = []string{"workspace-validation-target"}
	selManifest.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(selManifest.OwnerCatalogs[0])
	selManifest.Hash = StableRuntimeSemanticPlanManifestHash(selManifest)
	gen1Selector.Snapshot.Manifest = &selManifest
	selOrder := gen1Selector.Snapshot.CoverageOrderDocument.Clone()
	selOrder.ManifestHash = selManifest.Hash
	gen1Selector.Snapshot.CoverageOrderDocument = &selOrder
	selDoc := gen1Selector.Snapshot.BatchDocuments[0].Clone()
	selDoc.ManifestHash = selManifest.Hash
	selDoc.Proposals[0].Target = RuntimeOperationTargetAuthorization{
		Policy:            RuntimeOperationTargetPolicyExistingOwnerScope,
		OwnerSelectorRefs: []string{"workspace-validation-target"},
	}
	selDoc = selDoc.Normalized()
	gen1Selector.Snapshot.BatchDocuments[0] = selDoc
	gen1Selector.Snapshot.Batches[0].ManifestHash = selManifest.Hash
	gen1Selector.Snapshot.Batches[0].DocumentHash = StableRuntimeSemanticPlanDocumentHash(selDoc)
	gen1Selector.Snapshot.Batches[0].Hash = StableRuntimeSemanticPlanBatchHash(gen1Selector.Snapshot.Batches[0])

	docMulti, compiledMulti, ok := CompileRuntimeSingletonProofBatchWithHistory(multiTarget, multiBatch, []RuntimeSemanticPlanningGeneration{gen1Selector})
	if !ok || compiledMulti == nil {
		t.Fatal("expected deterministic reuse of selector target in multi-file catalog with matching consistent review")
	}
	if compiledMulti.Rule != RuntimeSemanticCompiledProofBatchRuleSingletonUniqueDirectValidationSurfaceReusedReview ||
		!reflect.DeepEqual(docMulti.Proposals[0].Target, selDoc.Proposals[0].Target) {
		t.Fatalf("unexpected multi-file reused proposal: target=%+v compiled=%+v", docMulti.Proposals[0].Target, compiledMulti)
	}
	if err := compiledMulti.ValidateWithHistory(&multiTarget, &multiBatch, &docMulti, []RuntimeSemanticPlanningGeneration{gen1Selector}); err != nil {
		t.Fatalf("multi-file ValidateWithHistory failed: %v", err)
	}

	// Negative: removing the selector from current catalog rejects reuse.
	removedSelector := multiTarget.Clone()
	removedSelector.OwnerCatalogs[0].SelectorRefs = []string{"different-selector"}
	removedSelector.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(removedSelector.OwnerCatalogs[0])
	removedSelector.Hash = StableRuntimeSemanticPlanManifestHash(removedSelector)
	if _, _, ok := CompileRuntimeSingletonProofBatchWithHistory(removedSelector, compiledProofBatchForManifest(removedSelector, cwi), []RuntimeSemanticPlanningGeneration{gen1Selector}); ok {
		t.Fatal("reused selector target absent from current catalog")
	}
}

func TestCompileRuntimeSingletonProofBatchReusesCommittedValidationTarget(t *testing.T) {
	// Multi-file catalog with NO ValidationInputReview (ordinary regression re-bind).
	manifest1 := validationSingletonTestManifest(t, []string{"a_test.go", "b_test.go"}, []string{"workspace-validation-target"}, false, nil)
	cwi := manifest1.CoverageItems[0].ID
	orderDoc1 := RuntimeSemanticPlanDocument{
		SchemaVersion:      RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       manifest1.Hash,
		DefinitionSeedHash: manifest1.DefinitionSeedHash,
		PlanStep:           RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      []common.CoverageWorkItemID{cwi},
	}
	batch1 := compiledProofBatchForManifest(manifest1, cwi)
	batch1.CoverageOrderHash = StableRuntimeSemanticPlanCoverageOrderHash(orderDoc1)
	batch1.State = RuntimeSemanticPlanBatchRequesting
	batch1.Hash = StableRuntimeSemanticPlanBatchHash(batch1)

	// Without prior history, multi-file catalog cannot compile deterministically.
	if _, _, ok := CompileRuntimeSingletonProofBatchWithHistory(manifest1, batch1, nil); ok {
		t.Fatal("multi-file catalog compiled without prior committed target")
	}

	variant1, ok := compileRuntimeSingletonVariantID(manifest1.OwnerCatalogs[0], RuntimeBlockKindManagedValidationSession)
	if !ok {
		t.Fatal("missing singleton variant")
	}
	doc1 := RuntimeSemanticPlanDocument{
		SchemaVersion:            RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:             manifest1.Hash,
		DefinitionSeedHash:       manifest1.DefinitionSeedHash,
		PlanStep:                 RuntimeSemanticPlanStepProofBatch,
		BatchID:                  batch1.BatchID,
		BatchSequence:            0,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{cwi},
		Proposals: []RuntimeSemanticProofProposal{{
			CoverageWorkItemID:    cwi,
			OwnerModuleID:         RuntimeModuleShell,
			OperationKind:         RuntimeBlockKindManagedValidationSession,
			OperationVariantID:    variant1,
			Target:                RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExistingOwnerScope, OwnerScopeTargetRefs: []string{"a_test.go"}},
			RequiredEvidenceKinds: []string{EvidenceKindValidation},
			RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectEphemeralSession},
			ValidationRecipeID:    manifest1.OwnerCatalogs[0].ValidationSurfaces[0].ID,
			DeclarationRef:        RuntimeSemanticCurrentDeclarationRef(manifest1.ProofObligations[0]),
		}},
	}.Normalized()
	if err := doc1.ValidateAgainstManifest(manifest1); err != nil {
		t.Fatalf("source doc1 invalid: %v", err)
	}
	batch1.DocumentHash = StableRuntimeSemanticPlanDocumentHash(doc1)
	batch1.State = RuntimeSemanticPlanBatchFeasibilityPending
	batch1.Hash = StableRuntimeSemanticPlanBatchHash(batch1)
	gen1 := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 10,
		Reason:                 RuntimeSemanticPlanningRetirementCWIReopened,
		ReopenedCoverageIDs:    []common.CoverageWorkItemID{cwi},
		ReopenTriggerRefs:      []string{"receipt/source-edited"},
		Snapshot: RuntimeSemanticPlanningLedger{
			SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
			DefinitionSeedHash:    manifest1.DefinitionSeedHash,
			Manifest:              &manifest1,
			StablePrefixHash:      "prefix-1",
			LogicalRequestID:      "req-gen-1",
			CoverageOrderDocument: &orderDoc1,
			Document:              &orderDoc1,
			DocumentHash:          StableRuntimeSemanticPlanDocumentHash(orderDoc1),
			Batches:               []RuntimeSemanticPlanBatch{batch1},
			BatchDocuments:        []RuntimeSemanticPlanDocument{doc1},
			ActiveBatchID:         batch1.BatchID,
			NextBatchSequence:     1,
			FeasibilityBatchID:    StableRuntimeSemanticFeasibilityBatchID(manifest1, doc1),
			Phase:                 RuntimeSemanticPlanningFeasibilityRequired,
		},
	}

	// Reopened generation in multi-file workspace reuses prior target deterministically.
	manifest2 := validationSingletonTestManifest(t, []string{"a_test.go", "b_test.go"}, []string{"workspace-validation-target"}, false, nil)
	manifest2.OwnerCatalogs[0].ObservedRevision = "shell-policy-v2"
	manifest2.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(manifest2.OwnerCatalogs[0])
	manifest2.Hash = StableRuntimeSemanticPlanManifestHash(manifest2)
	orderDoc2 := RuntimeSemanticPlanDocument{
		SchemaVersion:      RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:       manifest2.Hash,
		DefinitionSeedHash: manifest2.DefinitionSeedHash,
		PlanStep:           RuntimeSemanticPlanStepCoverageOrder,
		CoverageOrder:      []common.CoverageWorkItemID{cwi},
	}
	batch2 := compiledProofBatchForManifest(manifest2, cwi)
	batch2.CoverageOrderHash = StableRuntimeSemanticPlanCoverageOrderHash(orderDoc2)
	batch2.RequestLogicalID = "req-gen-2"

	doc2, compiled2, ok := CompileRuntimeSingletonProofBatchWithHistory(manifest2, batch2, []RuntimeSemanticPlanningGeneration{gen1})
	if !ok || compiled2 == nil {
		t.Fatal("expected deterministic reuse of committed validation target")
	}
	if compiled2.Rule != RuntimeSemanticCompiledProofBatchRuleSingletonUniqueDirectValidationSurfaceReusedTarget ||
		compiled2.ReusedTargetManifestHash != manifest1.Hash ||
		compiled2.ReusedTargetDocumentHash != StableRuntimeSemanticPlanDocumentHash(doc1) ||
		!reflect.DeepEqual(doc2.Proposals[0].Target, doc1.Proposals[0].Target) {
		t.Fatalf("unexpected compiled reused-target metadata/doc: compiled=%+v doc=%+v", compiled2, doc2)
	}
	if err := compiled2.ValidateWithHistory(&manifest2, &batch2, &doc2, []RuntimeSemanticPlanningGeneration{gen1}); err != nil {
		t.Fatalf("ValidateWithHistory failed: %v", err)
	}

	// Active ledger validate + cold JSON round-trip.
	batch2.DocumentHash = StableRuntimeSemanticPlanDocumentHash(doc2)
	batch2.State = RuntimeSemanticPlanBatchFeasibilityPending
	batch2.Hash = StableRuntimeSemanticPlanBatchHash(batch2)
	ledger2 := RuntimeSemanticPlanningLedger{
		SchemaVersion:         RuntimeSemanticPlanningLedgerSchemaCurrent,
		DefinitionSeedHash:    manifest2.DefinitionSeedHash,
		History:               []RuntimeSemanticPlanningGeneration{gen1},
		Manifest:              &manifest2,
		StablePrefixHash:      "prefix-2",
		LogicalRequestID:      "req-gen-2",
		CoverageOrderDocument: &orderDoc2,
		Document:              &orderDoc2,
		DocumentHash:          StableRuntimeSemanticPlanDocumentHash(orderDoc2),
		Batches:               []RuntimeSemanticPlanBatch{batch2},
		BatchDocuments:        []RuntimeSemanticPlanDocument{doc2},
		CompiledProofBatches:  []RuntimeSemanticCompiledProofBatch{*compiled2},
		ActiveBatchID:         batch2.BatchID,
		NextBatchSequence:     1,
		FeasibilityBatchID:    StableRuntimeSemanticFeasibilityBatchID(manifest2, doc2),
		Phase:                 RuntimeSemanticPlanningFeasibilityRequired,
	}
	if err := ledger2.Validate(); err != nil {
		t.Fatalf("active ledger with reused-target compiled batch failed Validate: %v", err)
	}
	raw, err := json.Marshal(ledger2)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded RuntimeSemanticPlanningLedger
	if err := json.Unmarshal(raw, &reloaded); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.Validate(); err != nil {
		t.Fatalf("cold-reloaded reused-target ledger failed Validate: %v", err)
	}

	// Anti-chaining: compiled batch gen2 cannot serve as sole reuse source for gen3.
	gen2Compiled := RuntimeSemanticPlanningGeneration{
		RetiredAtStateRevision: 20,
		Reason:                 RuntimeSemanticPlanningRetirementCWIReopened,
		ReopenedCoverageIDs:    []common.CoverageWorkItemID{cwi},
		Snapshot:               ledger2.WithoutHistory().CloneRaw(),
	}
	manifest3 := manifest2.Clone()
	manifest3.OwnerCatalogs[0].ObservedRevision = "shell-policy-v3"
	manifest3.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(manifest3.OwnerCatalogs[0])
	manifest3.Hash = StableRuntimeSemanticPlanManifestHash(manifest3)
	batch3 := compiledProofBatchForManifest(manifest3, cwi)
	batch3.RequestLogicalID = "req-gen-3"
	if _, _, chained := CompileRuntimeSingletonProofBatchWithHistory(manifest3, batch3, []RuntimeSemanticPlanningGeneration{gen2Compiled}); chained {
		t.Fatal("reused target chained from already-compiled proof batch")
	}

	// Negative: removed target from current catalog rejects reuse.
	removedTarget := manifest2.Clone()
	removedTarget.OwnerCatalogs[0].TargetRefs = []string{"b_test.go", "c_test.go"}
	removedTarget.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(removedTarget.OwnerCatalogs[0])
	removedTarget.Hash = StableRuntimeSemanticPlanManifestHash(removedTarget)
	if _, _, ok := CompileRuntimeSingletonProofBatchWithHistory(removedTarget, compiledProofBatchForManifest(removedTarget, cwi), []RuntimeSemanticPlanningGeneration{gen1}); ok {
		t.Fatal("reused target missing from current catalog")
	}

	// Negative: changed recipe rejects reuse.
	changedRecipe := manifest2.Clone()
	changedRecipe.OwnerCatalogs[0].ValidationSurfaces[0].ID = "recipe/other"
	changedRecipe.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0].ValidationRecipeID = "recipe/other"
	changedRecipe.OwnerCatalogs[0].ValidationRecipeRefs = []string{"recipe/other"}
	changedRecipe.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(changedRecipe.OwnerCatalogs[0])
	changedRecipe.ProofObligations[0].ValidationProofRequirement.ValidationRecipeID = "recipe/other"
	changedRecipe.Hash = StableRuntimeSemanticPlanManifestHash(changedRecipe)
	if _, _, ok := CompileRuntimeSingletonProofBatchWithHistory(changedRecipe, compiledProofBatchForManifest(changedRecipe, cwi), []RuntimeSemanticPlanningGeneration{gen1}); ok {
		t.Fatal("reused target across recipe change")
	}

	// Negative: changed DeclarationRef rejects reuse.
	changedDecl := manifest2.Clone()
	changedDecl.ProofObligations[0].DeclarationRef = "definition/dodItem/changed"
	changedDecl.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0].DeclarationRef = "definition/dodItem/changed"
	changedDecl.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(changedDecl.OwnerCatalogs[0])
	changedDecl.Hash = StableRuntimeSemanticPlanManifestHash(changedDecl)
	if _, _, ok := CompileRuntimeSingletonProofBatchWithHistory(changedDecl, compiledProofBatchForManifest(changedDecl, cwi), []RuntimeSemanticPlanningGeneration{gen1}); ok {
		t.Fatal("reused target across DeclarationRef change")
	}

	// Negative: manifest with InputReview != nil must NEVER fall into ReusedTarget when gen1 had nil review.
	reviewManifest, _, _, _ := reusedReviewSingletonManifestFixture(t, "package checks\n")
	reviewManifest.OwnerCatalogs[0].TargetRefs = []string{"a_test.go", "b_test.go"}
	reviewManifest.OwnerCatalogs[0].SelectorRefs = []string{"workspace-validation-target"}
	reviewManifest.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(reviewManifest.OwnerCatalogs[0])
	reviewManifest.Hash = StableRuntimeSemanticPlanManifestHash(reviewManifest)
	if _, _, ok := CompileRuntimeSingletonProofBatchWithHistory(reviewManifest, compiledProofBatchForManifest(reviewManifest, reviewManifest.CoverageItems[0].ID), []RuntimeSemanticPlanningGeneration{gen1}); ok {
		t.Fatal("InputReview-required manifest fell back to ReusedTarget")
	}

	// Negative: tampered provenance fails ValidateWithHistory.
	tampered := *compiled2
	tampered.ReusedTargetDocumentHash = "forged-doc-hash"
	if tampered.ValidateWithHistory(&manifest2, &batch2, &doc2, []RuntimeSemanticPlanningGeneration{gen1}) == nil {
		t.Fatal("accepted forged ReusedTargetDocumentHash")
	}
	tamperedManifest := *compiled2
	tamperedManifest.ReusedTargetManifestHash = "forged-manifest-hash"
	if tamperedManifest.ValidateWithHistory(&manifest2, &batch2, &doc2, []RuntimeSemanticPlanningGeneration{gen1}) == nil {
		t.Fatal("accepted forged ReusedTargetManifestHash")
	}
	mixedProvenance := *compiled2
	mixedProvenance.ReusedInputReviewSubjectHash = "unexpected-subject-hash"
	if mixedProvenance.ValidateWithHistory(&manifest2, &batch2, &doc2, []RuntimeSemanticPlanningGeneration{gen1}) == nil {
		t.Fatal("accepted ReusedTarget carrying ReusedInputReviewSubjectHash")
	}

	// Negative: changed ValidationProofRequirement (RequirementHash mismatch) rejects target reuse.
	changedReq := manifest2.Clone()
	reqCopy := changedReq.ProofObligations[0].ValidationProofRequirement.Clone()
	reqCopy.RequiredCheckRefs = append(reqCopy.RequiredCheckRefs, "check-extra")
	changedReq.ProofObligations[0].ValidationProofRequirement = &reqCopy
	newReqHash := StableRuntimeValidationProofRequirementHash(reqCopy)
	changedReq.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0].RequirementHash = newReqHash
	changedReq.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0].RequiredCheckRefs = append(
		changedReq.OwnerCatalogs[0].ValidationSurfaces[0].ProofRequirementBindings[0].RequiredCheckRefs,
		"check-extra",
	)
	changedReq.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(changedReq.OwnerCatalogs[0])
	changedReq.Hash = StableRuntimeSemanticPlanManifestHash(changedReq)
	if _, _, ok := CompileRuntimeSingletonProofBatchWithHistory(changedReq, compiledProofBatchForManifest(changedReq, cwi), []RuntimeSemanticPlanningGeneration{gen1}); ok {
		t.Fatal("reused target across ValidationProofRequirement / RequirementHash change")
	}
}

func TestCompileRuntimeSingletonProofBatchWithCarryoverReviewReuseAndRejectsDrift(t *testing.T) {
	manifest1, orderDoc1, binding1, review1 := reusedReviewSingletonManifestFixture(t, "package checks\nfunc TestOK(t *testing.T) {}\n")
	cwi := manifest1.CoverageItems[0].ID
	batch1 := compiledProofBatchForManifest(manifest1, cwi)
	batch1.CoverageOrderHash = StableRuntimeSemanticPlanCoverageOrderHash(orderDoc1)
	variant1, ok := compileRuntimeSingletonVariantID(manifest1.OwnerCatalogs[0], RuntimeBlockKindManagedValidationSession)
	if !ok {
		t.Fatal("missing singleton variant")
	}
	doc1 := RuntimeSemanticPlanDocument{
		SchemaVersion:            RuntimeSemanticPlanDocumentSchemaCurrent,
		ManifestHash:             manifest1.Hash,
		DefinitionSeedHash:       manifest1.DefinitionSeedHash,
		PlanStep:                 RuntimeSemanticPlanStepProofBatch,
		BatchID:                  batch1.BatchID,
		BatchSequence:            batch1.Sequence,
		BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{cwi},
		Proposals: []RuntimeSemanticProofProposal{{
			CoverageWorkItemID:    cwi,
			OwnerModuleID:         RuntimeModuleShell,
			OperationKind:         RuntimeBlockKindManagedValidationSession,
			OperationVariantID:    variant1,
			Target:                RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"main.go"}},
			RequiredEvidenceKinds: []string{EvidenceKindValidation},
			RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectEphemeralSession},
			ValidationRecipeID:    manifest1.OwnerCatalogs[0].ValidationSurfaces[0].ID,
			DeclarationRef:        RuntimeSemanticCurrentDeclarationRef(manifest1.ProofObligations[0]),
			ValidationInputReview: &review1,
		}},
	}.Normalized()
	if err := doc1.ValidateAgainstManifest(manifest1); err != nil {
		t.Fatalf("source doc1 invalid: %v", err)
	}
	batch1.DocumentHash = StableRuntimeSemanticPlanDocumentHash(doc1)
	batch1.State = RuntimeSemanticPlanBatchFeasibilityPending
	batch1.Hash = StableRuntimeSemanticPlanBatchHash(batch1)

	predSource := RuntimeStateRecord{
		Facts: RuntimeFacts{
			RunID: "run-origin-1",
			Coverage: []RuntimeCoverageItemFact{{
				ID:                  cwi,
				State:               RuntimeCoverageItemStateSatisfied,
				CWIConvergenceState: RuntimeCWIConvergenceStateSettled,
			}},
		},
		SemanticPlanning: RuntimeSemanticPlanningLedger{
			SchemaVersion:      RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:              RuntimeSemanticPlanningSealed,
			DefinitionSeedHash: manifest1.DefinitionSeedHash,
			Manifest:           &manifest1,
			Batches:            []RuntimeSemanticPlanBatch{batch1},
			BatchDocuments:     []RuntimeSemanticPlanDocument{doc1},
			History: []RuntimeSemanticPlanningGeneration{{
				RetiredAtStateRevision: 10,
				Reason:                 RuntimeSemanticPlanningRetirementCatalogRefresh,
				Snapshot: RuntimeSemanticPlanningLedger{
					SchemaVersion:      RuntimeSemanticPlanningLedgerSchemaCurrent,
					Phase:              RuntimeSemanticPlanningSealed,
					DefinitionSeedHash: manifest1.DefinitionSeedHash,
					Manifest:           &manifest1,
					Batches:            []RuntimeSemanticPlanBatch{batch1},
					BatchDocuments:     []RuntimeSemanticPlanDocument{doc1},
				},
			}},
		},
	}
	extracted, ok := ExtractRuntimeCarryoverValidationInputReviewProof(predSource, cwi, manifest1.ProofObligations[0].DeclarationRef)
	if !ok || extracted == nil {
		t.Fatal("expected ExtractRuntimeCarryoverValidationInputReviewProof to extract consistent review")
	}
	if extracted.OriginRunID != "run-origin-1" || extracted.SubjectHash != binding1.InputReview.Hash || extracted.RequirementHash != binding1.RequirementHash {
		t.Fatalf("unexpected extracted carryover review proof: %+v", extracted)
	}
	if RuntimeValidationInputReviewConclusion(review1) != RuntimeValidationInputConsistent {
		t.Fatal("fixture review must be consistent")
	}

	// Build a reopened carried-over CWI row (Active == false!) in Run 2 with NO local SemanticPlanning history.
	coverage := []RuntimeCoverageItemFact{{
		ID:                  cwi,
		State:               RuntimeCoverageItemStateOpen,
		CWIConvergenceState: RuntimeCWIConvergenceStateReopened,
		PredecessorCarryover: &RuntimePredecessorCarryoverProof{
			PredecessorRunID:         "run-origin-1",
			OriginRunID:              "run-origin-1",
			PredecessorStateRevision: 10,
			PredecessorBindingID:     "pred-binding",
			PredecessorBindingHash:   "pred-hash",
			ValidationInputReview:    extracted,
			ReconciliationRequestID:  "req-co-1",
			ReconciliationBatchHash:  "batch-co-1",
			FreshObservationRef:      "obs-co-1",
			VerifiedAtStateRevision:  2,
			Active:                   false,
		},
	}}

	manifest2 := manifest1.Clone()
	manifest2.OwnerCatalogs[0].ObservedRevision = "shell-rev-run-2"
	manifest2.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(manifest2.OwnerCatalogs[0])
	manifest2.Hash = StableRuntimeSemanticPlanManifestHash(manifest2)
	batch2 := compiledProofBatchForManifest(manifest2, cwi)
	doc2, compiled2, compiledOK := CompileRuntimeSingletonProofBatchWithHistoryAndCarryover(manifest2, batch2, nil, coverage)
	if !compiledOK || compiled2 == nil {
		t.Fatal("expected reopened carried-over CWI with identical input bytes to reuse carryover ValidationInputReview")
	}
	if compiled2.Rule != RuntimeSemanticCompiledProofBatchRuleSingletonUniqueDirectValidationSurfaceReusedCarryoverReview ||
		compiled2.ReusedCarryoverOriginRunID != "run-origin-1" ||
		compiled2.ReusedInputReviewSubjectHash != binding1.InputReview.Hash {
		t.Fatalf("unexpected compiled carryover proof batch metadata: %+v", compiled2)
	}
	if err := compiled2.ValidateWithHistory(&manifest2, &batch2, &doc2, nil); err != nil {
		t.Fatalf("compiled2.ValidateWithHistory: %v", err)
	}
	ledger := RuntimeSemanticPlanningLedger{
		SchemaVersion:        RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:                RuntimeSemanticPlanningProofBatchDocumentAccepted,
		DefinitionSeedHash:   manifest2.DefinitionSeedHash,
		Manifest:             &manifest2,
		Batches:              []RuntimeSemanticPlanBatch{batch2},
		BatchDocuments:       []RuntimeSemanticPlanDocument{doc2},
		CompiledProofBatches: []RuntimeSemanticCompiledProofBatch{*compiled2},
	}
	if err := ValidateRuntimeSemanticCarryoverProofBatchProvenance(ledger, coverage); err != nil {
		t.Fatalf("ValidateRuntimeSemanticCarryoverProofBatchProvenance: %v", err)
	}

	// Negative 1: 1-byte change in input_test.go (SubjectHash mismatch) must reject reuse.
	driftedManifest, _, _, _ := reusedReviewSingletonManifestFixture(t, "package checks\nfunc TestOK(t *testing.T) { /* 1 byte drift */ }\n")
	driftedManifest.Hash = StableRuntimeSemanticPlanManifestHash(driftedManifest)
	if _, _, ok := CompileRuntimeSingletonProofBatchWithHistoryAndCarryover(driftedManifest, compiledProofBatchForManifest(driftedManifest, driftedManifest.CoverageItems[0].ID), nil, coverage); ok {
		t.Fatal("expected 1-byte input drift to reject carryover ValidationInputReview reuse")
	}

	// Negative 2: removing carryover review from coverage fails provenance validation.
	noReviewCoverage := []RuntimeCoverageItemFact{coverage[0]}
	noReviewCoverage[0].PredecessorCarryover = nil
	if err := ValidateRuntimeSemanticCarryoverProofBatchProvenance(ledger, noReviewCoverage); err == nil {
		t.Fatal("expected ValidateRuntimeSemanticCarryoverProofBatchProvenance to reject missing carryover review")
	}

	// Negative 3: forged ReusedCarryoverOriginRunID fails carryover provenance validation.
	tampered := *compiled2
	tampered.ReusedCarryoverOriginRunID = "forged-origin"
	tamperedLedger := ledger.Clone()
	tamperedLedger.CompiledProofBatches = []RuntimeSemanticCompiledProofBatch{tampered}
	if err := ValidateRuntimeSemanticCarryoverProofBatchProvenance(tamperedLedger, coverage); err == nil {
		t.Fatal("expected ValidateRuntimeSemanticCarryoverProofBatchProvenance to reject forged ReusedCarryoverOriginRunID")
	}

	// Negative 4: non-consistent review is never extracted.
	badReviewSource := predSource.Clone()
	badReviewSource.SemanticPlanning.BatchDocuments[0].Proposals[0].ValidationInputReview.Checks[0].Conclusion = RuntimeValidationInputConflict
	badActiveBatch := badReviewSource.SemanticPlanning.Batches[0]
	badActiveBatch.DocumentHash = StableRuntimeSemanticPlanDocumentHash(badReviewSource.SemanticPlanning.BatchDocuments[0])
	badReviewSource.SemanticPlanning.Batches[0] = badActiveBatch
	badReviewSource.SemanticPlanning.History[0].Snapshot.BatchDocuments[0].Proposals[0].ValidationInputReview.Checks[0].Conclusion = RuntimeValidationInputConflict
	badBatch := badReviewSource.SemanticPlanning.History[0].Snapshot.Batches[0]
	badBatch.DocumentHash = StableRuntimeSemanticPlanDocumentHash(badReviewSource.SemanticPlanning.History[0].Snapshot.BatchDocuments[0])
	badReviewSource.SemanticPlanning.History[0].Snapshot.Batches[0] = badBatch
	if _, ok := ExtractRuntimeCarryoverValidationInputReviewProof(badReviewSource, cwi, manifest1.ProofObligations[0].DeclarationRef); ok {
		t.Fatal("expected ExtractRuntimeCarryoverValidationInputReviewProof to reject non-consistent review")
	}
}

func TestExtractRuntimeCarryoverValidationInputReviewProofActiveLedgerAndMultiHop(t *testing.T) {
	inputSrc1 := "package checks\nfunc TestOK(t *testing.T) {}\n"
	manifest1, orderDoc1, binding1, review1 := reusedReviewSingletonManifestFixture(t, inputSrc1)
	cwi := manifest1.CoverageItems[0].ID
	declRef := manifest1.ProofObligations[0].DeclarationRef

	makeBatchAndDoc := func(m RuntimeSemanticPlanManifest, orderDoc RuntimeSemanticPlanDocument, rev RuntimeValidationInputReview) (RuntimeSemanticPlanBatch, RuntimeSemanticPlanDocument) {
		batch := compiledProofBatchForManifest(m, cwi)
		batch.CoverageOrderHash = StableRuntimeSemanticPlanCoverageOrderHash(orderDoc)
		variantID, ok := compileRuntimeSingletonVariantID(m.OwnerCatalogs[0], RuntimeBlockKindManagedValidationSession)
		if !ok {
			t.Fatal("missing singleton variant")
		}
		doc := RuntimeSemanticPlanDocument{
			SchemaVersion:            RuntimeSemanticPlanDocumentSchemaCurrent,
			ManifestHash:             m.Hash,
			DefinitionSeedHash:       m.DefinitionSeedHash,
			PlanStep:                 RuntimeSemanticPlanStepProofBatch,
			BatchID:                  batch.BatchID,
			BatchSequence:            batch.Sequence,
			BatchCoverageWorkItemIDs: []common.CoverageWorkItemID{cwi},
			Proposals: []RuntimeSemanticProofProposal{{
				CoverageWorkItemID:    cwi,
				OwnerModuleID:         RuntimeModuleShell,
				OperationKind:         RuntimeBlockKindManagedValidationSession,
				OperationVariantID:    variantID,
				Target:                RuntimeOperationTargetAuthorization{Policy: RuntimeOperationTargetPolicyExactTarget, ExactTargetRefs: []string{"main.go"}},
				RequiredEvidenceKinds: []string{EvidenceKindValidation},
				RequiredEffectScopes:  []RuntimeEffectScope{RuntimeEffectEphemeralSession},
				ValidationRecipeID:    m.OwnerCatalogs[0].ValidationSurfaces[0].ID,
				DeclarationRef:        RuntimeSemanticCurrentDeclarationRef(m.ProofObligations[0]),
				ValidationInputReview: &rev,
			}},
		}.Normalized()
		if err := doc.ValidateAgainstManifest(m); err != nil {
			t.Fatalf("doc.ValidateAgainstManifest: %v", err)
		}
		batch.DocumentHash = StableRuntimeSemanticPlanDocumentHash(doc)
		batch.State = RuntimeSemanticPlanBatchFeasibilityPending
		batch.Hash = StableRuntimeSemanticPlanBatchHash(batch)
		return batch, doc
	}

	batch1, doc1 := makeBatchAndDoc(manifest1, orderDoc1, review1)

	// Case 1: Active top-level ledger ONLY (History == nil) extracts the review.
	activeOnly := RuntimeStateRecord{
		Facts: RuntimeFacts{
			RunID: "run-1",
			Coverage: []RuntimeCoverageItemFact{{
				ID:                  cwi,
				State:               RuntimeCoverageItemStateSatisfied,
				CWIConvergenceState: RuntimeCWIConvergenceStateSettled,
			}},
		},
		SemanticPlanning: RuntimeSemanticPlanningLedger{
			SchemaVersion:      RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:              RuntimeSemanticPlanningSealed,
			DefinitionSeedHash: manifest1.DefinitionSeedHash,
			Manifest:           &manifest1,
			Batches:            []RuntimeSemanticPlanBatch{batch1},
			BatchDocuments:     []RuntimeSemanticPlanDocument{doc1},
		},
	}
	extracted1, ok := ExtractRuntimeCarryoverValidationInputReviewProof(activeOnly, cwi, declRef)
	if !ok || extracted1 == nil || extracted1.OriginRunID != "run-1" || extracted1.SubjectHash != binding1.InputReview.Hash {
		t.Fatalf("Case 1 active-only extraction = (%+v, %t), want OriginRunID=run-1 SubjectHash=%s", extracted1, ok, binding1.InputReview.Hash)
	}

	// Case 2: Active top-level ledger overrides stale History[0].
	inputSrc2 := "package checks\nfunc TestOK(t *testing.T) { /* v2 */ }\n"
	manifest2, orderDoc2, binding2, review2 := reusedReviewSingletonManifestFixture(t, inputSrc2)
	batch2, doc2 := makeBatchAndDoc(manifest2, orderDoc2, review2)
	if binding1.InputReview.Hash == binding2.InputReview.Hash {
		t.Fatal("fixture must produce distinct SubjectHash values")
	}
	activeOverridesHistory := RuntimeStateRecord{
		Facts: RuntimeFacts{
			RunID: "run-2",
			Coverage: []RuntimeCoverageItemFact{{
				ID:                  cwi,
				State:               RuntimeCoverageItemStateSatisfied,
				CWIConvergenceState: RuntimeCWIConvergenceStateSettled,
			}},
		},
		SemanticPlanning: RuntimeSemanticPlanningLedger{
			SchemaVersion:      RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:              RuntimeSemanticPlanningSealed,
			DefinitionSeedHash: manifest2.DefinitionSeedHash,
			Manifest:           &manifest2,
			Batches:            []RuntimeSemanticPlanBatch{batch2},
			BatchDocuments:     []RuntimeSemanticPlanDocument{doc2},
			History: []RuntimeSemanticPlanningGeneration{{
				RetiredAtStateRevision: 10,
				Reason:                 RuntimeSemanticPlanningRetirementCatalogRefresh,
				Snapshot: RuntimeSemanticPlanningLedger{
					SchemaVersion:      RuntimeSemanticPlanningLedgerSchemaCurrent,
					Phase:              RuntimeSemanticPlanningSealed,
					DefinitionSeedHash: manifest1.DefinitionSeedHash,
					Manifest:           &manifest1,
					Batches:            []RuntimeSemanticPlanBatch{batch1},
					BatchDocuments:     []RuntimeSemanticPlanDocument{doc1},
				},
			}},
		},
	}
	extracted2, ok := ExtractRuntimeCarryoverValidationInputReviewProof(activeOverridesHistory, cwi, declRef)
	if !ok || extracted2 == nil || extracted2.OriginRunID != "run-2" || extracted2.SubjectHash != binding2.InputReview.Hash {
		t.Fatalf("Case 2 active-overrides-history extraction = (%+v, %t), want OriginRunID=run-2 SubjectHash=%s", extracted2, ok, binding2.InputReview.Hash)
	}

	// Case 3: 3-hop reopen + new direct LLM review in run-2 (Active == false on carried R1).
	run2WithNewReview := activeOverridesHistory.Clone()
	run2WithNewReview.SemanticPlanning.History = nil
	run2WithNewReview.Facts.Coverage[0].PredecessorCarryover = &RuntimePredecessorCarryoverProof{
		PredecessorRunID:         "run-1",
		OriginRunID:              "run-1",
		PredecessorStateRevision: 10,
		PredecessorBindingID:     "pred-binding-1",
		PredecessorBindingHash:   "pred-hash-1",
		ValidationInputReview:    extracted1,
		ReconciliationRequestID:  "req-co-1",
		ReconciliationBatchHash:  "batch-co-1",
		FreshObservationRef:      "obs-co-1",
		VerifiedAtStateRevision:  2,
		Active:                   false,
	}
	extracted3, ok := ExtractRuntimeCarryoverValidationInputReviewProof(run2WithNewReview, cwi, declRef)
	if !ok || extracted3 == nil || extracted3.OriginRunID != "run-2" || extracted3.SubjectHash != binding2.InputReview.Hash {
		t.Fatalf("Case 3 reopen+new-review extraction = (%+v, %t), want R2 (OriginRunID=run-2, SubjectHash=%s)", extracted3, ok, binding2.InputReview.Hash)
	}

	// Case 4: 3-hop reopen + reused_carryover_review in run-2 (Active == false, only compiled batch in run-2).
	manifestRun2 := manifest1.Clone()
	manifestRun2.OwnerCatalogs[0].ObservedRevision = "shell-rev-run-2"
	manifestRun2.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(manifestRun2.OwnerCatalogs[0])
	manifestRun2.Hash = StableRuntimeSemanticPlanManifestHash(manifestRun2)
	batchRun2 := compiledProofBatchForManifest(manifestRun2, cwi)
	run2CarryoverCoverage := []RuntimeCoverageItemFact{{
		ID:                  cwi,
		State:               RuntimeCoverageItemStateOpen,
		CWIConvergenceState: RuntimeCWIConvergenceStateReopened,
		PredecessorCarryover: &RuntimePredecessorCarryoverProof{
			PredecessorRunID:         "run-1",
			OriginRunID:              "run-1",
			PredecessorStateRevision: 10,
			PredecessorBindingID:     "pred-binding-1",
			PredecessorBindingHash:   "pred-hash-1",
			ValidationInputReview:    extracted1,
			ReconciliationRequestID:  "req-co-1",
			ReconciliationBatchHash:  "batch-co-1",
			FreshObservationRef:      "obs-co-1",
			VerifiedAtStateRevision:  2,
			Active:                   false,
		},
	}}
	docRun2, compiledRun2, ok := CompileRuntimeSingletonProofBatchWithHistoryAndCarryover(manifestRun2, batchRun2, nil, run2CarryoverCoverage)
	if !ok || compiledRun2 == nil {
		t.Fatal("Case 4 expected run-2 to reuse R1 via reused_carryover_review")
	}
	run2CompiledSource := RuntimeStateRecord{
		Facts: RuntimeFacts{
			RunID: "run-2",
			Coverage: []RuntimeCoverageItemFact{{
				ID:                   cwi,
				State:                RuntimeCoverageItemStateSatisfied,
				CWIConvergenceState:  RuntimeCWIConvergenceStateSettled,
				PredecessorCarryover: run2CarryoverCoverage[0].PredecessorCarryover,
			}},
		},
		SemanticPlanning: RuntimeSemanticPlanningLedger{
			SchemaVersion:        RuntimeSemanticPlanningLedgerSchemaCurrent,
			Phase:                RuntimeSemanticPlanningSealed,
			DefinitionSeedHash:   manifestRun2.DefinitionSeedHash,
			Manifest:             &manifestRun2,
			Batches:              []RuntimeSemanticPlanBatch{batchRun2},
			BatchDocuments:       []RuntimeSemanticPlanDocument{docRun2},
			CompiledProofBatches: []RuntimeSemanticCompiledProofBatch{*compiledRun2},
		},
	}
	extracted4, ok := ExtractRuntimeCarryoverValidationInputReviewProof(run2CompiledSource, cwi, declRef)
	if !ok || extracted4 == nil || extracted4.OriginRunID != "run-1" || extracted4.SubjectHash != binding1.InputReview.Hash {
		t.Fatalf("Case 4 reopen+reused_carryover_review extraction = (%+v, %t), want R1 (OriginRunID=run-1)", extracted4, ok)
	}
	run3Proof := &RuntimePredecessorCarryoverProof{
		PredecessorRunID:         "run-2",
		OriginRunID:              "run-2",
		PredecessorStateRevision: 20,
		PredecessorBindingID:     "pred-binding-2",
		PredecessorBindingHash:   "pred-hash-2",
		ValidationInputReview:    extracted4,
		ReconciliationRequestID:  "req-co-2",
		ReconciliationBatchHash:  "batch-co-2",
		FreshObservationRef:      "obs-co-2",
		VerifiedAtStateRevision:  2,
		Active:                   false,
	}
	if err := run3Proof.Validate(); err != nil {
		t.Fatalf("Case 4 run-3 carryover proof with independent review OriginRunID must validate: %v", err)
	}
	run3Coverage := []RuntimeCoverageItemFact{{
		ID:                   cwi,
		State:                RuntimeCoverageItemStateOpen,
		CWIConvergenceState:  RuntimeCWIConvergenceStateReopened,
		PredecessorCarryover: run3Proof,
	}}
	manifestRun3 := manifest1.Clone()
	manifestRun3.OwnerCatalogs[0].ObservedRevision = "shell-rev-run-3"
	manifestRun3.OwnerCatalogs[0].SnapshotID = StableRuntimeOperationAdmissibilitySnapshotID(manifestRun3.OwnerCatalogs[0])
	manifestRun3.Hash = StableRuntimeSemanticPlanManifestHash(manifestRun3)
	batchRun3 := compiledProofBatchForManifest(manifestRun3, cwi)
	docRun3, compiledRun3, ok := CompileRuntimeSingletonProofBatchWithHistoryAndCarryover(manifestRun3, batchRun3, nil, run3Coverage)
	if !ok || compiledRun3 == nil || compiledRun3.ReusedCarryoverOriginRunID != "run-1" {
		t.Fatalf("Case 4 expected run-3 to compile reused_carryover_review with origin run-1, got ok=%t compiled=%+v", ok, compiledRun3)
	}
	run3Ledger := RuntimeSemanticPlanningLedger{
		SchemaVersion:        RuntimeSemanticPlanningLedgerSchemaCurrent,
		Phase:                RuntimeSemanticPlanningProofBatchDocumentAccepted,
		DefinitionSeedHash:   manifestRun3.DefinitionSeedHash,
		Manifest:             &manifestRun3,
		Batches:              []RuntimeSemanticPlanBatch{batchRun3},
		BatchDocuments:       []RuntimeSemanticPlanDocument{docRun3},
		CompiledProofBatches: []RuntimeSemanticCompiledProofBatch{*compiledRun3},
	}
	if err := ValidateRuntimeSemanticCarryoverProofBatchProvenance(run3Ledger, run3Coverage); err != nil {
		t.Fatalf("Case 4 ValidateRuntimeSemanticCarryoverProofBatchProvenance(run-3): %v", err)
	}
}
