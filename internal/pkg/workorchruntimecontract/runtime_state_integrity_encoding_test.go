package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestRuntimeStateIntegrityHashKeepsExactJSONValue(t *testing.T) {
	for _, r := range []RuntimeStateRecord{{}, {Facts: RuntimeFacts{RunID: "literal\n\u2028<原文>&\x00"}}, {ProcessedEventIDs: []string{}}, {ProcessedEventIDs: []string{"", "\n", "原文"}}} {
		body, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(body)
		if got := StableRuntimeStateRecordHash(r); got != "runtime-state-"+hex.EncodeToString(digest[:]) {
			t.Fatal("raw JSON identity changed", got)
		}
		for size := 1; size <= len(body)+1; size *= 2 {
			writer := runtimeJSONValueHashWriter{digest: sha256.New()}
			framed := append(append([]byte{}, body...), '\n')
			for offset := 0; offset < len(framed); offset += size {
				end := min(offset+size, len(framed))
				if _, err := writer.Write(framed[offset:end]); err != nil {
					t.Fatal(err)
				}
			}
			if !writer.hasPending || writer.pending != '\n' || hex.EncodeToString(writer.digest.Sum(nil)) != hex.EncodeToString(digest[:]) {
				t.Fatal("chunking changed original value bytes")
			}
		}
	}
}

func TestRuntimeStateIntegrityHashFixedArchivePreservesOriginalFingerprint(t *testing.T) {
	_, _, runs := runtimeStateConsumerArchive(t)
	for _, run := range runs {
		body, err := json.Marshal(run.RuntimeState)
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(body)
		if StableRuntimeStateRecordHash(run.RuntimeState) != "runtime-state-"+hex.EncodeToString(digest[:]) {
			t.Fatal("complete raw archive fingerprint changed")
		}
	}
}

