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

func applicabilityIdentityObservation(pool *[]RuntimeOwnerRevisionSetPoolEntry, revision uint64, version string) RuntimeEvidenceApplicabilityObservation {
	set := (RuntimeOwnerRevisionSet{DefinitionRevision: "definition", Entries: []RuntimeOwnerRevisionRef{{OwnerKind: "capability", OwnerInstanceID: "owner/ws", ResourceKind: "content", ResourceID: "target", Revision: version, DependencyHash: "selector"}}}).WithHash()
	request := (RuntimeEvidenceApplicabilityRequest{ProtocolRef: RuntimeEvidenceApplicabilityObservationV1, IssuedAtStateRevision: revision, EvidenceRevision: "1", SourceEvidenceID: "evidence", SourceEvidenceHash: "fact-hash", SourceReceiptHash: "receipt-hash", DispatchID: "dispatch", OperationID: "operation"}).WithID()
	idx, digest, err := InternRuntimeEvidenceApplicabilityDependencies(pool, &set)
	if err != nil {
		panic(err)
	}
	return RuntimeEvidenceApplicabilityObservation{
		Request:                 request,
		RecordedAtStateRevision: revision + 1,
		DependenciesPoolIndex:   idx,
		DependenciesDigest:      digest,
	}
}

func mustResolveTestDependencies(t testing.TB, pool []RuntimeOwnerRevisionSetPoolEntry, obs RuntimeEvidenceApplicabilityObservation) *RuntimeOwnerRevisionSet {
	t.Helper()
	deps, err := ResolveRuntimeEvidenceApplicabilityDependencies(pool, obs)
	if err != nil {
		t.Fatalf("resolve dependencies failed: %v", err)
	}
	return deps
}

func TestEvidenceApplicabilityIdentityDoesNotGrantNoProgressResetForRepeatedQuery(t *testing.T) {
	var pool []RuntimeOwnerRevisionSetPoolEntry
	original := applicabilityIdentityObservation(&pool, 10, "original")
	repeated := applicabilityIdentityObservation(&pool, 20, "original")
	if len(pool) != 1 {
		t.Fatalf("expected pool deduplication len=1, got %d", len(pool))
	}
	before := original.CloneRaw()
	hash := StableRuntimeEvidenceApplicabilitySemanticHash(pool, []RuntimeEvidenceApplicabilityObservation{original})
	if hash == "" || hash != StableRuntimeEvidenceApplicabilitySemanticHash(pool, []RuntimeEvidenceApplicabilityObservation{original, repeated}) {
		t.Fatal("identical owner bytes granted fresh equivalent authority")
	}
	changed := applicabilityIdentityObservation(&pool, 30, "changed")
	changedHash := StableRuntimeEvidenceApplicabilitySemanticHash(pool, []RuntimeEvidenceApplicabilityObservation{original, changed})
	if changedHash == hash || changedHash != StableRuntimeEvidenceApplicabilitySemanticHash(pool, []RuntimeEvidenceApplicabilityObservation{changed, original, repeated}) {
		t.Fatal("distinct owner result was lost or ordering reset equivalent authority")
	}
	if changedHash != StableRuntimeEvidenceApplicabilitySemanticHash(pool, []RuntimeEvidenceApplicabilityObservation{original, changed, repeated}) {
		t.Fatal("restoration erased the stale original source")
	}
	if !reflect.DeepEqual(before, original) || StableRuntimeEvidenceApplicabilitySemanticHash(nil, nil) != "" {
		t.Fatal("identity mutated raw source or changed legacy empty authority")
	}
}

