package workorchruntimecontract

import "testing"

func TestEvidenceApplicabilityFreshConsumerSeparatesHistoryAndGeneration(t *testing.T) {
	var pool []RuntimeOwnerRevisionSetPoolEntry
	original := applicabilityIdentityObservation(&pool, 10, "original")
	set := *mustResolveTestDependencies(t, pool, original)
	fact := EvidenceFact{ID: "evidence", ApplicabilityDependencies: &RuntimeEvidenceApplicabilityDependencies{ProtocolRef: RuntimeEvidenceApplicabilityDependenciesProtocol, OwnerRevisionSet: set}}
	original.Request.SourceEvidenceHash = StableRuntimeEvidenceFactHash(fact)
	original.Request.ReconciliationRequestHash = "generation-1"
	original.Request = original.Request.WithID()
	observations := []RuntimeEvidenceApplicabilityObservation{original}
	if !RuntimeEvidenceHasFreshApplicability(fact, pool, observations, "", "1", "generation-1") ||
		!RuntimeEvidenceHasFreshApplicability(fact, pool, observations, "1", "2", "generation-1") ||
		RuntimeEvidenceHasFreshApplicability(fact, pool, observations, "2", "2", "generation-1") ||
		RuntimeEvidenceHasFreshApplicability(fact, pool, observations, "", "1", "generation-2") ||
		RuntimeEvidenceHasFreshApplicability(fact, pool, observations, "", "", "generation-1") {
		t.Fatal("freshness gate conflated old receipt/mutation-floor/revision/Resume generation")
	}
	fresh := original.CloneRaw()
	fresh.Request.IssuedAtStateRevision = 20
	fresh.RecordedAtStateRevision = 21
	fresh.Request.ReconciliationRequestHash = "generation-2"
	fresh.Request = fresh.Request.WithID()
	observations = append(observations, fresh)
	if !RuntimeEvidenceHasFreshApplicability(fact, pool, observations, "", "1", "generation-2") || StableRuntimeEvidenceApplicabilitySemanticHash(pool, observations) != StableRuntimeEvidenceApplicabilitySemanticHash(pool, observations[:1]) {
		t.Fatal("matching fresh read changed semantics or failed new-generation fence")
	}
	staleSet := *CloneRuntimeOwnerRevisionSet(&set)
	staleSet.Entries[0].Revision = "changed"
	staleSet = staleSet.WithHash()
	staleIdx, staleDigest, err := InternRuntimeEvidenceApplicabilityDependencies(&pool, &staleSet)
	if err != nil {
		t.Fatal(err)
	}
	stale := fresh.CloneRaw()
	stale.Request.IssuedAtStateRevision = 30
	stale.RecordedAtStateRevision = 31
	stale.DependenciesPoolIndex = staleIdx
	stale.DependenciesDigest = staleDigest
	stale.Request = stale.Request.WithID()
	observations = append(observations, stale, fresh)
	if RuntimeEvidenceHasFreshApplicability(fact, pool, observations, "", "1", "generation-2") {
		t.Fatal("restoration revived previously stale source")
	}
	if !RuntimeEvidenceHasFreshApplicability(fact, pool, observations[:1], "", "1", "generation-1") {
		t.Fatal("later stale result polluted original immutable assessment prefix")
	}
	if !RuntimeEvidenceHasFreshApplicability(EvidenceFact{}, nil, nil, "", "", "") {
		t.Fatal("legacy receipt was silently upgraded to new observation protocol")
	}
}