func TestRuntimeStateIntegrityAndManifestHashPreservePreRequireTargetRefsJSON(t *testing.T) {
	gitContract, ok := RuntimeOperationContractForKind(StepKindGitWrite)
	if !ok {
		t.Fatal("missing git/write contract")
	}
	variants := make([]RuntimeOperationVariantContract, len(gitContract.Variants))
	copy(variants, gitContract.Variants)
	for i := range variants {
		// Pre-e362b0b4a persisted variants had zero RequireTargetRefs and omitted the JSON key.
		variants[i].RequireTargetRefs = false
	}

	op := RuntimeCandidateOperationManifest{
		Kind:                    StepKindGitWrite,
		OwnerModuleID:           RuntimeModuleGit,
		Parameters:              gitContract.Parameters,
		ValueRules:              gitContract.ValueRules,
		ForbiddenParameters:     gitContract.ForbiddenParameters,
		Variants:                variants,
		AllowedOperationFields:  []string{"kind", "parameters", "targetRefs"},
		RequiredOperationFields: []string{"kind", "parameters"},
		Target: RuntimeOperationTargetAuthorization{
			Policy:            RuntimeOperationTargetPolicyExistingOwnerScope,
			OwnerSelectorRefs: []string{"workspace-repository"},
		},
	}
	manifest := RuntimeCandidateContractManifest{
		Revision:                  RuntimeCandidateContractManifestRevision,
		State:                     ConvergenceStateNeedStateChange,
		OperationContractRevision: "operation-contract-prior-binary-0001",
		EffectPolicy:              mustRuntimeConvergenceEffectPolicy(ConvergenceStateNeedStateChange),
		OperationSetPolicy:        runtimeCandidateOperationSetPolicyForState(ConvergenceStateNeedStateChange),
		MaxOperationCount:         RuntimeCandidateOperationMaxCount,
		RequiredTopLevelFields:    []string{"operations"},
		AllowedTopLevelFields:     []string{"operations"},
		ForbiddenTopLevelFields:   []string{"candidate"},
		Operations:                []RuntimeCandidateOperationManifest{op},
	}.Normalized()
	manifest.Hash = StableRuntimeCandidateContractManifestHash(manifest)

	rawVariants, err := json.Marshal(variants)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawVariants), "RequireTargetRefs") {
		t.Fatalf("zero-value variant RequireTargetRefs leaked into JSON bytes: %s", rawVariants)
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}

	baseJSON := `{"Facts":{"WorkspaceID":"ws-historical","RunID":"run-023","DefinitionRevision":"def-1"},"CandidateRequestSessions":[{"LogicalRequestID":"req-1","DocumentKind":"operations","ManifestHash":"` + manifest.Hash + `","CandidateManifest":` + string(rawManifest) + `}]}`
	var decoded RuntimeStateRecord
	if err := json.Unmarshal([]byte(baseJSON), &decoded); err != nil {
		t.Fatal(err)
	}
	reserializedVariants, err := json.Marshal(decoded.CandidateRequestSessions[0].CandidateManifest.Operations[0].Variants)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(reserializedVariants), "RequireTargetRefs") {
		t.Fatalf("decoded historical variants gained RequireTargetRefs on marshal: %s", reserializedVariants)
	}
	reserialized, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(reserialized)
	if got := StableRuntimeStateRecordHash(decoded); got != "runtime-state-"+hex.EncodeToString(digest[:]) {
		t.Fatalf("StableRuntimeStateRecordHash mismatch: got=%s want=runtime-state-%s", got, hex.EncodeToString(digest[:]))
	}
	if err := ValidateRuntimeCandidateContractManifestRawCanonical(*decoded.CandidateRequestSessions[0].CandidateManifest); err != nil {
		t.Fatalf("ValidateRuntimeCandidateContractManifestRawCanonical failed on pre-existing manifest JSON: %v", err)
	}

	withRequireTarget := manifest.Clone()
	withRequireTarget.Operations[0].Variants[1].RequireTargetRefs = true
	if StableRuntimeCandidateContractManifestHash(withRequireTarget) == manifest.Hash {
		t.Fatal("setting variant.RequireTargetRefs=true did not alter StableRuntimeCandidateContractManifestHash")
	}
	rawWithRequireTarget, err := json.Marshal(withRequireTarget)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawWithRequireTarget), `"RequireTargetRefs":true`) {
		t.Fatalf("explicit RequireTargetRefs=true missing from JSON: %s", rawWithRequireTarget)
	}

	const frozenVariantJSON = `{"ID":"add","Discriminators":[{"Name":"operation","EqualsString":"add"}],"RequiredParameters":["pathspecs"],"RequiredNonEmpty":null,"ForbiddenParameters":["message"],"DistinctParameterPairs":null,"ValueRules":null,"CandidateConstraints":null,"EffectScope":"workspace_durable","IdempotencyClass":"safe_to_replay"}`
	var frozenVariant RuntimeOperationVariantContract
	if err := json.Unmarshal([]byte(frozenVariantJSON), &frozenVariant); err != nil {
		t.Fatalf("unmarshal frozen variant JSON: %v", err)
	}
	reEncodedVariant, err := json.Marshal(frozenVariant)
	if err != nil {
		t.Fatalf("marshal frozen variant JSON: %v", err)
	}
	if string(reEncodedVariant) != frozenVariantJSON {
		t.Fatalf("frozen variant JSON drifted:\ngot:  %s\nwant: %s", reEncodedVariant, frozenVariantJSON)
	}
}

