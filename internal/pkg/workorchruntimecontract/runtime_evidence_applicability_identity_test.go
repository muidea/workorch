package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/muidea/workorch/internal/pkg/common"
)

func applicabilityIdentityObservation(revision uint64, version string) RuntimeEvidenceApplicabilityObservation {
	set := (RuntimeOwnerRevisionSet{DefinitionRevision: "definition", Entries: []RuntimeOwnerRevisionRef{{OwnerKind: "capability", OwnerInstanceID: "owner/ws", ResourceKind: "content", ResourceID: "target", Revision: version, DependencyHash: "selector"}}}).WithHash()
	request := (RuntimeEvidenceApplicabilityRequest{ProtocolRef: RuntimeEvidenceApplicabilityObservationV1, IssuedAtStateRevision: revision, EvidenceRevision: "1", SourceEvidenceID: "evidence", SourceEvidenceHash: "fact-hash", SourceReceiptHash: "receipt-hash", DispatchID: "dispatch", OperationID: "operation"}).WithID()
	return RuntimeEvidenceApplicabilityObservation{Request: request, RecordedAtStateRevision: revision + 1, CurrentDependencies: &set}
}

func TestEvidenceApplicabilityIdentityDoesNotGrantNoProgressResetForRepeatedQuery(t *testing.T) {
	original := applicabilityIdentityObservation(10, "original")
	repeated := applicabilityIdentityObservation(20, "original")
	before := original.CloneRaw()
	hash := StableRuntimeEvidenceApplicabilitySemanticHash([]RuntimeEvidenceApplicabilityObservation{original})
	if hash == "" || hash != StableRuntimeEvidenceApplicabilitySemanticHash([]RuntimeEvidenceApplicabilityObservation{original, repeated}) {
		t.Fatal("identical owner bytes granted fresh equivalent authority")
	}
	changed := applicabilityIdentityObservation(30, "changed")
	changedHash := StableRuntimeEvidenceApplicabilitySemanticHash([]RuntimeEvidenceApplicabilityObservation{original, changed})
	if changedHash == hash || changedHash != StableRuntimeEvidenceApplicabilitySemanticHash([]RuntimeEvidenceApplicabilityObservation{changed, original, repeated}) {
		t.Fatal("distinct owner result was lost or ordering reset equivalent authority")
	}
	if changedHash != StableRuntimeEvidenceApplicabilitySemanticHash([]RuntimeEvidenceApplicabilityObservation{original, changed, repeated}) {
		t.Fatal("restoration erased the stale original source")
	}
	if !reflect.DeepEqual(before, original) || StableRuntimeEvidenceApplicabilitySemanticHash(nil) != "" {
		t.Fatal("identity mutated raw source or changed legacy empty authority")
	}
}

