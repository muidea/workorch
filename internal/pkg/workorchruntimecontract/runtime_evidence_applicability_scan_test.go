package workorchruntimecontract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"
)

func compareApplicabilityScan(t testing.TB, fact EvidenceFact, pool []RuntimeOwnerRevisionSetPoolEntry, observations []RuntimeEvidenceApplicabilityObservation, cutoffs []string) {
	t.Helper()
	before := genCloneEvidenceFact(fact)
	beforePool := CloneRuntimeOwnerRevisionSetPool(pool)
	beforeObservations := CloneRuntimeEvidenceApplicabilityObservations(observations)
	for _, cutoff := range cutoffs {
		for _, minRev := range []string{"", "1", cutoff} {
			got := []bool{
				RuntimeEvidenceHasStaleApplicability(fact, pool, observations, cutoff),
				RuntimeEvidenceHasObservedCurrentApplicability(fact, pool, observations, cutoff),
				RuntimeEvidenceHasObservedApplicabilitySince(fact, pool, observations, minRev, cutoff),
			}
			want := []bool{
				referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasStaleApplicability(fact, pool, observations, cutoff),
				referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasObservedCurrentApplicability(fact, pool, observations, cutoff),
				referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasObservedApplicabilitySince(fact, pool, observations, minRev, cutoff),
			}
			for _, fence := range []string{"", "generation-a", "generation-b"} {
				got = append(got, RuntimeEvidenceHasFreshApplicability(fact, pool, observations, minRev, cutoff, fence))
				want = append(want, referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasFreshApplicability(fact, pool, observations, minRev, cutoff, fence))
			}
			if !slices.Equal(got, want) {
				t.Fatalf("minRev %q cutoff %q: predicates %v != original %v", minRev, cutoff, got, want)
			}
		}
	}
	if !reflect.DeepEqual(before, fact) || !reflect.DeepEqual(beforePool, pool) || !reflect.DeepEqual(beforeObservations, observations) {
		t.Fatal("query changed original input")
	}
}

func applicabilityScanFixture() (EvidenceFact, []RuntimeOwnerRevisionSetPoolEntry, RuntimeEvidenceApplicabilityObservation) {
	fact := historicalEffectPurposeFixture()
	fact.ApplicabilityDependencies.PurposeRef = ""
	fact.ApplicabilityDependencies.OwnerModuleID = ""
	fact.ApplicabilityDependencies.OperationKind = ""
	fact.ApplicabilityDependencies.OwnerContractRef = ""
	set := *CloneRuntimeOwnerRevisionSet(&fact.ApplicabilityDependencies.OwnerRevisionSet)
	digest := StableRuntimeOwnerRevisionSetPoolDigest(set)
	idx := 0
	pool := []RuntimeOwnerRevisionSetPoolEntry{{Digest: digest, RevisionSet: set}}
	observation := RuntimeEvidenceApplicabilityObservation{
		Request:               RuntimeEvidenceApplicabilityRequest{SourceEvidenceID: fact.ID, SourceEvidenceHash: StableRuntimeEvidenceFactHash(fact), EvidenceRevision: "2", ReconciliationRequestHash: "generation-a"},
		DependenciesPoolIndex: &idx,
		DependenciesDigest:    digest,
	}
	return fact, pool, observation
}

