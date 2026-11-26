package orchestrator

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/muidea/workorch/internal/modules/kernel/orchestrator/biz/runtime"
	"github.com/muidea/workorch/internal/pkg/repository/memory"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestSM3StrictNullCandidateAdmitsLosslesslyAndRejectsRequiredNull(t *testing.T) {
	ctx := context.Background()
	contents := memory.NewArtifactContinuationRepository()
	state := &inMemoryRuntimeStateRepository{}
	owner := newRuntimeTestOwnerWithEvidence(RuntimeEvidenceRepositories{ArtifactContinuations: contents})
	if err := owner.ConfigureRuntimeRepository(state); err != nil {
		t.Fatal(err)
	}
	initialized, err := owner.InitializeRuntime(ctx, runtimeCandidateSealExactFileEditFacts(t, "target.txt"), runtimeDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	initial := runtimeTestPersistSealedSemanticAuthority(t, ctx, state, initialized)
	var snapshotPrerequisite runtimecontract.RuntimePrerequisite
	for _, pending := range initial.Facts.Prerequisites.Pending {
		if pending.Kind == runtimecontract.PrerequisiteKindTargetSnapshot && pending.OwnerModuleID == runtimecontract.RuntimeModuleFile && pending.SubjectRef == "target.txt" {
			snapshotPrerequisite = pending
			break
		}
	}
	if snapshotPrerequisite.ID == "" {
		t.Fatal("missing File target-snapshot prerequisite")
	}
	const beforeContent = "hello old\n"
	beforeSum := sha256.Sum256([]byte(beforeContent))
	snapshot := runtimecontract.TargetSnapshot{
		TargetRef:    "target.txt",
		Content:      beforeContent,
		ContentHash:  hex.EncodeToString(beforeSum[:]),
		ContentState: runtimecontract.SnapshotContentStateComplete,
	}
	observation := runtimecontract.RuntimePrerequisiteObservation{
		PrerequisiteID: snapshotPrerequisite.ID, Kind: snapshotPrerequisite.Kind, OwnerModuleID: snapshotPrerequisite.OwnerModuleID,
		ContentHash: snapshot.ContentHash,
		Dependencies: []runtimecontract.RuntimeFreshnessDependency{{
			Domain: runtimecontract.RuntimeResourceWorkspaceTarget, OwnerModuleID: runtimecontract.RuntimeModuleFile,
			SubjectRef: snapshot.TargetRef, Revision: snapshot.ContentHash,
		}},
	}
	observation.ObservationID = runtimecontract.StableRuntimePrerequisiteObservationID(observation)
	initial, err = owner.CommitRuntimePrerequisite(ctx, initial.Facts.WorkspaceID, initial.Facts.RunID, runtime.PrerequisiteResult{
		PrerequisiteID: snapshotPrerequisite.ID, TargetSnapshot: &snapshot, Observation: &observation,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := runtimecontract.BuildRuntimeCandidateContractManifest(
		initial.Decision,
		runtimecontract.RuntimeCandidateManifestOwnerFactsFromResources(initial.Facts.Resources),
	)
	if err != nil {
		t.Fatalf("build candidate manifest: %v", err)
	}
	if len(manifest.Operations) == 0 || len(manifest.Operations[0].BindingAuthorizations) == 0 || len(manifest.Operations[0].BindingAuthorizations[0].AllowedBindingRefs) == 0 {
		t.Fatalf("expected allowed binding ref on sealed manifest: %+v", manifest.Operations)
	}
	module := newTestBiz(owner, nil, nil)

	// Case 1: Strict schema payload with explicit null inapplicable fields + 3-null parameter siblings seals cleanly without raw-byte rewrite.
	prepared, session, err := owner.EnsureRuntimeCandidateRequestSession(ctx, initial.Facts.WorkspaceID, initial.Facts.RunID, "stable-prefix", manifest.Hash, "")
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := owner.MarkRuntimeCandidateRequestSubmitted(ctx, prepared.Facts.WorkspaceID, prepared.Facts.RunID, session.LogicalRequestID, 1, "physical-strict-ok")
	if err != nil {
		t.Fatal(err)
	}
	strictOKDoc := []byte(`{"operations":[{"requiredOperationRef":null,"kind":"file/edit","bindingRefs":null,"targetRefs":null,"parameters":[{"name":"oldText","string":"hello old\n","integer":null,"boolean":null,"stringList":null},{"name":"newText","string":"hello new\n","integer":null,"boolean":null,"stringList":null},{"name":"baseHash","string":"` + snapshot.ContentHash + `","integer":null,"boolean":null,"stringList":null}]}]}`)
	wantSum := sha256.Sum256(strictOKDoc)
	completed, _, _, err := module.persistAndCompleteRuntimeCandidateRequestDocument(ctx, submitted, session.LogicalRequestID, 1, "physical-strict-ok", strictOKDoc)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := loadCompletedRuntimeCandidateRequestDocument(ctx, contents, completed, session.LogicalRequestID)
	if err != nil || !bytes.Equal(stored, strictOKDoc) {
		t.Fatalf("raw strict carrier document altered: err=%v", err)
	}
	gotSum := sha256.Sum256(stored)
	if hex.EncodeToString(gotSum[:]) != hex.EncodeToString(wantSum[:]) {
		t.Fatal("raw SHA256 drifted")
	}
	admittedAgg, candidate, accepted, err := module.admitRuntimeCompletedCandidateDocument(ctx, completed, manifest, session.LogicalRequestID, 0)
	if err != nil || !accepted || candidate.StateChange == nil || len(candidate.StateChange.Operations) != 1 || len(admittedAgg.CandidateAttempts) != 1 {
		t.Fatalf("SM-3 rejected valid strict-null candidate: accepted=%t err=%v candidate=%+v attempts=%+v", accepted, err, candidate, admittedAgg.CandidateAttempts)
	}

	// Case 2: Required parameters=null is rejected by SM-3 and records typed correction observation while leaving raw bytes intact.
	t.Run("required null produces correction witness", func(t *testing.T) {
		state2 := &inMemoryRuntimeStateRepository{}
		contents2 := memory.NewArtifactContinuationRepository()
		owner2 := newRuntimeTestOwnerWithEvidence(RuntimeEvidenceRepositories{ArtifactContinuations: contents2})
		if err := owner2.ConfigureRuntimeRepository(state2); err != nil {
			t.Fatal(err)
		}
		init2, err := owner2.InitializeRuntime(ctx, runtimeCandidateSealExactFileEditFacts(t, "target.txt"), runtimeDefinition(), nil)
		if err != nil {
			t.Fatal(err)
		}
		init2 = runtimeTestPersistSealedSemanticAuthority(t, ctx, state2, init2)
		init2, err = owner2.CommitRuntimePrerequisite(ctx, init2.Facts.WorkspaceID, init2.Facts.RunID, runtime.PrerequisiteResult{
			PrerequisiteID: snapshotPrerequisite.ID, TargetSnapshot: &snapshot, Observation: &observation,
		})
		if err != nil {
			t.Fatal(err)
		}
		module2 := newTestBiz(owner2, nil, nil)
		prep2, sess2, err := owner2.EnsureRuntimeCandidateRequestSession(ctx, init2.Facts.WorkspaceID, init2.Facts.RunID, "stable-prefix", manifest.Hash, "")
		if err != nil {
			t.Fatal(err)
		}
		sub2, err := owner2.MarkRuntimeCandidateRequestSubmitted(ctx, prep2.Facts.WorkspaceID, prep2.Facts.RunID, sess2.LogicalRequestID, 1, "physical-strict-bad")
		if err != nil {
			t.Fatal(err)
		}
		badDoc := []byte(`{"operations":[{"requiredOperationRef":null,"kind":"file/edit","bindingRefs":null,"targetRefs":null,"parameters":null}]}`)
		comp2, _, _, err := module2.persistAndCompleteRuntimeCandidateRequestDocument(ctx, sub2, sess2.LogicalRequestID, 1, "physical-strict-bad", badDoc)
		if err != nil {
			t.Fatal(err)
		}
		rejectedAgg, _, accepted2, err2 := module2.admitRuntimeCompletedCandidateDocument(ctx, comp2, manifest, sess2.LogicalRequestID, 0)
		if err2 != nil || accepted2 {
			t.Fatalf("expected clean rejection without internal error: accepted=%t err=%v", accepted2, err2)
		}
		if len(rejectedAgg.CandidateAttempts) == 0 || rejectedAgg.CandidateAttempts[0].Correction == nil ||
			rejectedAgg.CandidateAttempts[0].Failure == nil ||
			rejectedAgg.CandidateAttempts[0].Failure.Diagnostic == nil ||
			rejectedAgg.CandidateAttempts[0].Failure.Diagnostic.Path != "$.operations[0].parameters" ||
			rejectedAgg.CandidateAttempts[0].Failure.Diagnostic.Actual != "null" {
			t.Fatalf("missing exact SM-3 null failure diagnostic / correction: attempts=%+v", rejectedAgg.CandidateAttempts)
		}
		storedBad, err := loadCompletedRuntimeCandidateRequestDocument(ctx, contents2, comp2, sess2.LogicalRequestID)
		if err != nil || !bytes.Equal(storedBad, badDoc) {
			t.Fatalf("SM-3 mutated rejected raw carrier bytes: err=%v", err)
		}
	})
}