func TestHistoricalEffectObservationDoesNotChangeCurrentResourceAuthority(t *testing.T) {
	ordinary := applicabilityIdentityObservation(10, "ordinary-current")
	historical := applicabilityIdentityObservation(20, "obsolete-postimage")
	historical.Request.PurposeRef = RuntimeHistoricalEffectProofV1
	historical.Request = historical.Request.WithID()
	before := historical.CloneRaw()
	if historical.ValidateRaw() != nil || StableRuntimeEvidenceApplicabilitySemanticHash([]RuntimeEvidenceApplicabilityObservation{historical}) != "" ||
		StableRuntimeEvidenceApplicabilitySemanticHash([]RuntimeEvidenceApplicabilityObservation{ordinary, historical}) != StableRuntimeEvidenceApplicabilitySemanticHash([]RuntimeEvidenceApplicabilityObservation{ordinary}) {
		t.Fatal("audit-only old effect changed current authority/no-progress identity")
	}
	changed := historical.CloneRaw()
	changed.CurrentDependencies.Entries[0].Revision = "later-actual-bytes"
	*changed.CurrentDependencies = changed.CurrentDependencies.WithHash()
	if StableRuntimeEvidenceApplicabilitySemanticHash([]RuntimeEvidenceApplicabilityObservation{historical, changed}) != "" || !reflect.DeepEqual(before, historical) {
		t.Fatal("historical read drift became current authority or rewrote its original sample")
	}
	// A purpose label cannot suppress an ordinary source: independent admission
	// must reject it even after all request identities are recomputed.
	fact := historicalEffectPurposeFixture()
	ordinaryFact := fact
	ordinaryFact.ApplicabilityDependencies = CloneRuntimeEvidenceApplicabilityDependencies(fact.ApplicabilityDependencies)
	ordinaryFact.ApplicabilityDependencies.ProtocolRef = RuntimeEvidenceApplicabilityDependenciesProtocol
	ordinaryFact.ApplicabilityDependencies.PurposeRef = ""
	ordinaryFact.ApplicabilityDependencies.OwnerModuleID = ""
	ordinaryFact.ApplicabilityDependencies.OperationKind = ""
	ordinaryFact.ApplicabilityDependencies.OwnerContractRef = ""
	ordinaryFact.DispatchID, ordinaryFact.OperationID, ordinaryFact.Revision = historical.Request.DispatchID, historical.Request.OperationID, historical.Request.EvidenceRevision
	historical.Request.SourceEvidenceID = ordinaryFact.ID
	historical.Request.SourceEvidenceHash = StableRuntimeEvidenceFactHash(ordinaryFact)
	historical.Request = historical.Request.WithID()
	if err := ValidateRuntimeEvidenceApplicabilityObservationSource(historical, RuntimeFacts{Evidence: EvidenceLedger{Accepted: []EvidenceFact{ordinaryFact}}}, nil); err == nil || err.Error() != "evidence applicability request differs from original receipt purpose" {
		t.Fatalf("independent source admission did not reject forged purpose before receipt lookup: %v", err)
	}
}

func TestAssessmentApplicabilityHistoricalPrefixExcludesFutureSameEvidenceRevision(t *testing.T) {
	item := RuntimeCoverageItem{ID: "cwi", SliceID: "slice", SourceScope: "dodItem", SourceID: "dod", TargetText: "original criterion"}
	first, future := applicabilityIdentityObservation(10, "original"), applicabilityIdentityObservation(30, "changed")
	facts := RuntimeFacts{DefinitionSeed: RuntimeDefinitionSeed{CoverageItems: []RuntimeCoverageItem{item}}, DefinitionFocuses: []RuntimeDefinitionFocus{{ID: "definition-focus", SliceID: item.SliceID, AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText, CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}, RequiredEvidenceKinds: []string{EvidenceKindValidation}, EvidenceDeclarationRef: CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID)}}}
	dispatch := RuntimeDispatchRecord{ID: "invalidated-assessment", State: RuntimeDispatchStateInvalidated, Transaction: AuthorityTransaction{FocusID: "focus", EvidenceRevision: "1"}, Candidate: RuntimeCandidate{Assessment: &AssessmentCandidate{FocusID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}}}, AssessmentAuthorityInput: &RuntimeAssessmentAuthorityInput{SourceSliceID: item.SliceID, SourceScope: item.SourceScope, SourceID: item.SourceID, SourceText: item.TargetText}}
	for _, withOriginalObservation := range []bool{false, true} {
		original := dispatch.Clone()
		var prefix []RuntimeEvidenceApplicabilityObservation
		if withOriginalObservation {
			prefix = []RuntimeEvidenceApplicabilityObservation{first.CloneRaw()}
			original.AssessmentAuthorityInput.ApplicabilityObservationCount = len(prefix)
			original.AssessmentAuthorityInput.ApplicabilityObservationPrefixHash = StableRuntimeEvidenceApplicabilityPrefixHash(prefix)
		}
		original.AssessmentAuthorityInput.AuthorityInput.ApplicabilityObservationHash = StableRuntimeEvidenceApplicabilitySemanticHash(prefix)
		facts.EvidenceApplicabilityObservations = CloneRuntimeEvidenceApplicabilityObservations(prefix)
		facts.EvidenceApplicabilityObservations = append(facts.EvidenceApplicabilityObservations, future)
		if err := ValidateRuntimeAssessmentAuthoritySources(facts, nil, []RuntimeDispatchRecord{original}); err != nil {
			t.Fatalf("future observation rewrote historical assessment cutoff: %v", err)
		}
		for _, name := range []string{"include_future", "omit_original", "replace_original", "tamper_prefix_hash"} {
			changed := original.Clone()
			changedFacts := facts
			changedFacts.EvidenceApplicabilityObservations = CloneRuntimeEvidenceApplicabilityObservations(facts.EvidenceApplicabilityObservations)
			switch name {
			case "include_future":
				changed.AssessmentAuthorityInput.ApplicabilityObservationCount = len(changedFacts.EvidenceApplicabilityObservations)
				changed.AssessmentAuthorityInput.ApplicabilityObservationPrefixHash = StableRuntimeEvidenceApplicabilityPrefixHash(changedFacts.EvidenceApplicabilityObservations)
			case "omit_original":
				if !withOriginalObservation {
					continue
				}
				changed.AssessmentAuthorityInput.ApplicabilityObservationCount = 0
				changed.AssessmentAuthorityInput.ApplicabilityObservationPrefixHash = ""
			case "replace_original":
				if !withOriginalObservation {
					continue
				}
				changedFacts.EvidenceApplicabilityObservations[0] = future.CloneRaw()
			case "tamper_prefix_hash":
				if !withOriginalObservation {
					changed.AssessmentAuthorityInput.ApplicabilityObservationPrefixHash = "unexpected"
				} else {
					changed.AssessmentAuthorityInput.ApplicabilityObservationPrefixHash = "forged"
				}
			}
			if err := ValidateRuntimeAssessmentAuthoritySources(changedFacts, nil, []RuntimeDispatchRecord{changed}); err == nil {
				t.Fatalf("%s bypassed original sealed authority", name)
			}
		}
	}
}

