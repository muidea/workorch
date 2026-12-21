package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
)

// cacheLayoutJSON only reorders compiler-generated JSON objects. Scalars are
// copied as encoded bytes, arrays retain their semantic order, and file bodies
// are never parsed as JSON. No mutable state or cross-request cache is involved.
func cacheLayoutJSON(raw []byte, path string) ([]byte, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || !json.Valid(raw) {
		return nil, fmt.Errorf("invalid compiled cache-layout JSON")
	}
	switch raw[0] {
	case '{':
		decoder := json.NewDecoder(bytes.NewReader(raw))
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		type field struct {
			key   string
			value json.RawMessage
		}
		var fields []field
		seen := map[string]bool{}
		for decoder.More() {
			token, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := token.(string)
			if !ok || seen[key] {
				return nil, fmt.Errorf("duplicate compiled cache-layout field")
			}
			seen[key] = true
			var value json.RawMessage
			if err = decoder.Decode(&value); err != nil {
				return nil, err
			}
			fields = append(fields, field{key, value})
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		if _, err := decoder.Token(); err != io.EOF {
			return nil, fmt.Errorf("trailing compiled cache-layout value")
		}
		first, last := cacheLayoutOrder(path)
		rank := func(key string) int {
			if i := slices.Index(first, key); i >= 0 {
				return i
			}
			if i := slices.Index(last, key); i >= 0 {
				return len(first) + 1 + i
			}
			return len(first)
		}
		slices.SortStableFunc(fields, func(a, b field) int { return rank(a.key) - rank(b.key) })
		var out bytes.Buffer
		out.WriteByte('{')
		for i, f := range fields {
			if i > 0 {
				out.WriteByte(',')
			}
			key, _ := json.Marshal(f.key)
			out.Write(key)
			out.WriteByte(':')
			value, err := cacheLayoutJSON(f.value, path+"/"+f.key)
			if err != nil {
				return nil, err
			}
			out.Write(value)
		}
		out.WriteByte('}')
		return out.Bytes(), nil
	case '[':
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
		var out bytes.Buffer
		out.WriteByte('[')
		for i, item := range items {
			if i > 0 {
				out.WriteByte(',')
			}
			value, err := cacheLayoutJSON(item, path+"/[]")
			if err != nil {
				return nil, err
			}
			out.Write(value)
		}
		out.WriteByte(']')
		return out.Bytes(), nil
	default:
		return append([]byte(nil), raw...), nil
	}
}

func cacheLayoutOrder(path string) (first, last []string) {
	switch path {
	case "semantic-shared-files":
		return []string{"workspaceId", "runId", "definitionRevision", "sharedFiles", "sharedFileReferenceRule", "definitionSeed", "contextEncoding", "soul"}, nil
	case "semantic-shared-files/sharedFiles/[]":
		return []string{"targetRef", "content"}, []string{"contentHash"}
	case "semantic-authority":
		return []string{"referenceRule", "workContext", "manifest"},
			[]string{"planStep", "outputInstruction", "sharedFileRefs", "intentRefs", "batchId", "batchSequence", "batchCoverageWorkItemIds"}
	case "semantic-authority/workContext/content":
		return []string{"ProtocolRef", "Snapshots", "reviewSnapshots"}, []string{"SnapshotObservations", "reviewSnapshotObservations", "ManifestRevision"}
	case "semantic-authority/workContext/content/Snapshots/[]", "semantic-authority/workContext/content/reviewSnapshots/[]":
		return []string{"TargetRef", "Content"}, []string{"ContentHash"}
	case "semantic-authority/manifest":
		return []string{"schemaVersion", "definitionRevision", "definitionSeedHash", "operationContractRevision", "allowedOwnerModuleIds", "allowedOperationKinds", "allowedTargetPolicies", "ownerCatalogs", "validationGenerationContexts", "recipeDeclarations"},
			[]string{"coverageItems", "failureInputReviewSubjectHash", "hash", "proofObligations", "implementationPurpose"}
	case "semantic-authority/manifest/validationGenerationContexts/[]", "operations/context/validationGenerationContexts/[]":
		return []string{"coverageInstruction", "ownerModuleId", "validationRecipeId", "context"}, []string{"requiredCoverage", "catalogSnapshotId", "requirementHashes", "fileRefs"}
	case "semantic-authority/manifest/validationGenerationContexts/[]/context", "operations/context/validationGenerationContexts/[]/context":
		return nil, []string{"ObservedRevision"}
	case "semantic-authority/manifest/validationGenerationContexts/[]/context/Files/[]", "operations/context/validationGenerationContexts/[]/context/Files/[]":
		return []string{"targetRef", "content"}, []string{"contentHash"}
	case "operations-shared":
		return []string{"workspaceId", "runId", "definitionRevision", "sharedFiles", "sharedFileReferenceRule", "activation", "changeReview"}, nil
	case "operations-shared/sharedFiles/[]":
		return []string{"targetRef", "content"}, []string{"contentHash"}
	case "operations-shared/changeReview":
		return []string{"workspaceId", "runId", "definitionRevision", "current"}, []string{"changes", "changeReviewFileRefs", "changeReviewBaselineRefs", "changeReviewValueRefs"}
	case "operations":
		return []string{"outputContract"}, []string{"context", "decision", "transaction"}
	case "operations/outputContract":
		return []string{"state", "effectPolicy", "maxOperationCount", "operationSetPolicy", "structuredOutputInstruction", "canonicalWireLayout", "wireRules", "forbiddenTopLevelFields", "operationContracts"},
			[]string{"requiredOperationSequence", "manifestHash", "wireContractHash"}
	case "operations/context":
		return []string{"requiredState", "currentStage", "requiredEffectScopes", "requiredEvidenceKinds", "implementationIntent", "validationProofPreparations", "allowedAcceptedEvidenceRefs", "targetSelectionInstruction"},
			[]string{"validationGenerationContexts", "repairDirective", "resources", "evidenceRevision", "focus"}
	}
	if strings.Contains(path, "/schema/") && strings.HasSuffix(path, "/properties") {
		return nil, []string{"manifestHash", "wireContractHash", "requiredOperationRef", "batchId", "batchSequence", "prospectiveConstraintRefs"}
	}
	return nil, nil
}

// The sole duplicate removed by v4 is decision.Focus, after exact byte equality
// with context.focus has been proved. The full current focus remains in C3.
// A closed local reference states where it lives; this is not an authority ref.
func compactRuntimeDecisionFocus(raw []byte) ([]byte, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	var decision, context map[string]json.RawMessage
	if err := json.Unmarshal(root["decision"], &decision); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(root["context"], &context); err != nil {
		return nil, err
	}
	if len(decision["Focus"]) == 0 || !bytes.Equal(decision["Focus"], context["focus"]) {
		return raw, nil
	}
	delete(decision, "Focus")
	decision["FocusRef"] = json.RawMessage(`"context.focus"`)
	body, err := json.Marshal(decision)
	if err != nil {
		return nil, err
	}
	root["decision"] = body
	return json.Marshal(root)
}