func TestHistoricalEffectObservationDoesNotChangeCurrentResourceAuthority(t *testing.T) {
	var pool []RuntimeOwnerRevisionSetPoolEntry
	ordinary := applicabilityIdentityObservation(&pool, 10, "ordinary-current")
	historical := applicabilityIdentityObservation(&pool, 20, "obsolete-postimage")
	historical.Request.PurposeRef = RuntimeHistoricalEffectProofV1
	historical.Request = historical.Request.WithID()
	before := historical.CloneRaw()
	if historical.ValidateRaw() != nil || StableRuntimeEvidenceApplicabilitySemanticHash(pool, []RuntimeEvidenceApplicabilityObservation{historical}) != "" ||
		StableRuntimeEvidenceApplicabilitySemanticHash(pool, []RuntimeEvidenceApplicabilityObservation{ordinary, historical}) != StableRuntimeEvidenceApplicabilitySemanticHash(pool, []RuntimeEvidenceApplicabilityObservation{ordinary}) {
		t.Fatal("audit-only old effect changed current authority/no-progress identity")
	}
	changed := applicabilityIdentityObservation(&pool, 22, "later-actual-bytes")
	changed.Request.PurposeRef = RuntimeHistoricalEffectProofV1
	changed.Request = changed.Request.WithID()
	if StableRuntimeEvidenceApplicabilitySemanticHash(pool, []RuntimeEvidenceApplicabilityObservation{historical, changed}) != "" || !reflect.DeepEqual(before, historical) {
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
	if err := ValidateRuntimeEvidenceApplicabilityObservationSource(historical, RuntimeFacts{Evidence: EvidenceLedger{Accepted: []EvidenceFact{ordinaryFact}}, EvidenceApplicabilityDependencyPool: pool}, nil); err == nil || err.Error() != "evidence applicability request differs from original receipt purpose" {
		t.Fatalf("independent source admission did not reject forged purpose before receipt lookup: %v", err)
	}
}

func TestAssessmentApplicabilityHistoricalPrefixExcludesFutureSameEvidenceRevision(t *testing.T) {
	item := RuntimeCoverageItem{ID: "cwi", SliceID: "slice", SourceScope: "dodItem", SourceID: "dod", TargetText: "original criterion"}
	var pool []RuntimeOwnerRevisionSetPoolEntry
	first, future := applicabilityIdentityObservation(&pool, 10, "original"), applicabilityIdentityObservation(&pool, 30, "changed")
	facts := RuntimeFacts{
		DefinitionSeed:                      RuntimeDefinitionSeed{CoverageItems: []RuntimeCoverageItem{item}},
		DefinitionFocuses:                   []RuntimeDefinitionFocus{{ID: "definition-focus", SliceID: item.SliceID, AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText, CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}, RequiredEvidenceKinds: []string{EvidenceKindValidation}, EvidenceDeclarationRef: CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID)}},
		EvidenceApplicabilityDependencyPool: CloneRuntimeOwnerRevisionSetPool(pool),
	}
	dispatch := RuntimeDispatchRecord{ID: "invalidated-assessment", State: RuntimeDispatchStateInvalidated, Transaction: AuthorityTransaction{FocusID: "focus", EvidenceRevision: "1"}, Candidate: RuntimeCandidate{Assessment: &AssessmentCandidate{FocusID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}}}, AssessmentAuthorityInput: &RuntimeAssessmentAuthorityInput{SourceSliceID: item.SliceID, SourceScope: item.SourceScope, SourceID: item.SourceID, SourceText: item.TargetText}}
	for _, withOriginalObservation := range []bool{false, true} {
		original := dispatch.Clone()
		var prefix []RuntimeEvidenceApplicabilityObservation
		if withOriginalObservation {
			prefix = []RuntimeEvidenceApplicabilityObservation{first.CloneRaw()}
			original.AssessmentAuthorityInput.ApplicabilityObservationCount = len(prefix)
			original.AssessmentAuthorityInput.ApplicabilityObservationPrefixHash = StableRuntimeEvidenceApplicabilityPrefixHash(facts.EvidenceApplicabilityDependencyPool, prefix)
		}
		original.AssessmentAuthorityInput.AuthorityInput.ApplicabilityObservationHash = StableRuntimeEvidenceApplicabilitySemanticHash(facts.EvidenceApplicabilityDependencyPool, prefix)
		facts.EvidenceApplicabilityObservations = CloneRuntimeEvidenceApplicabilityObservations(prefix)
		facts.EvidenceApplicabilityObservations = append(facts.EvidenceApplicabilityObservations, future)
		if err := ValidateRuntimeAssessmentAuthoritySources(facts, nil, []RuntimeDispatchRecord{original}); err != nil {
			t.Fatalf("future observation rewrote historical assessment cutoff: %v", err)
		}
		for _, name := range []string{"include_future", "omit_original", "replace_original", "tamper_prefix_hash"} {
			changed := original.Clone()
			changedFacts := facts
			changedFacts.EvidenceApplicabilityDependencyPool = CloneRuntimeOwnerRevisionSetPool(facts.EvidenceApplicabilityDependencyPool)
			changedFacts.EvidenceApplicabilityObservations = CloneRuntimeEvidenceApplicabilityObservations(facts.EvidenceApplicabilityObservations)
			switch name {
			case "include_future":
				changed.AssessmentAuthorityInput.ApplicabilityObservationCount = len(changedFacts.EvidenceApplicabilityObservations)
				changed.AssessmentAuthorityInput.ApplicabilityObservationPrefixHash = StableRuntimeEvidenceApplicabilityPrefixHash(changedFacts.EvidenceApplicabilityDependencyPool, changedFacts.EvidenceApplicabilityObservations)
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
	oracle := func(pool []RuntimeOwnerRevisionSetPoolEntry, values []RuntimeEvidenceApplicabilityObservation) string {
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
			deps, _, _ := resolveRuntimeEvidenceApplicabilityPoolRefUnchecked(pool, observation)
			body, _ := json.Marshal(result{observation.Request.SourceEvidenceID, observation.Request.SourceEvidenceHash, observation.Request.SourceReceiptHash, observation.Missing, deps})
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

	nilEntriesSet := RuntimeOwnerRevisionSet{DefinitionRevision: "d1", Entries: nil, SetHash: "s1"}
	emptyEntriesSet := RuntimeOwnerRevisionSet{DefinitionRevision: "d2", Entries: []RuntimeOwnerRevisionRef{}, SetHash: "s2"}
	specialCharsSet := RuntimeOwnerRevisionSet{
		DefinitionRevision: "d<4>",
		Entries: []RuntimeOwnerRevisionRef{
			{OwnerKind: "file", OwnerInstanceID: "ws\"1", ResourceKind: "k", ResourceID: "a&b.go", SnapshotID: "s", Revision: "1\n", Fence: 9, DependencyHash: "dh"},
		},
		SetHash: "s4",
	}
	pool := []RuntimeOwnerRevisionSetPoolEntry{
		{Digest: StableRuntimeOwnerRevisionSetPoolDigest(nilEntriesSet), RevisionSet: nilEntriesSet},
		{Digest: StableRuntimeOwnerRevisionSetPoolDigest(emptyEntriesSet), RevisionSet: emptyEntriesSet},
		{Digest: StableRuntimeOwnerRevisionSetPoolDigest(specialCharsSet), RevisionSet: specialCharsSet},
	}
	idx0, idx1, idx2 := 0, 1, 2
	nilEntriesObs := RuntimeEvidenceApplicabilityObservation{
		Request:               RuntimeEvidenceApplicabilityRequest{SourceEvidenceID: "e-nil", SourceEvidenceHash: "eh1", SourceReceiptHash: "rh1"},
		DependenciesPoolIndex: &idx0, DependenciesDigest: pool[0].Digest,
	}
	emptyEntriesObs := RuntimeEvidenceApplicabilityObservation{
		Request:               RuntimeEvidenceApplicabilityRequest{SourceEvidenceID: "e-empty", SourceEvidenceHash: "eh2", SourceReceiptHash: "rh2"},
		DependenciesPoolIndex: &idx1, DependenciesDigest: pool[1].Digest,
	}
	nilDepsObs := RuntimeEvidenceApplicabilityObservation{
		Request: RuntimeEvidenceApplicabilityRequest{SourceEvidenceID: "e-nodeps", SourceEvidenceHash: "eh3", SourceReceiptHash: "rh3"},
		Missing: true,
	}
	specialCharsObs := RuntimeEvidenceApplicabilityObservation{
		Request:               RuntimeEvidenceApplicabilityRequest{SourceEvidenceID: `e-"<>&\n中文`, SourceEvidenceHash: "eh4", SourceReceiptHash: "rh4"},
		DependenciesPoolIndex: &idx2, DependenciesDigest: pool[2].Digest,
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
		if got, want := StableRuntimeEvidenceApplicabilitySemanticHash(pool, tc), oracle(pool, tc); got != want {
			t.Fatalf("case %d semantic hash mismatch: got %q want %q", i, got, want)
		}
	}
	if hNil, hEmpty := StableRuntimeEvidenceApplicabilitySemanticHash(pool, []RuntimeEvidenceApplicabilityObservation{nilEntriesObs}), StableRuntimeEvidenceApplicabilitySemanticHash(pool, []RuntimeEvidenceApplicabilityObservation{emptyEntriesObs}); hNil == hEmpty {
		t.Fatal("nil vs empty Entries collapsed")
	}
}

func TestStableRuntimeEvidenceApplicabilityPrefixHashDeterminismAndSensitivity(t *testing.T) {
	if StableRuntimeEvidenceApplicabilityPrefixHash(nil, nil) != "" || StableRuntimeEvidenceApplicabilityPrefixHash(nil, []RuntimeEvidenceApplicabilityObservation{}) != "" {
		t.Fatal("empty observation prefix must hash to empty string")
	}
	var pool []RuntimeOwnerRevisionSetPoolEntry
	base := applicabilityIdentityObservation(&pool, 10, "v1")
	second := applicabilityIdentityObservation(&pool, 20, "v1")
	baseHash := StableRuntimeEvidenceApplicabilityPrefixHash(pool, []RuntimeEvidenceApplicabilityObservation{base})
	if baseHash == "" || baseHash != StableRuntimeEvidenceApplicabilityPrefixHash(pool, []RuntimeEvidenceApplicabilityObservation{base.CloneRaw()}) {
		t.Fatal("prefix hash is not deterministic")
	}
	pairHash := StableRuntimeEvidenceApplicabilityPrefixHash(pool, []RuntimeEvidenceApplicabilityObservation{base, second})
	if pairHash == baseHash || pairHash == StableRuntimeEvidenceApplicabilityPrefixHash(pool, []RuntimeEvidenceApplicabilityObservation{second, base}) {
		t.Fatal("prefix hash ignored count or order")
	}
	nilEntriesSet := RuntimeOwnerRevisionSet{DefinitionRevision: "d", Entries: nil, SetHash: "s"}
	emptyEntriesSet := RuntimeOwnerRevisionSet{DefinitionRevision: "d", Entries: []RuntimeOwnerRevisionRef{}, SetHash: "s"}
	poolSpecial := []RuntimeOwnerRevisionSetPoolEntry{
		{Digest: StableRuntimeOwnerRevisionSetPoolDigest(nilEntriesSet), RevisionSet: nilEntriesSet},
		{Digest: StableRuntimeOwnerRevisionSetPoolDigest(emptyEntriesSet), RevisionSet: emptyEntriesSet},
	}
	idx0, idx1 := 0, 1
	nilEntries := RuntimeEvidenceApplicabilityObservation{
		Request: base.Request, DependenciesPoolIndex: &idx0, DependenciesDigest: poolSpecial[0].Digest,
	}
	emptyEntries := RuntimeEvidenceApplicabilityObservation{
		Request: base.Request, DependenciesPoolIndex: &idx1, DependenciesDigest: poolSpecial[1].Digest,
	}
	missingObs := RuntimeEvidenceApplicabilityObservation{Request: base.Request, Missing: true}
	if StableRuntimeEvidenceApplicabilityPrefixHash(poolSpecial, []RuntimeEvidenceApplicabilityObservation{nilEntries}) ==
		StableRuntimeEvidenceApplicabilityPrefixHash(poolSpecial, []RuntimeEvidenceApplicabilityObservation{emptyEntries}) {
		t.Fatal("prefix hash collapsed nil vs empty dependency entries")
	}
	if StableRuntimeEvidenceApplicabilityPrefixHash(poolSpecial, []RuntimeEvidenceApplicabilityObservation{missingObs}) ==
		StableRuntimeEvidenceApplicabilityPrefixHash(poolSpecial, []RuntimeEvidenceApplicabilityObservation{nilEntries}) {
		t.Fatal("prefix hash collapsed missing vs non-nil DependenciesPoolIndex")
	}
	mutations := []func([]RuntimeOwnerRevisionSetPoolEntry, *RuntimeEvidenceApplicabilityObservation){
		func(_ []RuntimeOwnerRevisionSetPoolEntry, o *RuntimeEvidenceApplicabilityObservation) {
			o.Request.IssuedAtStateRevision++
		},
		func(_ []RuntimeOwnerRevisionSetPoolEntry, o *RuntimeEvidenceApplicabilityObservation) {
			o.Request.ReconciliationRequestHash = "gen-2"
		},
		func(_ []RuntimeOwnerRevisionSetPoolEntry, o *RuntimeEvidenceApplicabilityObservation) {
			o.Request.PurposeRef = RuntimeHistoricalEffectProofV1
		},
		func(_ []RuntimeOwnerRevisionSetPoolEntry, o *RuntimeEvidenceApplicabilityObservation) {
			o.RecordedAtStateRevision++
		},
		func(p []RuntimeOwnerRevisionSetPoolEntry, _ *RuntimeEvidenceApplicabilityObservation) {
			p[0].RevisionSet.Entries[0].Fence++
		},
		func(p []RuntimeOwnerRevisionSetPoolEntry, _ *RuntimeEvidenceApplicabilityObservation) {
			p[0].RevisionSet.Entries[0].Revision = "v2"
		},
		func(p []RuntimeOwnerRevisionSetPoolEntry, _ *RuntimeEvidenceApplicabilityObservation) {
			p[0].RevisionSet.SetHash = "other-set"
		},
		func(_ []RuntimeOwnerRevisionSetPoolEntry, o *RuntimeEvidenceApplicabilityObservation) {
			o.DependenciesDigest = "other-digest"
		},
	}
	for i, mutate := range mutations {
		mutatedPool := CloneRuntimeOwnerRevisionSetPool(pool)
		mutated := base.CloneRaw()
		mutate(mutatedPool, &mutated)
		if StableRuntimeEvidenceApplicabilityPrefixHash(mutatedPool, []RuntimeEvidenceApplicabilityObservation{mutated}) == baseHash {
			t.Fatalf("mutation %d did not alter applicability prefix hash", i)
		}
	}
	hist := base.CloneRaw()
	hist.Request.PurposeRef = RuntimeHistoricalEffectProofV1
	hist.Request = hist.Request.WithID()
	obsSeq := []RuntimeEvidenceApplicabilityObservation{base, hist, second, base}
	needed := map[int]struct{}{1: {}, 2: {}, 3: {}, 4: {}}
	checkpoints := computeRuntimeEvidenceApplicabilityPrefixCheckpoints(pool, obsSeq, needed)
	if checkpoints.firstInvalidErr != nil {
		t.Fatalf("checkpoint computation unexpected error: %v", checkpoints.firstInvalidErr)
	}
	for k := 1; k <= len(obsSeq); k++ {
		if got, want := checkpoints.prefixHashes[k], StableRuntimeEvidenceApplicabilityPrefixHash(pool, obsSeq[:k]); got != want {
			t.Fatalf("checkpoint k=%d prefixHash mismatch: got %q want %q", k, got, want)
		}
		if got, want := checkpoints.semanticHashes[k], StableRuntimeEvidenceApplicabilitySemanticHash(pool, obsSeq[:k]); got != want {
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
	var facts RuntimeFacts
	facts.DefinitionSeed = RuntimeDefinitionSeed{CoverageItems: []RuntimeCoverageItem{item}}
	facts.DefinitionFocuses = []RuntimeDefinitionFocus{{ID: "definition-focus", SliceID: item.SliceID, AssessmentScope: item.SourceScope, AssessmentID: item.SourceID, AssessmentText: item.TargetText, CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}, RequiredEvidenceKinds: []string{EvidenceKindValidation}, EvidenceDeclarationRef: CanonicalRuntimeDefinitionEvidenceDeclarationRef(item.SourceScope, item.SourceID)}}
	for i := 0; i < 2000; i++ {
		rev := uint64(10 + i*2)
		req := (RuntimeEvidenceApplicabilityRequest{
			ProtocolRef: RuntimeEvidenceApplicabilityObservationV1, IssuedAtStateRevision: rev,
			EvidenceRevision: "1", SourceEvidenceID: "evidence", SourceEvidenceHash: "fact-hash",
			SourceReceiptHash: "receipt-hash", DispatchID: "dispatch", OperationID: "operation",
		}).WithID()
		if _, err := AppendRuntimeEvidenceApplicabilityObservation(&facts, RuntimeEvidenceApplicabilityEventObservation{
			Request: req, RecordedAtStateRevision: rev + 1, CurrentDependencies: CloneRuntimeOwnerRevisionSet(&set),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(facts.EvidenceApplicabilityDependencyPool) != 1 || len(facts.EvidenceApplicabilityObservations) != 2000 {
		t.Fatalf("expected 1 pooled dependency entry across 2000 observations, got pool=%d obs=%d", len(facts.EvidenceApplicabilityDependencyPool), len(facts.EvidenceApplicabilityObservations))
	}
	focus := CoverageFocus{ID: "focus", CoverageWorkItemIDs: []common.CoverageWorkItemID{item.ID}}.Normalized()
	completed := make([]RuntimeDispatchRecord, 0, 40)
	for i := 1; i <= 40; i++ {
		count := i * 50
		prefix := facts.EvidenceApplicabilityObservations[:count]
		identity := RuntimeEquivalentAuthorityInputIdentity{
			DefinitionRevision:           "definition",
			FocusHash:                    StableRuntimeAuthorityFocusHash(focus),
			EvidenceRevision:             "1",
			CapabilityStateHash:          "cap",
			CatalogRevisionHash:          StableRuntimeOperationAdmissibilityCatalogRevisionHash(nil),
			ApplicabilityObservationHash: StableRuntimeEvidenceApplicabilitySemanticHash(facts.EvidenceApplicabilityDependencyPool, prefix),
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
				ApplicabilityObservationPrefixHash: StableRuntimeEvidenceApplicabilityPrefixHash(facts.EvidenceApplicabilityDependencyPool, prefix),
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

func TestDependencySnapshotPoolDeduplicatesAndRejectsTampering(t *testing.T) {
	var facts RuntimeFacts
	sets := make([]RuntimeOwnerRevisionSet, 3)
	for s := range sets {
		entries := make([]RuntimeOwnerRevisionRef, 16)
		for j := range entries {
			entries[j] = RuntimeOwnerRevisionRef{
				OwnerKind: "capability", OwnerInstanceID: "blocks/file/ws", ResourceKind: "workspace_target_content",
				ResourceID: fmt.Sprintf("pkg/file-%02d.go", j), Revision: fmt.Sprintf("rev-%d-%d", s, j), DependencyHash: "sel",
			}
		}
		sets[s] = (RuntimeOwnerRevisionSet{DefinitionRevision: "definition", Entries: entries}).WithHash()
	}
	for i := 0; i < 120; i++ {
		rev := uint64(10 + i*2)
		req := (RuntimeEvidenceApplicabilityRequest{
			ProtocolRef: RuntimeEvidenceApplicabilityObservationV1, IssuedAtStateRevision: rev,
			EvidenceRevision: "1", SourceEvidenceID: "evidence", SourceEvidenceHash: "fact-hash",
			SourceReceiptHash: "receipt-hash", DispatchID: "dispatch", OperationID: "operation",
		}).WithID()
		if _, err := AppendRuntimeEvidenceApplicabilityObservation(&facts, RuntimeEvidenceApplicabilityEventObservation{
			Request:                 req,
			RecordedAtStateRevision: rev + 1,
			CurrentDependencies:     CloneRuntimeOwnerRevisionSet(&sets[i%len(sets)]),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(facts.EvidenceApplicabilityDependencyPool) != 3 || len(facts.EvidenceApplicabilityObservations) != 120 {
		t.Fatalf("unexpected pool/observation cardinality: pool=%d obs=%d", len(facts.EvidenceApplicabilityDependencyPool), len(facts.EvidenceApplicabilityObservations))
	}
	raw, err := json.Marshal(facts)
	if err != nil {
		t.Fatal(err)
	}
	// Each 16-entry dependency set would add ~2.5 KiB per observation inline (~300 KiB); pooled should stay compact.
	if len(raw) > 85*1024 {
		t.Fatalf("pooled 120 observations serialized too large: %d bytes", len(raw))
	}
	for i, obs := range facts.EvidenceApplicabilityObservations {
		resolved, resolveErr := ResolveRuntimeEvidenceApplicabilityDependencies(facts.EvidenceApplicabilityDependencyPool, obs)
		if resolveErr != nil || !equalRuntimeOwnerRevisionSet(&sets[i%len(sets)], resolved) {
			t.Fatalf("observation %d failed lossless pool resolution: %v", i, resolveErr)
		}
	}
	if err := ValidateRuntimeOwnerRevisionSetPool(facts.EvidenceApplicabilityDependencyPool); err != nil {
		t.Fatalf("valid pool failed check: %v", err)
	}

	// Negative fail-closed gates on pool refs and pool integrity.
	badIdx := 99
	dangling := facts.EvidenceApplicabilityObservations[0].CloneRaw()
	dangling.DependenciesPoolIndex = &badIdx
	if _, err := ResolveRuntimeEvidenceApplicabilityDependencies(facts.EvidenceApplicabilityDependencyPool, dangling); err == nil {
		t.Fatal("dangling pool index succeeded")
	}

	wrongDigest := facts.EvidenceApplicabilityObservations[0].CloneRaw()
	wrongDigest.DependenciesDigest = facts.EvidenceApplicabilityDependencyPool[1].Digest
	if _, err := ResolveRuntimeEvidenceApplicabilityDependencies(facts.EvidenceApplicabilityDependencyPool, wrongDigest); err == nil {
		t.Fatal("mismatched observation digest succeeded")
	}

	tamperedPool := CloneRuntimeOwnerRevisionSetPool(facts.EvidenceApplicabilityDependencyPool)
	tamperedPool[0].RevisionSet.Entries[0].Revision = "tampered"
	if _, err := ResolveRuntimeEvidenceApplicabilityDependencies(tamperedPool, facts.EvidenceApplicabilityObservations[0]); err == nil {
		t.Fatal("tampered pool revision set bypassed digest verification")
	}
	if err := ValidateRuntimeOwnerRevisionSetPool(tamperedPool); err == nil {
		t.Fatal("ValidateRuntimeOwnerRevisionSetPool accepted tampered entry")
	}

	dupPool := CloneRuntimeOwnerRevisionSetPool(facts.EvidenceApplicabilityDependencyPool)
	dupPool = append(dupPool, dupPool[0])
	if err := ValidateRuntimeOwnerRevisionSetPool(dupPool); err == nil {
		t.Fatal("ValidateRuntimeOwnerRevisionSetPool accepted duplicate digest")
	}

	missingWithPool := RuntimeEvidenceApplicabilityObservation{
		Request: facts.EvidenceApplicabilityObservations[0].Request, RecordedAtStateRevision: 11,
		Missing: true, DependenciesPoolIndex: facts.EvidenceApplicabilityObservations[0].DependenciesPoolIndex, DependenciesDigest: facts.EvidenceApplicabilityObservations[0].DependenciesDigest,
	}
	if missingWithPool.ValidateRaw() == nil {
		t.Fatal("missing observation with pool reference passed ValidateRaw")
	}
}

func TestValidateRuntimeEvidenceApplicabilityObservationsSameCASBatch(t *testing.T) {
	set := (RuntimeOwnerRevisionSet{
		DefinitionRevision: "definition",
		Entries: []RuntimeOwnerRevisionRef{{
			OwnerKind: "capability", OwnerInstanceID: "blocks/shell/ws", ResourceKind: "workspace_target",
			ResourceID: "pkg/a.go", Revision: "rev-1", DependencyHash: "sel-1",
		}},
	}).WithHash()
	deps := &RuntimeEvidenceApplicabilityDependencies{
		ProtocolRef:      RuntimeEvidenceApplicabilityDependenciesProtocol,
		OwnerRevisionSet: set,
	}
	makeReceiptAndFact := func(suffix string) (RuntimeOperationReceipt, EvidenceFact) {
		receipt := RuntimeOperationReceipt{
			ExecutionKey: "exec-" + suffix,
			OperationID:  "op-" + suffix,
			Outcome:      RuntimeOperationOutcomeAccepted,
			Evidence: RuntimeOperationEvidence{
				OwnerRevisionSet:          CloneRuntimeOwnerRevisionSet(&set),
				ApplicabilityDependencies: deps,
			},
		}
		receiptHash := StableRuntimeOperationReceiptHash(receipt)
		fact := EvidenceFact{
			ID:                        common.EvidenceRecordID("runtime-receipt|" + receiptHash),
			Kind:                      EvidenceKindValidation,
			SourceRef:                 "runtime-receipt/" + receipt.ExecutionKey,
			DispatchID:                "dispatch-" + suffix,
			OperationID:               receipt.OperationID,
			Revision:                  "1",
			OwnerRevisionSet:          CloneRuntimeOwnerRevisionSet(&set),
			ApplicabilityDependencies: deps,
		}
		return receipt, fact
	}
	r1, f1 := makeReceiptAndFact("1")
	r2, f2 := makeReceiptAndFact("2")
	facts := RuntimeFacts{
		DefinitionRevision: "definition",
		EvidenceRevision:   "2",
		Evidence:           EvidenceLedger{Accepted: []EvidenceFact{f1, f2}},
	}
	receipts := []RuntimeOperationReceipt{r1, r2}
	makeEventObs := func(receipt RuntimeOperationReceipt, fact EvidenceFact, issuedAt uint64) RuntimeEvidenceApplicabilityEventObservation {
		req := (RuntimeEvidenceApplicabilityRequest{
			ProtocolRef:           RuntimeEvidenceApplicabilityObservationV1,
			IssuedAtStateRevision: issuedAt,
			EvidenceRevision:      "2",
			SourceEvidenceID:      fact.ID,
			SourceEvidenceHash:    StableRuntimeEvidenceFactHash(fact),
			SourceReceiptHash:     StableRuntimeOperationReceiptHash(receipt),
			DispatchID:            fact.DispatchID,
			OperationID:           fact.OperationID,
		}).WithID()
		return RuntimeEvidenceApplicabilityEventObservation{
			Request:                 req,
			RecordedAtStateRevision: issuedAt + 1,
			CurrentDependencies:     CloneRuntimeOwnerRevisionSet(&set),
		}
	}
	if _, err := AppendRuntimeEvidenceApplicabilityObservation(&facts, makeEventObs(r1, f1, 10)); err != nil {
		t.Fatal(err)
	}
	if _, err := AppendRuntimeEvidenceApplicabilityObservation(&facts, makeEventObs(r2, f2, 10)); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRuntimeEvidenceApplicabilityObservations(facts, receipts, 11, RuntimeCWIReconciliationLedger{}); err != nil {
		t.Fatalf("distinct SourceEvidenceIDs in same CAS batch rejected: %v", err)
	}

	dupFacts := facts
	dupFacts.EvidenceApplicabilityObservations = append([]RuntimeEvidenceApplicabilityObservation(nil), facts.EvidenceApplicabilityObservations...)
	// Second observation for f1 at the exact same RecordedAtStateRevision=11 (different RequestID via ReconciliationRequestHash) must fail.
	dupObs := makeEventObs(r1, f1, 10)
	dupObs.Request.ReconciliationRequestHash = "gen-2"
	dupObs.Request = dupObs.Request.WithID()
	ledger := RuntimeCWIReconciliationLedger{
		History: []RuntimeCWIReconciliationGeneration{{RequestHash: "gen-2"}},
	}
	if _, err := AppendRuntimeEvidenceApplicabilityObservation(&dupFacts, dupObs); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRuntimeEvidenceApplicabilityObservations(dupFacts, receipts, 11, ledger); err == nil {
		t.Fatal("duplicate SourceEvidenceID at same RecordedAtStateRevision passed validation")
	}

	reordered := facts
	reordered.EvidenceApplicabilityDependencyPool = CloneRuntimeOwnerRevisionSetPool(facts.EvidenceApplicabilityDependencyPool)
	reordered.EvidenceApplicabilityObservations = append([]RuntimeEvidenceApplicabilityObservation(nil), facts.EvidenceApplicabilityObservations...)
	if _, err := AppendRuntimeEvidenceApplicabilityObservation(&reordered, makeEventObs(r1, f1, 8)); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRuntimeEvidenceApplicabilityObservations(reordered, receipts, 11, RuntimeCWIReconciliationLedger{}); err == nil {
		t.Fatal("out-of-order RecordedAtStateRevision passed validation")
	}
}

func TestApplicabilityTransitionSourceParity(t *testing.T) {
	set := (RuntimeOwnerRevisionSet{
		DefinitionRevision: "definition",
		Entries: []RuntimeOwnerRevisionRef{{
			OwnerKind: "capability", OwnerInstanceID: "owner/ws",
			ResourceKind: "content", ResourceID: "target", Revision: "v1", DependencyHash: "selector",
		}},
	}).WithHash()
	makeReceiptAndFact := func(suffix string) (RuntimeOperationReceipt, EvidenceFact) {
		deps := &RuntimeEvidenceApplicabilityDependencies{
			ProtocolRef:      RuntimeEvidenceApplicabilityDependenciesProtocol,
			OwnerRevisionSet: *CloneRuntimeOwnerRevisionSet(&set),
		}
		receipt := RuntimeOperationReceipt{
			ExecutionKey:        "exec-" + suffix,
			Fence:               1,
			OperationID:         "op-" + suffix,
			Outcome:             RuntimeOperationOutcomeAccepted,
			ObservedEffectScope: RuntimeEffectNone,
			Evidence: RuntimeOperationEvidence{
				Summary:                   "ok",
				Quality:                   "complete",
				OwnerRevisionSet:          CloneRuntimeOwnerRevisionSet(&set),
				ApplicabilityDependencies: deps,
			},
		}
		rHash := StableRuntimeOperationReceiptHash(receipt)
		fact := EvidenceFact{
			ID:                        common.EvidenceRecordID("runtime-receipt|" + rHash),
			Kind:                      EvidenceKindValidation,
			SourceRef:                 "runtime-receipt/" + receipt.ExecutionKey,
			DispatchID:                "dispatch-" + suffix,
			OperationID:               receipt.OperationID,
			Revision:                  "1",
			OwnerRevisionSet:          CloneRuntimeOwnerRevisionSet(&set),
			ApplicabilityDependencies: deps,
		}
		return receipt, fact
	}
	r1, f1 := makeReceiptAndFact("1")
	r2, f2 := makeReceiptAndFact("2")
	facts := RuntimeFacts{
		DefinitionRevision: "definition",
		EvidenceRevision:   "5",
		Evidence:           EvidenceLedger{Accepted: []EvidenceFact{f1, f2}},
	}
	receipts := []RuntimeOperationReceipt{r1, r2}
	makeObs := func(r RuntimeOperationReceipt, f EvidenceFact, issued uint64) RuntimeEvidenceApplicabilityEventObservation {
		return RuntimeEvidenceApplicabilityEventObservation{
			Request: (RuntimeEvidenceApplicabilityRequest{
				ProtocolRef:           RuntimeEvidenceApplicabilityObservationV1,
				IssuedAtStateRevision: issued,
				EvidenceRevision:      "3",
				SourceEvidenceID:      f.ID,
				SourceEvidenceHash:    StableRuntimeEvidenceFactHash(f),
				SourceReceiptHash:     StableRuntimeOperationReceiptHash(r),
				DispatchID:            f.DispatchID,
				OperationID:           f.OperationID,
			}).WithID(),
			RecordedAtStateRevision: issued + 1,
			CurrentDependencies:     CloneRuntimeOwnerRevisionSet(&set),
		}
	}
	for _, obs := range []RuntimeEvidenceApplicabilityEventObservation{
		makeObs(r1, f1, 10),
		makeObs(r2, f2, 10),
		makeObs(r1, f1, 12),
	} {
		if _, err := AppendRuntimeEvidenceApplicabilityObservation(&facts, obs); err != nil {
			t.Fatal(err)
		}
	}
	if err := ValidateRuntimeEvidenceApplicabilityObservations(facts, receipts, 13, RuntimeCWIReconciliationLedger{}); err != nil {
		t.Fatalf("multi-observation parity valid batch failed: %v", err)
	}
	for i := range facts.EvidenceApplicabilityObservations {
		if err := ValidateRuntimeEvidenceApplicabilityObservationSource(facts.EvidenceApplicabilityObservations[i], facts, receipts); err != nil {
			t.Fatalf("standalone ValidateRuntimeEvidenceApplicabilityObservationSource[%d] failed: %v", i, err)
		}
	}

	assertParityError := func(name string, f RuntimeFacts, recs []RuntimeOperationReceipt) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			got := ValidateRuntimeEvidenceApplicabilityObservations(f, recs, 13, RuntimeCWIReconciliationLedger{})
			var want error
			for i := range f.EvidenceApplicabilityObservations {
				if err := ValidateRuntimeEvidenceApplicabilityObservationSource(f.EvidenceApplicabilityObservations[i], f, recs); err != nil {
					want = err
					break
				}
			}
			if want == nil || got == nil || got.Error() != want.Error() {
				t.Fatalf("parity mismatch: transition=%v standalone=%v", got, want)
			}
		})
	}

	dupFact := facts
	dupFact.Evidence.Accepted = append(append([]EvidenceFact(nil), facts.Evidence.Accepted...), f1)
	assertParityError("duplicate_accepted_fact", dupFact, receipts)

	dupReceipt := facts
	assertParityError("duplicate_matching_receipt", dupReceipt, append(append([]RuntimeOperationReceipt(nil), receipts...), r1))

	tamperedEvHash := facts
	tamperedEvHash.EvidenceApplicabilityObservations = CloneRuntimeEvidenceApplicabilityObservations(facts.EvidenceApplicabilityObservations)
	tamperedEvHash.EvidenceApplicabilityObservations[0].Request.SourceEvidenceHash = "tampered"
	assertParityError("tampered_source_evidence_hash", tamperedEvHash, receipts)

	tamperedRecHash := facts
	tamperedRecHash.EvidenceApplicabilityObservations = CloneRuntimeEvidenceApplicabilityObservations(facts.EvidenceApplicabilityObservations)
	tamperedRecHash.EvidenceApplicabilityObservations[0].Request.SourceReceiptHash = "tampered"
	assertParityError("tampered_source_receipt_hash", tamperedRecHash, receipts)

	tamperedPool := facts
	tamperedPool.EvidenceApplicabilityDependencyPool = CloneRuntimeOwnerRevisionSetPool(facts.EvidenceApplicabilityDependencyPool)
	tamperedPool.EvidenceApplicabilityDependencyPool[0].Digest = "tampered-digest"
	if err := ValidateRuntimeEvidenceApplicabilityObservations(tamperedPool, receipts, 13, RuntimeCWIReconciliationLedger{}); err == nil {
		t.Fatal("tampered pool digest passed validation")
	}
}
