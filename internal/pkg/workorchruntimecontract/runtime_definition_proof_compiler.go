package workorchruntimecontract

// Immutable Definition inputs and their compiled declaration only. Current
// catalog acquisition/repair choices, joins and credit remain outside it.
type runtimeDefinitionProofCompilation struct {
	revision string
	item     RuntimeCoverageItem
	source   RuntimeDefinitionFocus
	result   RuntimeSemanticProofObligation
}

func compileRuntimeDefinitionProofInSession(revision string, item RuntimeCoverageItem, source RuntimeDefinitionFocus, session *runtimeSemanticValidationSession) (RuntimeSemanticProofObligation, error) {
	if session != nil {
		for _, entry := range session.definitionProofs {
			if entry.revision == revision && runtimeRawEqual(entry.item, item) && runtimeRawEqual(entry.source, source) {
				return genCloneRuntimeSemanticProofObligation(entry.result), nil
			}
		}
	}
	result, err := compileRuntimeSemanticDefinitionProofObligation(revision, item, source)
	if err != nil {
		return RuntimeSemanticProofObligation{}, err
	}
	if session != nil {
		session.definitionProofs = append(session.definitionProofs, runtimeDefinitionProofCompilation{
			revision: revision, item: genCloneRuntimeCoverageItem(item), source: genCloneRuntimeDefinitionFocus(source),
			result: genCloneRuntimeSemanticProofObligation(result),
		})
	}
	return result, nil
}
