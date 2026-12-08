package workorchruntimecontract

// Frozen pre-change predicates adapted to the single current pooled observation contract.
// referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasStaleApplicability is a pure audit predicate.
// Missing observations do not prove currentness. Once an exact source was observed stale,
// a later byte restoration cannot silently revive its old credit.
func referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasStaleApplicability(fact EvidenceFact, pool []RuntimeOwnerRevisionSetPoolEntry, observations []RuntimeEvidenceApplicabilityObservation, cutoff string) bool {
	if fact.ApplicabilityDependencies == nil {
		return false
	}
	for _, observation := range observations {
		if observation.Request.SourceEvidenceID != fact.ID || observation.Request.SourceEvidenceHash != StableRuntimeEvidenceFactHash(fact) || (cutoff != "" && observation.Request.EvidenceRevision > cutoff) {
			continue
		}
		if observation.Missing {
			return true
		}
		deps, err := ResolveRuntimeEvidenceApplicabilityDependencies(pool, observation)
		if err != nil || deps == nil {
			return true
		}
		matches, err := RuntimeOwnerRevisionSetMatchesCurrent(fact.ApplicabilityDependencies.OwnerRevisionSet, *deps)
		if err != nil || !matches {
			return true
		}
	}
	return false
}

// Evidence with resource dependencies requires an actual matching SM-2 owner
// observation. Dependency-free evidence has no resource to reobserve; nil
// never fabricates an observation for dependent evidence.
func referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasObservedCurrentApplicability(fact EvidenceFact, pool []RuntimeOwnerRevisionSetPoolEntry, observations []RuntimeEvidenceApplicabilityObservation, cutoff string) bool {
	if fact.ApplicabilityDependencies == nil {
		return true
	}
	if referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasStaleApplicability(fact, pool, observations, cutoff) {
		return false
	}
	for _, observation := range observations {
		deps, err := ResolveRuntimeEvidenceApplicabilityDependencies(pool, observation)
		if err == nil && observation.Request.SourceEvidenceID == fact.ID && observation.Request.SourceEvidenceHash == StableRuntimeEvidenceFactHash(fact) &&
			(cutoff == "" || observation.Request.EvidenceRevision <= cutoff) && !observation.Missing && deps != nil {
			return true
		}
	}
	return false
}

// referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasFreshApplicability is the consumption fence, not the
// historical audit predicate above. A matching observation remains fresh across
// read-only revisions as long as it falls in [minRevision, cutoff] and matches the
// active Resume/reconciliation generation.
func referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasFreshApplicability(fact EvidenceFact, pool []RuntimeOwnerRevisionSetPoolEntry, observations []RuntimeEvidenceApplicabilityObservation, minRevision, cutoff, reconciliationRequestHash string) bool {
	if fact.ApplicabilityDependencies == nil {
		return true
	}
	if cutoff == "" || EvidenceRevisionAfter(minRevision, cutoff) || referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasStaleApplicability(fact, pool, observations, cutoff) {
		return false
	}
	for _, observation := range observations {
		deps, err := ResolveRuntimeEvidenceApplicabilityDependencies(pool, observation)
		if err == nil && observation.Request.SourceEvidenceID == fact.ID && observation.Request.SourceEvidenceHash == StableRuntimeEvidenceFactHash(fact) &&
			observation.Request.EvidenceRevision != "" &&
			!EvidenceRevisionAfter(minRevision, observation.Request.EvidenceRevision) &&
			!EvidenceRevisionAfter(observation.Request.EvidenceRevision, cutoff) &&
			observation.Request.ReconciliationRequestHash == reconciliationRequestHash &&
			!observation.Missing && deps != nil {
			matches, matchErr := RuntimeOwnerRevisionSetMatchesCurrent(fact.ApplicabilityDependencies.OwnerRevisionSet, *deps)
			if matchErr == nil && matches {
				return true
			}
		}
	}
	return false
}

// Facts-only proof predicates have no reconciliation ledger authority. Require
// an observation within [minRevision, cutoff] here; aggregate admission checks
// the exact reconciliation generation with referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasFreshApplicability.
func referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasObservedApplicabilitySince(fact EvidenceFact, pool []RuntimeOwnerRevisionSetPoolEntry, observations []RuntimeEvidenceApplicabilityObservation, minRevision, cutoff string) bool {
	if fact.ApplicabilityDependencies == nil {
		return true
	}
	if cutoff == "" || EvidenceRevisionAfter(minRevision, cutoff) {
		return false
	}
	for _, observation := range observations {
		if observation.Request.SourceEvidenceID == fact.ID &&
			observation.Request.EvidenceRevision != "" &&
			!EvidenceRevisionAfter(minRevision, observation.Request.EvidenceRevision) &&
			!EvidenceRevisionAfter(observation.Request.EvidenceRevision, cutoff) &&
			referenceApplicabilityBeforeSingleScanRuntimeEvidenceHasFreshApplicability(fact, pool, observations, minRevision, cutoff, observation.Request.ReconciliationRequestHash) {
			return true
		}
	}
	return false
}