func TestEvidenceApplicabilitySingleScanIndependentOracle(t *testing.T) {
	fact, basePool, observation := applicabilityScanFixture()
	for _, name := range []string{"current", "nil", "empty", "duplicate", "missing", "nil-dependencies", "changed-revision", "wrong-hash", "wrong-id", "future-stale", "past-stale", "another-generation", "invalid-set", "other-definition", "raw-whitespace"} {
		t.Run(name, func(t *testing.T) {
			pool := CloneRuntimeOwnerRevisionSetPool(basePool)
			values := []RuntimeEvidenceApplicabilityObservation{observation.CloneRaw()}
			switch name {
			case "nil":
				values = nil
			case "empty":
				values = []RuntimeEvidenceApplicabilityObservation{}
			case "duplicate":
				values = append(values, observation.CloneRaw())
			case "missing":
				values[0].Missing, values[0].DependenciesPoolIndex, values[0].DependenciesDigest = true, nil, ""
			case "nil-dependencies":
				values[0].DependenciesPoolIndex, values[0].DependenciesDigest = nil, ""
			case "changed-revision":
				pool[0].RevisionSet.Entries[0].Revision += "-changed"
				pool[0].RevisionSet = pool[0].RevisionSet.WithHash()
				pool[0].Digest = StableRuntimeOwnerRevisionSetPoolDigest(pool[0].RevisionSet)
				values[0].DependenciesDigest = pool[0].Digest
			case "wrong-hash":
				values[0].Request.SourceEvidenceHash = "different-source"
			case "wrong-id":
				values[0].Request.SourceEvidenceID = "another-workspace-evidence"
			case "future-stale", "past-stale":
				stale := observation.CloneRaw()
				stale.Missing, stale.DependenciesPoolIndex, stale.DependenciesDigest = true, nil, ""
				stale.Request.EvidenceRevision = "3"
				if name == "past-stale" {
					stale.Request.EvidenceRevision = "1"
				}
				values = append(values, stale)
			case "another-generation":
				values[0].Request.ReconciliationRequestHash = "generation-b"
			case "invalid-set":
				pool[0].RevisionSet.SetHash = "invalid"
				pool[0].Digest = StableRuntimeOwnerRevisionSetPoolDigest(pool[0].RevisionSet)
				values[0].DependenciesDigest = pool[0].Digest
			case "other-definition":
				pool[0].RevisionSet.DefinitionRevision = "other-definition"
				pool[0].RevisionSet = pool[0].RevisionSet.WithHash()
				pool[0].Digest = StableRuntimeOwnerRevisionSetPoolDigest(pool[0].RevisionSet)
				values[0].DependenciesDigest = pool[0].Digest
			case "raw-whitespace":
				pool[0].RevisionSet.Entries[0].Revision += " "
				pool[0].Digest = StableRuntimeOwnerRevisionSetPoolDigest(pool[0].RevisionSet)
				values[0].DependenciesDigest = pool[0].Digest
			}
			for _, f := range []EvidenceFact{fact, {ID: fact.ID}, genCloneEvidenceFact(fact)} {
				compareApplicabilityScan(t, f, pool, values, []string{"", "1", "2", "3"})
				slices.Reverse(values)
				compareApplicabilityScan(t, f, pool, values, []string{"", "1", "2", "3"})
			}
			// JSON reload and repeat are ordinary cold queries, not a retained
			// PASS result. Same evidence ID with changed raw bytes cannot hit.
			body, _ := json.Marshal(values)
			var loaded []RuntimeEvidenceApplicabilityObservation
			if err := json.Unmarshal(body, &loaded); err != nil {
				t.Fatal(err)
			}
			compareApplicabilityScan(t, fact, pool, loaded, []string{"", "2"})
			changed := genCloneEvidenceFact(fact)
			changed.SourceRef = "same-id raw drift"
			compareApplicabilityScan(t, changed, pool, loaded, []string{"", "2"})
			compareApplicabilityScan(t, fact, pool, loaded, []string{"", "2"})
		})
	}
}

func TestEvidenceApplicabilitySingleScanPreservesStaleAndFreshFences(t *testing.T) {
	fact, pool, current := applicabilityScanFixture()
	stale := current.CloneRaw()
	stale.Request.EvidenceRevision = "1"
	stale.DependenciesPoolIndex, stale.DependenciesDigest = nil, ""
	stale.Missing = true
	values := []RuntimeEvidenceApplicabilityObservation{current, stale, current}
	if !RuntimeEvidenceHasStaleApplicability(fact, pool, values, "2") || RuntimeEvidenceHasObservedCurrentApplicability(fact, pool, values, "2") ||
		RuntimeEvidenceHasObservedApplicabilitySince(fact, pool, values, "2", "2") || RuntimeEvidenceHasFreshApplicability(fact, pool, values, "2", "2", "generation-a") {
		t.Fatal("byte restoration or repeated query revived stale evidence")
	}
	values = []RuntimeEvidenceApplicabilityObservation{current}
	if !RuntimeEvidenceHasFreshApplicability(fact, pool, values, "", "2", "generation-a") || !RuntimeEvidenceHasFreshApplicability(fact, pool, values, "2", "3", "generation-a") ||
		!RuntimeEvidenceHasObservedApplicabilitySince(fact, pool, values, "2", "2") || !RuntimeEvidenceHasObservedApplicabilitySince(fact, pool, values, "2", "3") ||
		RuntimeEvidenceHasFreshApplicability(fact, pool, values, "3", "3", "generation-a") ||
		RuntimeEvidenceHasFreshApplicability(fact, pool, values, "", "2", "generation-b") ||
		RuntimeEvidenceHasObservedApplicabilitySince(fact, pool, values, "", "") {
		t.Fatal("current query lost mutation-floor/revision/reconciliation fence")
	}
}