func TestStableRuntimeEvidenceApplicabilitySemanticHashMatchesJSONMarshal(t *testing.T) {
	oracle := func(values []RuntimeEvidenceApplicabilityObservation) string {
		if len(values) == 0 {
			return ""
		}
		type result struct {
			EvidenceID          common.EvidenceRecordID
			EvidenceHash        string
			ReceiptHash         string
			Missing             bool
			CurrentDependencies *RuntimeOwnerRevisionSet
		}
		unique := make(map[string]struct{}, len(values))
		for _, observation := range values {
			if observation.Request.PurposeRef == RuntimeHistoricalEffectProofV1 {
				continue
			}
			body, _ := json.Marshal(result{observation.Request.SourceEvidenceID, observation.Request.SourceEvidenceHash, observation.Request.SourceReceiptHash, observation.Missing, observation.CurrentDependencies})
			unique[string(body)] = struct{}{}
		}
		if len(unique) == 0 {
			return ""
		}
		keys := make([]string, 0, len(unique))
		for key := range unique {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		h := sha256.New()
		writeHashString(h, "evidence-applicability-semantic/v1")
		for _, key := range keys {
			writeHashString(h, key)
		}
		return hex.EncodeToString(h.Sum(nil))
	}

	nilEntriesObs := RuntimeEvidenceApplicabilityObservation{
		Request: RuntimeEvidenceApplicabilityRequest{SourceEvidenceID: "e-nil", SourceEvidenceHash: "eh1", SourceReceiptHash: "rh1"},
		CurrentDependencies: &RuntimeOwnerRevisionSet{
			DefinitionRevision: "d1", Entries: nil, SetHash: "s1",
		},
	}
	emptyEntriesObs := RuntimeEvidenceApplicabilityObservation{
		Request: RuntimeEvidenceApplicabilityRequest{SourceEvidenceID: "e-empty", SourceEvidenceHash: "eh2", SourceReceiptHash: "rh2"},
		CurrentDependencies: &RuntimeOwnerRevisionSet{
			DefinitionRevision: "d2", Entries: []RuntimeOwnerRevisionRef{}, SetHash: "s2",
		},
	}
	nilDepsObs := RuntimeEvidenceApplicabilityObservation{
		Request: RuntimeEvidenceApplicabilityRequest{SourceEvidenceID: "e-nodeps", SourceEvidenceHash: "eh3", SourceReceiptHash: "rh3"},
		Missing: true,
	}
	specialCharsObs := RuntimeEvidenceApplicabilityObservation{
		Request: RuntimeEvidenceApplicabilityRequest{SourceEvidenceID: `e-"<>&\n中文`, SourceEvidenceHash: "eh4", SourceReceiptHash: "rh4"},
		CurrentDependencies: &RuntimeOwnerRevisionSet{
			DefinitionRevision: "d<4>",
			Entries: []RuntimeOwnerRevisionRef{
				{OwnerKind: "file", OwnerInstanceID: "ws\"1", ResourceKind: "k", ResourceID: "a&b.go", SnapshotID: "s", Revision: "1\n", Fence: 9, DependencyHash: "dh"},
			},
			SetHash: "s4",
		},
	}
	historicalObs := RuntimeEvidenceApplicabilityObservation{
		Request: RuntimeEvidenceApplicabilityRequest{SourceEvidenceID: "e-hist", PurposeRef: RuntimeHistoricalEffectProofV1},
	}

	cases := [][]RuntimeEvidenceApplicabilityObservation{
		nil,
		{},
		{historicalObs},
		{nilDepsObs},
		{nilEntriesObs, emptyEntriesObs, nilDepsObs, specialCharsObs, historicalObs},
	}
	for i, tc := range cases {
		if got, want := StableRuntimeEvidenceApplicabilitySemanticHash(tc), oracle(tc); got != want {
			t.Fatalf("case %d semantic hash mismatch: got %q want %q", i, got, want)
		}
	}
	if hNil, hEmpty := StableRuntimeEvidenceApplicabilitySemanticHash([]RuntimeEvidenceApplicabilityObservation{nilEntriesObs}), StableRuntimeEvidenceApplicabilitySemanticHash([]RuntimeEvidenceApplicabilityObservation{emptyEntriesObs}); hNil == hEmpty {
		t.Fatal("nil vs empty Entries collapsed")
	}
}

func TestStableRuntimeEvidenceApplicabilityPrefixHashDeterminismAndSensitivity(t *testing.T) {
	if StableRuntimeEvidenceApplicabilityPrefixHash(nil) != "" || StableRuntimeEvidenceApplicabilityPrefixHash([]RuntimeEvidenceApplicabilityObservation{}) != "" {
		t.Fatal("empty observation prefix must hash to empty string")
	}
	base := applicabilityIdentityObservation(10, "v1")
	second := applicabilityIdentityObservation(20, "v1")
	baseHash := StableRuntimeEvidenceApplicabilityPrefixHash([]RuntimeEvidenceApplicabilityObservation{base})
	if baseHash == "" || baseHash != StableRuntimeEvidenceApplicabilityPrefixHash([]RuntimeEvidenceApplicabilityObservation{base.CloneRaw()}) {
		t.Fatal("prefix hash is not deterministic")
	}
	pairHash := StableRuntimeEvidenceApplicabilityPrefixHash([]RuntimeEvidenceApplicabilityObservation{base, second})
	if pairHash == baseHash || pairHash == StableRuntimeEvidenceApplicabilityPrefixHash([]RuntimeEvidenceApplicabilityObservation{second, base}) {
		t.Fatal("prefix hash ignored count or order")
	}
	nilEntries := RuntimeEvidenceApplicabilityObservation{
		Request:             base.Request,
		CurrentDependencies: &RuntimeOwnerRevisionSet{DefinitionRevision: "d", Entries: nil, SetHash: "s"},
	}
	emptyEntries := RuntimeEvidenceApplicabilityObservation{
		Request:             base.Request,
		CurrentDependencies: &RuntimeOwnerRevisionSet{DefinitionRevision: "d", Entries: []RuntimeOwnerRevisionRef{}, SetHash: "s"},
	}
	missingObs := RuntimeEvidenceApplicabilityObservation{Request: base.Request, Missing: true}
	if StableRuntimeEvidenceApplicabilityPrefixHash([]RuntimeEvidenceApplicabilityObservation{nilEntries}) ==
		StableRuntimeEvidenceApplicabilityPrefixHash([]RuntimeEvidenceApplicabilityObservation{emptyEntries}) {
		t.Fatal("prefix hash collapsed nil vs empty dependency entries")
	}
	if StableRuntimeEvidenceApplicabilityPrefixHash([]RuntimeEvidenceApplicabilityObservation{missingObs}) ==
		StableRuntimeEvidenceApplicabilityPrefixHash([]RuntimeEvidenceApplicabilityObservation{nilEntries}) {
		t.Fatal("prefix hash collapsed missing vs non-nil CurrentDependencies")
	}
	mutations := []func(*RuntimeEvidenceApplicabilityObservation){
		func(o *RuntimeEvidenceApplicabilityObservation) { o.Request.IssuedAtStateRevision++ },
		func(o *RuntimeEvidenceApplicabilityObservation) { o.Request.ReconciliationRequestHash = "gen-2" },
		func(o *RuntimeEvidenceApplicabilityObservation) {
			o.Request.PurposeRef = RuntimeHistoricalEffectProofV1
		},
		func(o *RuntimeEvidenceApplicabilityObservation) { o.RecordedAtStateRevision++ },
		func(o *RuntimeEvidenceApplicabilityObservation) { o.CurrentDependencies.Entries[0].Fence++ },
		func(o *RuntimeEvidenceApplicabilityObservation) { o.CurrentDependencies.Entries[0].Revision = "v2" },
		func(o *RuntimeEvidenceApplicabilityObservation) { o.CurrentDependencies.SetHash = "other-set" },
	}
	for i, mutate := range mutations {
		mutated := base.CloneRaw()
		mutate(&mutated)
		if StableRuntimeEvidenceApplicabilityPrefixHash([]RuntimeEvidenceApplicabilityObservation{mutated}) == baseHash {
			t.Fatalf("mutation %d did not alter applicability prefix hash", i)
		}
	}
	hist := base.CloneRaw()
	hist.Request.PurposeRef = RuntimeHistoricalEffectProofV1
	hist.Request = hist.Request.WithID()
	obsSeq := []RuntimeEvidenceApplicabilityObservation{base, hist, second, base}
	needed := map[int]struct{}{1: {}, 2: {}, 3: {}, 4: {}}
	checkpoints := computeRuntimeEvidenceApplicabilityPrefixCheckpoints(obsSeq, needed)
	if checkpoints.firstInvalidErr != nil {
		t.Fatalf("checkpoint computation unexpected error: %v", checkpoints.firstInvalidErr)
	}
	for k := 1; k <= len(obsSeq); k++ {
		if got, want := checkpoints.prefixHashes[k], StableRuntimeEvidenceApplicabilityPrefixHash(obsSeq[:k]); got != want {
			t.Fatalf("checkpoint k=%d prefixHash mismatch: got %q want %q", k, got, want)
		}
		if got, want := checkpoints.semanticHashes[k], StableRuntimeEvidenceApplicabilitySemanticHash(obsSeq[:k]); got != want {
			t.Fatalf("checkpoint k=%d semanticHash mismatch: got %q want %q", k, got, want)
		}
	}
}

func TestAssessmentAuthorityPrefixScaleIsCompactAndDetectsMidPrefixTampering(t *testing.T) {
	item := RuntimeCoverageItem{ID: "cwi", SliceID: "slice", SourceScope: "dodItem", SourceID: "dod", TargetText: "original criterion"}
	entries := make([]RuntimeOwnerRevisionRef, 12)
	for i := range entries {
		entries[i] = RuntimeOwnerRevisionRef{
			OwnerKind: "capability", OwnerInstanceID: "blocks/shell/ws", ResourceKind: "workspace_target",
			ResourceID: fmt.Sprintf("pkg/file-%02d.go", i), Revision: "rev", DependencyHash: "dep-hash",
		}
	}
	set := (RuntimeOwnerRevisionSet{DefinitionRevision: "definition", Entries: entries}).WithHash()
	observations := make([]RuntimeEvidenceApplicabilityObservation, 0, 2000)
	for i := 0; i < 2000; i++ {
		rev := uint64(10 + i*2)
		req := (RuntimeEvidenceApplicabilityRequest{
			ProtocolRef: RuntimeEvidenceApplicabilityObservationV1, IssuedAtStateRevision: rev,
			EvidenceRevision: "1", SourceEvidenceID: "evidence", SourceEvidenceHash: "fact-hash",
			SourceReceiptHash: "receipt-hash", DispatchID: "dispatch", OperationID: "operation",
		}).WithID()
		observations = append(observations, RuntimeEvidenceApplicabilityObservation{
			Request: req, RecordedAtStateRevision: rev + 1, CurrentDependencies: CloneRuntimeOwnerRevisionSet(&set),
		})
	}
	focus := CoverageFocus{ID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}}.Normalized()
	facts := RuntimeFacts{
		DefinitionSeed:                    RuntimeDefinitionSeed{CoverageItems: []RuntimeCoverageItem{item}},
		DefinitionFocuses:                 []RuntimeDefinitionFocus{{ID: "definition-focus", SliceID: item.SliceID, AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText, CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}, RequiredEvidenceKinds: []string{EvidenceKindValidation}, EvidenceDeclarationRef: CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID)}},
		EvidenceApplicabilityObservations: observations,
	}
	completed := make([]RuntimeDispatchRecord, 0, 40)
	for i := 1; i <= 40; i++ {
		count := i * 50
		prefix := observations[:count]
		identity := RuntimeEquivalentAuthorityInputIdentity{
			DefinitionRevision:           "definition",
			FocusHash:                    StableRuntimeAuthorityFocusHash(focus),
			EvidenceRevision:             "1",
			CapabilityStateHash:          "cap",
			CatalogRevisionHash:          StableRuntimeOperationAdmissibilityCatalogRevisionHash(nil),
			ApplicabilityObservationHash: StableRuntimeEvidenceApplicabilitySemanticHash(prefix),
		}.Normalized()
		completed = append(completed, RuntimeDispatchRecord{
			ID:          "assess-" + string(rune('a'+i/26)) + string(rune('a'+i%26)),
			State:       RuntimeDispatchStateInvalidated,
			Transaction: AuthorityTransaction{FocusID: focus.ID, State: ConvergenceStateNeedAssessment, EvidenceRevision: "1", AuthorityInputID: StableRuntimeEquivalentAuthorityInputID(identity)},
			Candidate:   RuntimeCandidate{Assessment: &AssessmentCandidate{FocusID: focus.ID, CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}}},
			AssessmentAuthorityInput: &RuntimeAssessmentAuthorityInput{
				AuthorityInput:                     identity,
				Purpose:                            RuntimeAssessmentPurposeDefinitionProof,
				SourceSliceID:                      item.SliceID,
				SourceScope:                        item.SourceScope,
				SourceID:                           item.SourceID,
				SourceText:                         item.TargetText,
				Focus:                              focus,
				ApplicabilityObservationCount:      count,
				ApplicabilityObservationPrefixHash: StableRuntimeEvidenceApplicabilityPrefixHash(prefix),
			},
		})
	}
	encoded, err := json.Marshal(completed)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) >= 512*1024 {
		t.Fatalf("CompletedDispatches bloated to %d bytes; expected compact prefix references (< 512 KiB)", len(encoded))
	}
	start := time.Now()
	if err := ValidateRuntimeAssessmentAuthoritySources(facts, nil, completed); err != nil {
		t.Fatalf("cold prefix authority validation failed: %v", err)
	}
	session := newRuntimeSemanticValidationSession()
	if err := validateRuntimeAssessmentAuthoritySourcesInSession(facts, nil, completed, session); err != nil {
		t.Fatalf("session prefix authority validation failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("validating 40 dispatches x 2000 observations took too long: %s", elapsed)
	}
	facts.EvidenceApplicabilityObservations[1000].Request.IssuedAtStateRevision++
	if err := ValidateRuntimeAssessmentAuthoritySources(facts, nil, completed); err == nil {
		t.Fatal("mid-prefix tampering was not detected")
	}
}