func TestRuntimeStateDispatchHistoryHistoricalOperationContractRevisionBoundary(t *testing.T) {
	priorOpRev := "operation-contract-prior-binary-0001"
	dispatch := runtimeDispatchIntrinsicFixture(t, 0)
	dispatch.State = RuntimeDispatchStateCommitted
	dispatch.Transaction.OperationContractRevision = priorOpRev
	dispatch.Transaction.AuthoritySnapshotID = StableAuthoritySnapshotIDForTransaction(dispatch.WorkspaceID, dispatch.RunID, dispatch.Transaction)
	dispatch.ID = StableRuntimeDispatchID(dispatch.Transaction, dispatch.CandidateHash)
	dispatch.OperationExecutions[0].ExecutionKey = StableRuntimeOperationExecutionKey(dispatch.WorkspaceID, dispatch.RunID, dispatch.ID, dispatch.OperationExecutions[0].OperationID)
	dispatch.OperationExecutions[0].AuthorityHash = StableRuntimeOperationExecutionAuthorityHash(dispatch.OperationExecutions[0])
	dispatch.OperationAuthorityHash = StableRuntimeOperationExecutionAuthoritiesHash(dispatch.OperationExecutions)
	dispatch.DispatchAuthorityHash = StableRuntimeDispatchAuthorityHash(dispatch)

	if err := validateRuntimeDispatchHistoryForState(dispatch.WorkspaceID, dispatch.RunID, nil, []RuntimeDispatchRecord{dispatch}, nil, true, priorOpRev); err != nil {
		t.Fatalf("terminal historical dispatch matching run contract revision failed: %v", err)
	}
	if err := validateRuntimeDispatchHistoryForState(dispatch.WorkspaceID, dispatch.RunID, nil, []RuntimeDispatchRecord{dispatch}, nil, true, "operation-contract-different-0002"); err == nil || !strings.Contains(err.Error(), "does not match terminal run contract revision") {
		t.Fatalf("mismatched terminal run contract revision was not rejected: %v", err)
	}
	if err := validateRuntimeDispatchHistoryForState(dispatch.WorkspaceID, dispatch.RunID, nil, []RuntimeDispatchRecord{dispatch}, nil, false, priorOpRev); err == nil || !strings.Contains(err.Error(), "operation contract revision mismatch") {
		t.Fatalf("non-terminal historical dispatch unexpectedly passed: %v", err)
	}
	if err := ValidateRuntimeDispatchHistoryShape(dispatch.WorkspaceID, dispatch.RunID, nil, []RuntimeDispatchRecord{dispatch}); err == nil || !strings.Contains(err.Error(), "operation contract revision mismatch") {
		t.Fatalf("ValidateRuntimeDispatchHistoryShape accepted prior contract revision: %v", err)
	}
	active := dispatch.Clone()
	active.State = RuntimeDispatchStateSealed
	if err := validateRuntimeDispatchHistoryForState(dispatch.WorkspaceID, dispatch.RunID, &active, nil, nil, true, priorOpRev); err == nil || !strings.Contains(err.Error(), "operation contract revision mismatch") {
		t.Fatalf("active dispatch with prior contract revision unexpectedly passed: %v", err)
	}

	baseState := RuntimeStateRecord{
		Facts: RuntimeFacts{
			WorkspaceID: dispatch.WorkspaceID,
			RunID:       dispatch.RunID,
			Activation: RuntimeActivationContext{
				ExecutionContract: RuntimeExecutionContract{
					OperationContractRevision: priorOpRev,
				},
			},
		},
		CompletedDispatches: []RuntimeDispatchRecord{dispatch},
	}
	nonTerminalStray := baseState.Clone()
	nonTerminalStray.Decision = RuntimeDecision{
		State:    ConvergenceStateNeedStateChange,
		Terminal: &RuntimeTerminalDecision{Code: "stray", Summary: "stray"},
	}
	if err := ValidateRuntimeDispatchHistoryForState(nonTerminalStray); err == nil || !strings.Contains(err.Error(), "operation contract revision mismatch") {
		t.Fatalf("non-terminal state with stray Decision.Terminal unexpectedly allowed prior contract revision: %v", err)
	}

	terminalFailed := baseState.Clone()
	terminalFailed.Decision = RuntimeDecision{
		State:    ConvergenceStateFailed,
		Terminal: &RuntimeTerminalDecision{Code: "failed", Summary: "failed"},
	}
	if err := ValidateRuntimeDispatchHistoryForState(terminalFailed); err != nil {
		t.Fatalf("terminal failed state rejected prior contract revision: %v", err)
	}

	terminated := baseState.Clone()
	terminated.Termination = &RuntimeTerminationRecord{
		Kind:        RuntimeTerminationCancelled,
		RequestedBy: "user",
		Reason:      "terminated",
		Revision:    1,
	}
	if err := ValidateRuntimeDispatchHistoryForState(terminated); err != nil {
		t.Fatalf("termination-recorded state rejected prior contract revision: %v", err)
	}

	terminatedWithActive := terminated.Clone()
	terminatedWithActive.ActiveDispatch = &active
	if err := ValidateRuntimeDispatchHistoryForState(terminatedWithActive); err == nil || !strings.Contains(err.Error(), "operation contract revision mismatch") {
		t.Fatalf("terminal state with active dispatch unexpectedly allowed prior contract revision: %v", err)
	}
}