func applicabilityScanArchive(t testing.TB) ([]byte, string, map[string]struct{ RuntimeState RuntimeStateRecord }) {
	t.Helper()
	path := os.Getenv("WORKORCH_WORK_COMPILER_ARCHIVE")
	if path == "" {
		t.Skip("explicit read-only archive required")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var runs map[string]struct{ RuntimeState RuntimeStateRecord }
	if err := json.Unmarshal(body, &runs); err != nil || len(runs) == 0 {
		t.Fatalf("invalid archive: %v", err)
	}
	return body, path, runs
}

func TestEvidenceApplicabilitySingleScanReadOnlyArchive(t *testing.T) {
	body, path, runs := applicabilityScanArchive(t)
	for _, run := range runs {
		facts := run.RuntimeState.Facts
		all := append(append([]EvidenceFact(nil), facts.Evidence.Accepted...), facts.Evidence.Rejected...)
		for _, fact := range all {
			compareApplicabilityScan(t, fact, facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations, []string{"", fact.Revision, facts.EvidenceRevision})
			changed := genCloneEvidenceFact(fact)
			changed.SourceRef += "same-id drift"
			compareApplicabilityScan(t, changed, facts.EvidenceApplicabilityDependencyPool, facts.EvidenceApplicabilityObservations, []string{facts.EvidenceRevision})
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(body, after) {
		t.Fatal("read-only replay changed archive")
	}
}

func BenchmarkEvidenceApplicabilitySingleScan(b *testing.B) {
	fact, pool, observation := applicabilityScanFixture()
	for _, size := range []int{1, 32, 512} {
		observations := make([]RuntimeEvidenceApplicabilityObservation, size)
		for i := range observations {
			observations[i] = observation.CloneRaw()
		}
		for _, original := range []bool{true, false} {
			b.Run(fmt.Sprintf("observations_%d/original_%t", size, original), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					var got bool
					if original {
						got = referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasObservedApplicabilitySince(fact, pool, observations, "2", "2")
					} else {
						got = RuntimeEvidenceHasObservedApplicabilitySince(fact, pool, observations, "2", "2")
					}
					if !got {
						b.Fatal("current fixture rejected")
					}
				}
			})
		}
	}
}

func TestEvidenceApplicabilityRevisionWithoutConsumerDoesNotExpandFact(t *testing.T) {
	fact, pool, observation := applicabilityScanFixture()
	values := []RuntimeEvidenceApplicabilityObservation{observation}
	allocations := testing.AllocsPerRun(20, func() {
		if RuntimeEvidenceHasObservedApplicabilitySince(fact, pool, values, "3", "3") {
			t.Fatal("earlier observation supplied post-mutation proof")
		}
	})
	if allocations != 0 {
		t.Fatalf("no exact-revision consumer still expanded unrelated original fact: %v allocations", allocations)
	}
}

func FuzzEvidenceApplicabilitySingleScanOracle(f *testing.F) {
	for selector := uint8(0); selector < 8; selector++ {
		f.Add(selector, "source 原文\r\n", "2", "generation-a")
	}
	f.Fuzz(func(t *testing.T, selector uint8, raw, cutoff, generation string) {
		fact, pool, observation := applicabilityScanFixture()
		values := []RuntimeEvidenceApplicabilityObservation{observation.CloneRaw(), observation.CloneRaw()}
		switch selector % 8 {
		case 0:
			fact.SourceRef = raw
		case 1:
			values[0].Request.SourceEvidenceHash = raw
		case 2:
			values[0].Request.EvidenceRevision = raw
		case 3:
			values[0].Request.ReconciliationRequestHash = raw
		case 4:
			pool[0].RevisionSet.Entries[0].Revision = raw
			pool[0].RevisionSet = pool[0].RevisionSet.WithHash()
			pool[0].Digest = StableRuntimeOwnerRevisionSetPoolDigest(pool[0].RevisionSet)
			values[0].DependenciesDigest = pool[0].Digest
			values[1].DependenciesDigest = pool[0].Digest
		case 5:
			values[0].DependenciesPoolIndex = nil
			values[0].DependenciesDigest = ""
		case 6:
			pool[0].RevisionSet.SetHash = raw
		case 7:
			fact.ApplicabilityDependencies = nil
		}
		compareApplicabilityScan(t, fact, pool, values, []string{cutoff})
		if RuntimeEvidenceHasFreshApplicability(fact, pool, values, "", cutoff, generation) != referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasFreshApplicability(fact, pool, values, "", cutoff, generation) {
			t.Fatal("arbitrary source/fence changed fresh proof")
		}
	})
}
