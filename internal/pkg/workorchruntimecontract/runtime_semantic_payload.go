package workorchruntimecontract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
)

var (
	runtimeSemanticTopLevelFields = []string{"batchCoverageWorkItemIds", "batchId", "batchSequence", "coverageOrder", "definitionSeedHash", "diagnosticMessage", "documentKind", "gapKind", "implementationPurpose", "implementationIntent", "manifestHash", "offendingItemRefs", "planStep", "prerequisiteClaims", "proposals", "resultKind", "schemaVersion"}
	runtimeSemanticProposalFields = []string{"coverageWorkItemId", "declarationRef", "operationKind", "operationVariantId", "ownerModuleId", "requiredEvidenceKinds", "target", "validationRecipeId", "validationInputReview"}
	runtimeSemanticTargetFields   = []string{"exactTargetRefs", "ownerScopeTargetRefs", "ownerSelectorRefs", "policy", "prospectiveConstraintRefs", "prospectiveTargetRefs"}
)

type runtimeSemanticPlanPayload struct {
	DocumentKind             RuntimeProviderDocumentKind             `json:"documentKind"`
	SchemaVersion            string                                  `json:"schemaVersion"`
	ManifestHash             string                                  `json:"manifestHash"`
	DefinitionSeedHash       string                                  `json:"definitionSeedHash"`
	PlanStep                 RuntimeSemanticPlanStep                 `json:"planStep,omitempty"`
	BatchID                  string                                  `json:"batchId,omitempty"`
	BatchSequence            *int                                    `json:"batchSequence,omitempty"`
	BatchCoverageWorkItemIDs []common.CoverageWorkItemID             `json:"batchCoverageWorkItemIds,omitempty"`
	CoverageOrder            []common.CoverageWorkItemID             `json:"coverageOrder,omitempty"`
	ImplementationPurpose    RuntimeImplementationWorkPurpose        `json:"implementationPurpose,omitempty"`
	ImplementationIntent     *runtimeImplementationIntentPayload     `json:"implementationIntent,omitempty"`
	Proposals                []runtimeSemanticProposalPayload        `json:"proposals"`
	ResultKind               *string                                 `json:"resultKind,omitempty"`
	GapKind                  *RuntimeDefinitionGapKind               `json:"gapKind,omitempty"`
	OffendingItemRefs        []string                                `json:"offendingItemRefs,omitempty"`
	PrerequisiteClaims       []RuntimeDefinitionGapPrerequisiteClaim `json:"prerequisiteClaims,omitempty"`
	DiagnosticMessage        *string                                 `json:"diagnosticMessage,omitempty"`
}

func isRawJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

type runtimeSemanticProposalPayload struct {
	CoverageWorkItemID    common.CoverageWorkItemID            `json:"coverageWorkItemId"`
	OwnerModuleID         string                               `json:"ownerModuleId"`
	OperationKind         string                               `json:"operationKind"`
	OperationVariantID    string                               `json:"operationVariantId,omitempty"`
	Target                runtimeSemanticTargetPayload         `json:"target"`
	RequiredEvidenceKinds []string                             `json:"requiredEvidenceKinds"`
	ValidationRecipeID    string                               `json:"validationRecipeId,omitempty"`
	DeclarationRef        string                               `json:"declarationRef"`
	ValidationInputReview *runtimeValidationInputReviewPayload `json:"validationInputReview,omitempty"`
}

type runtimeSemanticTargetPayload struct {
	Policy                    RuntimeOperationTargetPolicy `json:"policy"`
	ExactTargetRefs           []string                     `json:"exactTargetRefs,omitempty"`
	OwnerScopeTargetRefs      []string                     `json:"ownerScopeTargetRefs,omitempty"`
	OwnerSelectorRefs         []string                     `json:"ownerSelectorRefs,omitempty"`
	ProspectiveConstraintRefs []string                     `json:"prospectiveConstraintRefs,omitempty"`
	ProspectiveTargetRefs     []string                     `json:"prospectiveTargetRefs,omitempty"`
}

// deriveRuntimeSemanticProposalEffects compiles the internal proposal effect
// from sealed owner facts. It is deliberately used only after strict wire
// decoding; the provider never submits this value.
func deriveRuntimeSemanticProposalEffects(manifest RuntimeSemanticPlanManifest, value runtimeSemanticProposalPayload) []RuntimeEffectScope {
	proposal := RuntimeSemanticProofProposal{
		OwnerModuleID: value.OwnerModuleID, OperationKind: value.OperationKind,
		OperationVariantID: value.OperationVariantID, ValidationRecipeID: value.ValidationRecipeID,
		RequiredEvidenceKinds: value.RequiredEvidenceKinds,
	}
	for _, catalog := range manifest.OwnerCatalogs {
		if catalog.OwnerModuleID != proposal.OwnerModuleID {
			continue
		}
		if proposal.ValidationRecipeID != "" {
			if surface, ok := RuntimeValidationSurfaceForID(catalog.ValidationSurfaces, proposal.ValidationRecipeID); ok {
				effect := NormalizeRuntimeEffectScope(surface.EffectScope)
				if effect != RuntimeEffectUnknown {
					return []RuntimeEffectScope{effect}
				}
			}
		}
		if proposal.OperationVariantID != "" {
			if contract, ok := RuntimeOperationContractForKind(proposal.OperationKind); ok {
				for _, variant := range contract.Variants {
					if variant.ID == proposal.OperationVariantID {
						effect := NormalizeRuntimeEffectScope(variant.EffectScope)
						if effect != RuntimeEffectUnknown {
							return []RuntimeEffectScope{effect}
						}
					}
				}
			}
		}
		break
	}
	for _, kind := range value.RequiredEvidenceKinds {
		if kind == EvidenceKindStateChange {
			return []RuntimeEffectScope{RuntimeEffectWorkspaceDurable}
		}
	}
	return []RuntimeEffectScope{RuntimeEffectNone}
}

// DecodeRuntimeSemanticPlanPayloadWithManifest is the sole strict semantic
// document decoder. It is pure and returns proposal facts only; no binding,
// retry, action or terminal decision can be produced here.
func DecodeRuntimeSemanticPlanPayloadWithManifest(manifest RuntimeSemanticPlanManifest, payload []byte) (RuntimeSemanticPlanDocument, error) {
	manifest = manifest.Normalized()
	if err := manifest.Validate(); err != nil {
		return RuntimeSemanticPlanDocument{}, &RuntimeCandidatePayloadDiagnostic{Path: "$", Actual: "unsealed_semantic_manifest", Cause: err}
	}
	if err := validateRuntimeSemanticPayloadFields(payload); err != nil {
		return RuntimeSemanticPlanDocument{}, err
	}
	var wire runtimeSemanticPlanPayload
	if err := strictDecodeRuntimeCandidatePayload(payload, &wire); err != nil {
		field := runtimeCandidatePayloadUnknownField(err)
		path := "$"
		if field != "" {
			path = "$." + field
		}
		return RuntimeSemanticPlanDocument{}, &RuntimeCandidatePayloadDiagnostic{Path: path, Actual: strings.TrimSpace(err.Error()), Allowed: runtimeSemanticTopLevelFields, Cause: err}
	}
	if wire.DocumentKind != RuntimeProviderDocumentSemanticPlan {
		return RuntimeSemanticPlanDocument{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.documentKind", Actual: string(wire.DocumentKind), Allowed: []string{string(RuntimeProviderDocumentSemanticPlan)}, Cause: fmt.Errorf("runtime semantic document kind is invalid")}
	}
	if wire.PlanStep == RuntimeSemanticPlanStepCoverageOrder && len(wire.CoverageOrder) == 0 {
		return RuntimeSemanticPlanDocument{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.coverageOrder", Actual: "missing_or_empty", Allowed: []string{"complete ordered CWI list"}, Cause: fmt.Errorf("runtime semantic plan must include provider-authored coverage order")}
	}
	document := RuntimeSemanticPlanDocument{
		SchemaVersion: wire.SchemaVersion, ManifestHash: wire.ManifestHash, DefinitionSeedHash: wire.DefinitionSeedHash,
		BatchID: wire.BatchID, BatchSequence: runtimeSemanticBatchSequence(wire.BatchSequence), BatchCoverageWorkItemIDs: cloneNonEmptySlice(wire.BatchCoverageWorkItemIDs),
		PlanStep:              wire.PlanStep,
		CoverageOrder:         cloneNonEmptySlice(wire.CoverageOrder),
		ImplementationPurpose: wire.ImplementationPurpose,
		ImplementationIntent:  nil,
		Proposals:             make([]RuntimeSemanticProofProposal, 0, len(wire.Proposals)),
	}
	intent, err := wire.ImplementationIntent.compile(manifest)
	if err != nil {
		var semanticViolation *RuntimeSemanticProposalViolationError
		if errors.As(err, &semanticViolation) {
			return RuntimeSemanticPlanDocument{}, runtimeSemanticPayloadAdmissionDiagnostic(err, document.PlanStep)
		}
		return RuntimeSemanticPlanDocument{}, &RuntimeCandidatePayloadDiagnostic{Path: "$.implementationIntent", Actual: "unbound_work_source", Cause: err}
	}
	document.ImplementationIntent = intent
	for index, value := range wire.Proposals {
		proposal := RuntimeSemanticProofProposal{
			CoverageWorkItemID: value.CoverageWorkItemID, OwnerModuleID: value.OwnerModuleID,
			OperationKind: value.OperationKind, OperationVariantID: value.OperationVariantID,
			Target: RuntimeOperationTargetAuthorization{
				Policy:                    value.Target.Policy,
				ExactTargetRefs:           cloneNonEmptySlice(value.Target.ExactTargetRefs),
				OwnerScopeTargetRefs:      cloneNonEmptySlice(value.Target.OwnerScopeTargetRefs),
				OwnerSelectorRefs:         cloneNonEmptySlice(value.Target.OwnerSelectorRefs),
				ProspectiveConstraintRefs: cloneNonEmptySlice(value.Target.ProspectiveConstraintRefs),
				ProspectiveTargetRefs:     cloneNonEmptySlice(value.Target.ProspectiveTargetRefs),
			},
			RequiredEvidenceKinds: value.RequiredEvidenceKinds, RequiredEffectScopes: deriveRuntimeSemanticProposalEffects(manifest, value),
			ValidationRecipeID: value.ValidationRecipeID,
			DeclarationRef:     value.DeclarationRef,
		}
		review, err := value.ValidationInputReview.compile(proposal, manifest.OwnerCatalogs)
		if err != nil {
			return RuntimeSemanticPlanDocument{}, runtimeSemanticPayloadAdmissionDiagnostic(runtimeSemanticInputReviewViolation(proposal, index, err), document.PlanStep)
		}
		proposal.ValidationInputReview = review
		document.Proposals = append(document.Proposals, proposal)
	}
	if err := document.ValidateAgainstManifest(manifest); err != nil {
		return RuntimeSemanticPlanDocument{}, runtimeSemanticPayloadAdmissionDiagnostic(err, document.PlanStep)
	}
	return document, nil
}

func runtimeSemanticPayloadAdmissionDiagnostic(err error, planStep ...RuntimeSemanticPlanStep) error {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		var facts []RuntimeSemanticContractViolation
		var first *RuntimeCandidatePayloadDiagnostic
		for _, item := range joined.Unwrap() {
			diagnostic := runtimeSemanticPayloadAdmissionDiagnostic(item, planStep...)
			var value *RuntimeCandidatePayloadDiagnostic
			if !errors.As(diagnostic, &value) || len(value.SemanticViolations) == 0 {
				return diagnostic
			}
			if first == nil {
				first = value
			}
			facts = append(facts, value.SemanticViolations...)
		}
		if len(facts) > 32 {
			return &RuntimeCandidatePayloadDiagnostic{Path: "$.proposals", Actual: "independent_violation_capacity_exceeded", Required: []string{"at most 32 independently attributable correction violations"}, Cause: err}
		}
		if first != nil {
			first.SemanticViolations = facts
			first.Cause = err
			return first
		}
	}
	var existing *RuntimeCandidatePayloadDiagnostic
	if errors.As(err, &existing) {
		return existing
	}
	var dependencyOrder *RuntimeSemanticDependencyOrderError
	if errors.As(err, &dependencyOrder) {
		violation := dependencyOrder.Violation()
		return &RuntimeCandidatePayloadDiagnostic{
			Path:               violation.Path,
			Actual:             fmt.Sprintf("%s at %d before %s at %d", violation.RequiredAfterID, violation.ActualAfterPosition, violation.RequiredBeforeID, violation.ActualBeforePosition),
			Required:           []string{fmt.Sprintf("%s before %s", violation.RequiredBeforeID, violation.RequiredAfterID)},
			SemanticViolations: []RuntimeSemanticContractViolation{violation},
			Cause:              err,
		}
	}
	var proposalConstraint *RuntimeSemanticProposalViolationError
	if errors.As(err, &proposalConstraint) {
		violation := proposalConstraint.Violation()
		if strings.Contains(violation.Path, ".diagnosticSources[") && strings.HasSuffix(violation.Path, ".inputTargetRefs") {
			violation.Path = strings.TrimSuffix(violation.Path, ".inputTargetRefs") + ".supportingInputTargetRefs"
		}
		return &RuntimeCandidatePayloadDiagnostic{
			Path: violation.Path, Actual: violation.Actual, Allowed: append([]string(nil), violation.Allowed...),
			Required: append([]string(nil), violation.Required...), SemanticViolations: []RuntimeSemanticContractViolation{violation}, Cause: err,
		}
	}
	if len(planStep) > 0 && planStep[0] == RuntimeSemanticPlanStepCoverageOrder {
		return &RuntimeCandidatePayloadDiagnostic{
			Path:    "$",
			Actual:  "contract_violation",
			Allowed: []string{"coverageOrder", "definitionSeedHash", "documentKind", "implementationIntent", "implementationPurpose", "manifestHash", "planStep", "proposals", "schemaVersion"},
			Cause:   err,
		}
	}
	return &RuntimeCandidatePayloadDiagnostic{Path: "$.proposals", Actual: "contract_violation", Allowed: runtimeSemanticProposalFields, Cause: err}
}

// EncodeRuntimeSemanticPlanPayloadWithManifest is used by deterministic
// fixtures and mock providers. Production decoding always uses the strict path
// above and never trusts this encoder as authority.
func EncodeRuntimeSemanticPlanPayloadWithManifest(manifest RuntimeSemanticPlanManifest, document RuntimeSemanticPlanDocument) ([]byte, error) {
	manifest = manifest.Normalized()
	document = document.Normalized()
	if err := document.ValidateAgainstManifest(manifest); err != nil {
		return nil, err
	}
	wire := runtimeSemanticPlanPayload{
		DocumentKind: RuntimeProviderDocumentSemanticPlan, SchemaVersion: document.SchemaVersion,
		ManifestHash: document.ManifestHash, DefinitionSeedHash: document.DefinitionSeedHash,
		BatchID: document.BatchID, BatchCoverageWorkItemIDs: append([]common.CoverageWorkItemID(nil), document.BatchCoverageWorkItemIDs...),
		PlanStep:              document.PlanStep,
		ImplementationPurpose: document.ImplementationPurpose,
		ImplementationIntent:  runtimeImplementationIntentToWire(document.ImplementationIntent),
		Proposals:             make([]runtimeSemanticProposalPayload, 0, len(document.Proposals)),
	}
	if document.PlanStep == RuntimeSemanticPlanStepCoverageOrder {
		wire.CoverageOrder = append([]common.CoverageWorkItemID(nil), document.CoverageOrder...)
	} else if document.PlanStep == RuntimeSemanticPlanStepProofBatch {
		sequence := document.BatchSequence
		wire.BatchSequence = &sequence
	}
	for _, value := range document.Proposals {
		review, err := runtimeValidationInputReviewToWire(value.ValidationInputReview, value, manifest.OwnerCatalogs)
		if err != nil {
			return nil, err
		}
		wire.Proposals = append(wire.Proposals, runtimeSemanticProposalPayload{
			CoverageWorkItemID: value.CoverageWorkItemID, OwnerModuleID: value.OwnerModuleID,
			OperationKind: value.OperationKind, OperationVariantID: value.OperationVariantID,
			Target: runtimeSemanticTargetPayload{
				Policy: value.Target.Policy, ExactTargetRefs: value.Target.ExactTargetRefs,
				OwnerScopeTargetRefs: value.Target.OwnerScopeTargetRefs, OwnerSelectorRefs: value.Target.OwnerSelectorRefs,
				ProspectiveConstraintRefs: value.Target.ProspectiveConstraintRefs, ProspectiveTargetRefs: value.Target.ProspectiveTargetRefs,
			},
			RequiredEvidenceKinds: value.RequiredEvidenceKinds,
			ValidationRecipeID:    value.ValidationRecipeID,
			DeclarationRef:        value.DeclarationRef,
			ValidationInputReview: review,
		})
	}
	return json.Marshal(wire)
}

func runtimeSemanticBatchSequence(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

func validateRuntimeSemanticPayloadFields(payload []byte) error {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return &RuntimeCandidatePayloadDiagnostic{Path: "$", Actual: strings.TrimSpace(err.Error()), Allowed: runtimeSemanticTopLevelFields, Cause: err}
	}
	var planStep RuntimeSemanticPlanStep
	if raw, found := envelope["planStep"]; found && !isRawJSONNull(raw) {
		_ = json.Unmarshal(raw, &planStep)
	}
	var allowed, nullOnly []string
	required := []string{"documentKind", "schemaVersion", "manifestHash", "definitionSeedHash", "planStep", "proposals"}
	switch planStep {
	case RuntimeSemanticPlanStepCoverageOrder:
		allowed = []string{"coverageOrder", "definitionSeedHash", "documentKind", "implementationIntent", "implementationPurpose", "manifestHash", "planStep", "proposals", "schemaVersion"}
		required = append(required, "coverageOrder")
		nullOnly = []string{"batchCoverageWorkItemIds", "batchId", "batchSequence", "diagnosticMessage", "gapKind", "offendingItemRefs", "prerequisiteClaims", "resultKind"}
	case RuntimeSemanticPlanStepProofBatch:
		allowed = []string{"batchCoverageWorkItemIds", "batchId", "batchSequence", "definitionSeedHash", "documentKind", "manifestHash", "planStep", "proposals", "schemaVersion"}
		required = append(required, "batchId", "batchSequence", "batchCoverageWorkItemIds")
		nullOnly = []string{"coverageOrder", "diagnosticMessage", "gapKind", "implementationIntent", "implementationPurpose", "offendingItemRefs", "prerequisiteClaims", "resultKind"}
	default:
		allowed = []string{"batchCoverageWorkItemIds", "batchId", "batchSequence", "coverageOrder", "definitionSeedHash", "documentKind", "implementationIntent", "implementationPurpose", "manifestHash", "planStep", "proposals", "schemaVersion"}
		nullOnly = []string{"diagnosticMessage", "gapKind", "offendingItemRefs", "prerequisiteClaims", "resultKind"}
	}
	if err := validateRuntimeSemanticObjectFieldsWithNullOnly("$", envelope, allowed, required, nullOnly); err != nil {
		return err
	}
	if raw, exists := envelope["implementationIntent"]; exists && !isRawJSONNull(raw) {
		var intent map[string]json.RawMessage
		if err := json.Unmarshal(raw, &intent); err != nil || intent == nil {
			return &RuntimeCandidatePayloadDiagnostic{Path: "$.implementationIntent", Actual: "non_object", Cause: err}
		}
		if err := validateRuntimeSemanticObjectFields("$.implementationIntent", intent, []string{"remainingWork", "reason", "requirementReviews", "selectedRequirementRefs", "previousRoundReview", "uncertainty", "dependencyTargetRefs"}, []string{"remainingWork", "reason"}); err != nil {
			return err
		}
		if rawRefs, exists := intent["dependencyTargetRefs"]; exists && !isRawJSONNull(rawRefs) {
			if err := validateRuntimeDependencyRefsPayload(rawRefs); err != nil {
				return err
			}
		}
		if rawUncertainty, exists := intent["uncertainty"]; exists && !isRawJSONNull(rawUncertainty) {
			var fields map[string]json.RawMessage
			if json.Unmarshal(rawUncertainty, &fields) != nil || fields == nil {
				return fmt.Errorf("implementation uncertainty must be an object")
			}
			if err := validateRuntimeSemanticObjectFields("$.implementationIntent.uncertainty", fields, []string{"kind", "targetRefs"}, []string{"kind"}); err != nil {
				return err
			}
			if rawRefs, exists := fields["targetRefs"]; exists && !isRawJSONNull(rawRefs) {
				if err := validateRuntimeDependencyRefsPayload(rawRefs); err != nil {
					return err
				}
			}
		}
		if rawReview, exists := intent["previousRoundReview"]; exists && !isRawJSONNull(rawReview) {
			var review map[string]json.RawMessage
			if err := json.Unmarshal(rawReview, &review); err != nil || review == nil {
				return fmt.Errorf("previous implementation review must be an object")
			}
			if err := validateRuntimeSemanticObjectFields("$.implementationIntent.previousRoundReview", review, []string{"outcome", "reason"}, []string{"outcome", "reason"}); err != nil {
				return err
			}
		}
		if rawReviews, exists := intent["requirementReviews"]; exists && !isRawJSONNull(rawReviews) {
			var reviews []json.RawMessage
			if err := json.Unmarshal(rawReviews, &reviews); err != nil || reviews == nil {
				return &RuntimeCandidatePayloadDiagnostic{Path: "$.implementationIntent.requirementReviews", Actual: "non_array", Cause: err}
			}
			for n, rawReview := range reviews {
				path := fmt.Sprintf("$.implementationIntent.requirementReviews[%d]", n)
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(rawReview, &fields); err != nil || fields == nil {
					return &RuntimeCandidatePayloadDiagnostic{Path: path, Actual: "non_object", Cause: err}
				}
				if err := validateRuntimeSemanticObjectFields(path, fields, []string{"requirementRef", "workRequired"}, []string{"requirementRef", "workRequired"}); err != nil {
					return err
				}
				value := bytes.TrimSpace(fields["workRequired"])
				if !bytes.Equal(value, []byte("true")) && !bytes.Equal(value, []byte("false")) {
					return &RuntimeCandidatePayloadDiagnostic{Path: path + ".workRequired", Actual: "non_boolean", Cause: fmt.Errorf("original requirement review must explicitly propose a boolean")}
				}
			}
		}
	}
	var proposals []json.RawMessage
	if err := json.Unmarshal(envelope["proposals"], &proposals); err != nil || proposals == nil {
		return &RuntimeCandidatePayloadDiagnostic{Path: "$.proposals", Actual: "non_array", Allowed: []string{"array"}, Cause: err}
	}
	for idx, raw := range proposals {
		var proposal map[string]json.RawMessage
		if err := json.Unmarshal(raw, &proposal); err != nil || proposal == nil {
			return &RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("$.proposals[%d]", idx), Actual: "non_object", Allowed: []string{"object"}, Cause: err}
		}
		if err := validateRuntimeSemanticObjectFields(fmt.Sprintf("$.proposals[%d]", idx), proposal, runtimeSemanticProposalFields, []string{"coverageWorkItemId", "ownerModuleId", "operationKind", "target", "requiredEvidenceKinds", "declarationRef"}); err != nil {
			return err
		}
		if review, exists := proposal["validationInputReview"]; exists && !isRawJSONNull(review) {
			if err := validateRuntimeValidationInputReviewPayload(fmt.Sprintf("$.proposals[%d].validationInputReview", idx), review); err != nil {
				return err
			}
		}
		var target map[string]json.RawMessage
		if err := json.Unmarshal(proposal["target"], &target); err != nil || target == nil {
			return &RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("$.proposals[%d].target", idx), Actual: "non_object", Allowed: []string{"object"}, Cause: err}
		}
		if err := validateRuntimeSemanticObjectFields(fmt.Sprintf("$.proposals[%d].target", idx), target, runtimeSemanticTargetFields, []string{"policy"}); err != nil {
			return err
		}
		var targetPolicy string
		if rawPolicy, hasPolicy := target["policy"]; hasPolicy {
			_ = json.Unmarshal(rawPolicy, &targetPolicy)
		}
		if rawRefs, found := target["prospectiveTargetRefs"]; found && !isRawJSONNull(rawRefs) {
			var refs []string
			if err := json.Unmarshal(rawRefs, &refs); err != nil {
				return &RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("$.proposals[%d].target.prospectiveTargetRefs", idx), Actual: "non_string_array", Allowed: []string{"bounded unique string array"}, Cause: err}
			}
			if len(refs) > 0 || strings.TrimSpace(targetPolicy) == string(RuntimeOperationTargetPolicyProspectiveOwnerTarget) {
				normalized := normalizeStrings(refs)
				if len(refs) == 0 || len(refs) > RuntimeProspectiveTargetRefsMaxCount || len(normalized) != len(refs) {
					return &RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("$.proposals[%d].target.prospectiveTargetRefs", idx), Actual: "empty_duplicate_or_out_of_bound", Allowed: []string{fmt.Sprintf("1..%d unique non-empty target refs", RuntimeProspectiveTargetRefsMaxCount)}, Cause: fmt.Errorf("runtime semantic prospective target set is invalid")}
				}
				for refIndex, ref := range refs {
					if strings.TrimSpace(ref) != ref || !runtimeProspectiveTargetRefValid(ref) {
						return &RuntimeCandidatePayloadDiagnostic{Path: fmt.Sprintf("$.proposals[%d].target.prospectiveTargetRefs[%d]", idx, refIndex), Actual: ref, Allowed: []string{"canonical workspace-relative target ref"}, Cause: fmt.Errorf("runtime semantic prospective target ref is invalid")}
					}
				}
			}
		}
	}
	return nil
}

func validateRuntimeSemanticObjectFields(path string, object map[string]json.RawMessage, allowed, required []string) error {
	return validateRuntimeSemanticObjectFieldsWithNullOnly(path, object, allowed, required, nil)
}

func validateRuntimeSemanticObjectFieldsWithNullOnly(path string, object map[string]json.RawMessage, allowed, required, nullOnly []string) error {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, field := range allowed {
		allowedSet[field] = struct{}{}
	}
	nullOnlySet := make(map[string]struct{}, len(nullOnly))
	for _, field := range nullOnly {
		nullOnlySet[field] = struct{}{}
	}
	unknown := make([]string, 0)
	nullOnlyViolations := make([]string, 0)
	for field, raw := range object {
		if _, found := allowedSet[field]; found {
			continue
		}
		if _, nullableBranch := nullOnlySet[field]; nullableBranch {
			if isRawJSONNull(raw) {
				continue
			}
			nullOnlyViolations = append(nullOnlyViolations, field)
			continue
		}
		unknown = append(unknown, field)
	}
	if len(unknown) != 0 {
		sort.Strings(unknown)
		return &RuntimeCandidatePayloadDiagnostic{Path: path + "." + unknown[0], Actual: "unknown_field", Allowed: append([]string(nil), allowed...), Cause: fmt.Errorf("runtime semantic document contains unknown field %q", unknown[0])}
	}
	if len(nullOnlyViolations) != 0 {
		sort.Strings(nullOnlyViolations)
		if len(nullOnlyViolations) == 1 {
			field := nullOnlyViolations[0]
			return &RuntimeCandidatePayloadDiagnostic{Path: path + "." + field, Actual: "must_be_null_for_plan_step", Required: []string{"null"}, Allowed: []string{"null"}, Cause: fmt.Errorf("runtime semantic document field %q must be null for this plan step", field)}
		}
		diags := make([]error, 0, len(nullOnlyViolations))
		for _, field := range nullOnlyViolations {
			diags = append(diags, &RuntimeCandidatePayloadDiagnostic{Path: path + "." + field, Actual: "must_be_null_for_plan_step", Required: []string{"null"}, Allowed: []string{"null"}, Cause: fmt.Errorf("runtime semantic document field %q must be null for this plan step", field)})
		}
		return errors.Join(diags...)
	}
	missing := make([]string, 0)
	for _, field := range required {
		raw, found := object[field]
		if !found || isRawJSONNull(raw) {
			missing = append(missing, field)
		}
	}
	if len(missing) != 0 {
		return &RuntimeCandidatePayloadDiagnostic{Path: path, Actual: "missing_required", Allowed: append([]string(nil), allowed...), Required: missing, Cause: fmt.Errorf("runtime semantic document is missing required field(s)")}
	}
	return nil
}

// RuntimeSemanticProposalScope identifies the narrowed owner, kind, target
// policy, and catalog envelope applicable to a semantic plan request.
type RuntimeSemanticProposalScope struct {
	AllowedOwnerModuleIDs []string
	AllowedOperationKinds []string
	AllowedTargetPolicies []RuntimeOperationTargetPolicy
	OwnerCatalogs         []RuntimeOperationAdmissibility
}

func fullRuntimeSemanticProposalScope(manifest RuntimeSemanticPlanManifest) RuntimeSemanticProposalScope {
	catalogs := make([]RuntimeOperationAdmissibility, 0, len(manifest.OwnerCatalogs))
	for _, catalog := range manifest.OwnerCatalogs {
		catalogs = append(catalogs, catalog.Clone())
	}
	return RuntimeSemanticProposalScope{
		AllowedOwnerModuleIDs: append([]string(nil), manifest.AllowedOwnerModuleIDs...),
		AllowedOperationKinds: append([]string(nil), manifest.AllowedOperationKinds...),
		AllowedTargetPolicies: append([]RuntimeOperationTargetPolicy(nil), manifest.AllowedTargetPolicies...),
		OwnerCatalogs:         catalogs,
	}
}

// RuntimeSemanticBatchApplicableProposalScope derives the smallest owner/kind/
// target-policy envelope sufficient for every obligation in batchCoverageIDs,
// falling back to the full manifest envelope whenever general state-change or
// unresolved facts apply.
func RuntimeSemanticBatchApplicableProposalScope(manifest RuntimeSemanticPlanManifest, batchCoverageIDs []common.CoverageWorkItemID) RuntimeSemanticProposalScope {
	manifest = manifest.Normalized()
	batchCoverageIDs = normalizeOrderedCoverageWorkItemIDs(batchCoverageIDs)
	fullScope := fullRuntimeSemanticProposalScope(manifest)
	if len(batchCoverageIDs) == 0 {
		return fullScope
	}
	obligationByCoverage := make(map[common.CoverageWorkItemID]RuntimeSemanticProofObligation, len(manifest.ProofObligations))
	for _, raw := range manifest.ProofObligations {
		value := raw.Normalized()
		obligationByCoverage[value.CoverageWorkItemID] = value
	}
	allowedKindsByOwner := make(map[string]map[string]struct{})
	allowedPolicies := make(map[RuntimeOperationTargetPolicy]struct{})
	recordOwnerKind := func(owner, kind string) {
		owner = strings.TrimSpace(owner)
		kind = CanonicalRuntimeBlockKind(kind)
		if owner == "" || kind == "" {
			return
		}
		kinds := allowedKindsByOwner[owner]
		if kinds == nil {
			kinds = make(map[string]struct{})
			allowedKindsByOwner[owner] = kinds
		}
		kinds[kind] = struct{}{}
	}
	recordPolicy := func(policy RuntimeOperationTargetPolicy) {
		policy = RuntimeOperationTargetPolicy(strings.TrimSpace(string(policy)))
		if policy != "" {
			allowedPolicies[policy] = struct{}{}
		}
	}
	for _, coverageID := range batchCoverageIDs {
		obligation, found := obligationByCoverage[coverageID]
		if !found {
			return fullScope
		}
		ev, err := ResolveRuntimeSemanticEvidenceObligation(obligation)
		if err != nil {
			return fullScope
		}
		switch {
		case obligation.ImplementationWork != nil:
			branches, err := compileRuntimeSemanticWorkProposalBranches(manifest, obligation)
			if err != nil || len(branches) == 0 {
				return fullScope
			}
			workPolicy := obligation.ImplementationWork.Scope.Request.Policy
			owner := strings.TrimSpace(workPolicy.OwnerModuleID)
			for _, branch := range branches {
				recordOwnerKind(owner, branch.Operation.Kind)
				recordPolicy(branch.Policy)
			}
			for _, policy := range workPolicy.AllowedTargetPolicies {
				recordPolicy(policy)
			}
		case obligation.ValidationFailureRepair != nil:
			repair := obligation.ValidationFailureRepair.Normalized()
			for _, kind := range repair.RepairOperationKinds {
				recordOwnerKind(repair.RepairOwnerModuleID, kind)
			}
			recordPolicy(repair.RepairTargetPolicy)
		case obligation.OwnerFactAcquisition != nil:
			acq := obligation.OwnerFactAcquisition.Normalized()
			recordOwnerKind(acq.AcquisitionOwnerModuleID, acq.AcquisitionOperationKind)
			recordPolicy(acq.AcquisitionTargetPolicy)
		default:
			hasStateChange := false
			for _, kind := range ev.CurrentRequiredEvidenceKinds {
				if kind == EvidenceKindStateChange {
					hasStateChange = true
					break
				}
			}
			if hasStateChange {
				return fullScope
			}
			for _, rawCatalog := range manifest.OwnerCatalogs {
				catalog := rawCatalog.Normalized()
				readyRecipes := catalog.ValidationRecipeRefs
				if len(catalog.ValidationSurfaces) != 0 {
					readyRecipes = RuntimeSelectableValidationRecipeRefs(catalog.ValidationSurfaces)
				}
				if len(readyRecipes) == 0 {
					continue
				}
				for _, rawKind := range catalog.OperationKinds {
					kind := CanonicalRuntimeBlockKind(rawKind)
					if kind != StepKindMCPToolCall && kind != RuntimeBlockKindManagedValidationSession {
						continue
					}
					recordOwnerKind(catalog.OwnerModuleID, kind)
					for _, policy := range runtimeSemanticOwnerTargetPolicies(catalog, kind, "") {
						recordPolicy(policy)
					}
					for _, rawVariant := range catalog.OperationVariants {
						variant := rawVariant.Normalized()
						if variant.Kind != kind {
							continue
						}
						for _, policy := range variant.AllowedTargetPolicies {
							recordPolicy(policy)
						}
					}
				}
			}
		}
	}
	manifestOwners := make(map[string]struct{}, len(manifest.AllowedOwnerModuleIDs))
	for _, owner := range manifest.AllowedOwnerModuleIDs {
		manifestOwners[owner] = struct{}{}
	}
	manifestKinds := make(map[string]struct{}, len(manifest.AllowedOperationKinds))
	for _, kind := range manifest.AllowedOperationKinds {
		manifestKinds[CanonicalRuntimeBlockKind(kind)] = struct{}{}
	}
	var scope RuntimeSemanticProposalScope
	var ownerIDs []string
	var opKinds []string
	for _, rawCatalog := range manifest.OwnerCatalogs {
		catalog := rawCatalog.Clone().Normalized()
		if _, ok := manifestOwners[catalog.OwnerModuleID]; !ok {
			continue
		}
		kindsForOwner := allowedKindsByOwner[catalog.OwnerModuleID]
		if len(kindsForOwner) == 0 {
			continue
		}
		var filteredKinds []string
		for _, rawKind := range catalog.OperationKinds {
			kind := CanonicalRuntimeBlockKind(rawKind)
			if _, ok := kindsForOwner[kind]; !ok {
				continue
			}
			if _, ok := manifestKinds[kind]; !ok {
				continue
			}
			filteredKinds = append(filteredKinds, kind)
		}
		filteredKinds = normalizeStrings(filteredKinds)
		if len(filteredKinds) == 0 {
			continue
		}
		catalog.OperationKinds = filteredKinds
		keptKinds := make(map[string]struct{}, len(filteredKinds))
		for _, kind := range filteredKinds {
			keptKinds[kind] = struct{}{}
		}
		var filteredVariants []RuntimeOperationAdmissibilityVariant
		for _, rawVariant := range catalog.OperationVariants {
			variant := rawVariant.Normalized()
			if _, ok := keptKinds[variant.Kind]; ok {
				filteredVariants = append(filteredVariants, variant)
			}
		}
		catalog.OperationVariants = filteredVariants
		scope.OwnerCatalogs = append(scope.OwnerCatalogs, catalog)
		ownerIDs = append(ownerIDs, catalog.OwnerModuleID)
		opKinds = append(opKinds, filteredKinds...)
	}
	scope.AllowedOwnerModuleIDs = normalizeStrings(ownerIDs)
	scope.AllowedOperationKinds = normalizeStrings(opKinds)
	for _, policy := range manifest.AllowedTargetPolicies {
		if _, ok := allowedPolicies[policy]; ok {
			scope.AllowedTargetPolicies = append(scope.AllowedTargetPolicies, policy)
		}
	}
	if len(scope.OwnerCatalogs) == 0 || len(scope.AllowedOwnerModuleIDs) == 0 || len(scope.AllowedOperationKinds) == 0 || len(scope.AllowedTargetPolicies) == 0 {
		return fullScope
	}
	return scope
}

// RuntimeSemanticPlanJSONSchema renders the request-specific semantic schema
// exclusively from the sealed manifest.
func RuntimeSemanticPlanJSONSchema(manifest RuntimeSemanticPlanManifest) (string, error) {
	coverageIDs := make([]common.CoverageWorkItemID, 0, len(manifest.CoverageItems))
	for _, item := range manifest.CoverageItems {
		coverageIDs = append(coverageIDs, item.ID)
	}
	return runtimeSemanticPlanJSONSchemaWithScope(manifest, coverageIDs, fullRuntimeSemanticProposalScope(manifest))
}

// The sealed manifest stays complete. Only the selected request members can
// require input-review output; unrelated catalog bindings are owner history.
func runtimeSemanticPlanJSONSchemaWithScope(manifest RuntimeSemanticPlanManifest, reviewCoverageIDs []common.CoverageWorkItemID, scope RuntimeSemanticProposalScope) (string, error) {
	manifest = manifest.Normalized()
	if err := manifest.Validate(); err != nil {
		return "", err
	}
	coverageIDs := make([]string, 0, len(manifest.CoverageItems))
	definitionRefs := make([]string, 0, len(manifest.CoverageItems)*2)
	for _, item := range manifest.CoverageItems {
		coverageIDs = append(coverageIDs, string(item.ID))
		definitionRefs = append(definitionRefs, string(item.ID), item.SourceID)
	}
	definitionRefs = normalizeStrings(definitionRefs)
	policies := make([]string, 0, len(scope.AllowedTargetPolicies))
	for _, policy := range scope.AllowedTargetPolicies {
		policies = append(policies, string(policy))
	}
	targetRefs := make([]string, 0)
	selectorRefs := make([]string, 0)
	constraintRefs := make([]string, 0)
	recipeIDs := make([]string, 0)
	for _, catalog := range scope.OwnerCatalogs {
		targetRefs = append(targetRefs, catalog.TargetRefs...)
		selectorRefs = append(selectorRefs, catalog.SelectorRefs...)
		constraintRefs = append(constraintRefs, catalog.ConstraintRefs...)
		// Dynamic capability owners (for example MCP) publish opaque recipe
		// identities through ValidationRecipeRefs, while Shell may additionally
		// publish executable RuntimeValidationRecipe values.  Both forms are
		// sealed owner facts and must be represented in the bounded provider
		// enum; omitting refs leaves the top-level enum empty and makes the
		// owner-scoped rule unsatisfiable for dynamic recipes.
		recipeIDs = append(recipeIDs, catalog.ValidationRecipeRefs...)
		for _, recipe := range catalog.ValidationRecipes {
			recipeIDs = append(recipeIDs, recipe.ID)
		}
	}
	targetRefs = normalizeStrings(targetRefs)
	selectorRefs = normalizeStrings(selectorRefs)
	constraintRefs = normalizeStrings(constraintRefs)
	recipeIDs = normalizeStrings(recipeIDs)
	if targetRefs == nil {
		targetRefs = []string{}
	}
	if selectorRefs == nil {
		selectorRefs = []string{}
	}
	if constraintRefs == nil {
		constraintRefs = []string{}
	}
	if recipeIDs == nil {
		recipeIDs = []string{}
	}
	schema := map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []string{"documentKind", "schemaVersion", "manifestHash", "definitionSeedHash", "planStep", "proposals"},
		"properties": map[string]any{
			"documentKind":       map[string]any{"const": string(RuntimeProviderDocumentSemanticPlan)},
			"schemaVersion":      map[string]any{"const": RuntimeSemanticPlanDocumentSchemaCurrent},
			"manifestHash":       map[string]any{"const": manifest.Hash},
			"definitionSeedHash": map[string]any{"const": manifest.DefinitionSeedHash},
			"resultKind":         map[string]any{"const": RuntimeDefinitionGapResultKind},
			"gapKind":            map[string]any{"type": "string", "enum": RuntimeDefinitionClarificationGapKinds()},
			"offendingItemRefs":  stringEnumArraySchemaWithMaximum(definitionRefs, RuntimeDefinitionClarificationMaxOffendingRefs, 1),
			"prerequisiteClaims": map[string]any{
				"type": "array", "minItems": 1, "maxItems": RuntimeDefinitionClarificationMaxPrerequisiteClaims, "uniqueItems": true,
				"items": map[string]any{
					"type": "object", "additionalProperties": false,
					"required": []string{"coverageWorkItemId", "ownerModuleId", "factKind", "operationKind"},
					"properties": map[string]any{
						"coverageWorkItemId": map[string]any{"type": "string", "enum": coverageIDs},
						"ownerModuleId":      map[string]any{"type": "string", "minLength": 1, "maxLength": 65536},
						"factKind":           map[string]any{"const": string(RuntimeOwnerFactSelectableValidationSurface)},
						"operationKind":      map[string]any{"type": "string", "minLength": 1, "maxLength": 65536},
					},
				},
			},
			"diagnosticMessage":        map[string]any{"type": "string", "minLength": 1, "maxLength": RuntimeDefinitionClarificationMaxDiagnosticBytes},
			"planStep":                 map[string]any{"enum": []string{string(RuntimeSemanticPlanStepCoverageOrder), string(RuntimeSemanticPlanStepProofBatch)}},
			"batchId":                  map[string]any{"type": "string"},
			"batchSequence":            map[string]any{"type": "integer", "minimum": 0},
			"batchCoverageWorkItemIds": map[string]any{"type": "array", "maxItems": len(coverageIDs), "items": map[string]any{"type": "string", "enum": coverageIDs}},
			"coverageOrder":            map[string]any{"type": "array", "minItems": len(coverageIDs), "maxItems": len(coverageIDs), "items": map[string]any{"type": "string", "enum": coverageIDs}},
			"proposals": map[string]any{"type": "array", "minItems": 0, "maxItems": len(coverageIDs) * 2, "items": map[string]any{
				"type": "object", "additionalProperties": false,
				"required": []string{"coverageWorkItemId", "ownerModuleId", "operationKind", "target", "requiredEvidenceKinds", "declarationRef"},
				"properties": map[string]any{
					"coverageWorkItemId": map[string]any{"type": "string", "enum": coverageIDs},
					"ownerModuleId":      map[string]any{"type": "string", "enum": scope.AllowedOwnerModuleIDs},
					"operationKind":      map[string]any{"type": "string", "enum": scope.AllowedOperationKinds},
					"operationVariantId": map[string]any{"type": "string", "maxLength": 65536},
					"target": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"policy"}, "properties": map[string]any{
						"policy": map[string]any{"type": "string", "enum": policies}, "exactTargetRefs": stringEnumArraySchema(targetRefs),
						"ownerScopeTargetRefs": stringEnumArraySchema(targetRefs), "ownerSelectorRefs": stringEnumArraySchema(selectorRefs),
						"prospectiveConstraintRefs": stringEnumArraySchema(constraintRefs), "prospectiveTargetRefs": map[string]any{"type": "array", "minItems": 1, "maxItems": RuntimeProspectiveTargetRefsMaxCount, "uniqueItems": true, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 65536}},
					}},
					"requiredEvidenceKinds": stringEnumArraySchemaWithMinimum([]string{EvidenceKindStateChange, EvidenceKindValidation}, 1),
					"validationRecipeId":    stringEnumSchema(recipeIDs),
					"declarationRef":        map[string]any{"type": "string", "minLength": 1, "maxLength": 65536},
				},
			}},
		},
	}
	// Conditional constraints are kept beside the canonical proposal schema so
	// validation-only proofs cannot omit their recipe/check facts while state
	// change proofs remain free of validation-only requirements.
	proposalItems := schema["properties"].(map[string]any)["proposals"].(map[string]any)["items"].(map[string]any)
	targetSchema := proposalItems["properties"].(map[string]any)["target"].(map[string]any)
	targetSchema["oneOf"] = []any{
		map[string]any{
			"properties": map[string]any{"policy": map[string]any{"const": string(RuntimeOperationTargetPolicyExactTarget)}, "exactTargetRefs": map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{"type": "string", "enum": targetRefs}}},
			"required":   []string{"policy", "exactTargetRefs"},
		},
		map[string]any{
			"properties": map[string]any{
				"policy":               map[string]any{"const": string(RuntimeOperationTargetPolicyExistingOwnerScope)},
				"ownerScopeTargetRefs": map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{"type": "string", "enum": targetRefs}},
				"ownerSelectorRefs":    map[string]any{"type": "array", "minItems": 1, "maxItems": 1, "uniqueItems": true, "items": map[string]any{"type": "string", "enum": selectorRefs}},
			},
			"required": []string{"policy"},
			"anyOf":    []any{map[string]any{"required": []string{"ownerScopeTargetRefs"}}, map[string]any{"required": []string{"ownerSelectorRefs"}}},
		},
		map[string]any{
			"properties": map[string]any{
				"policy":                    map[string]any{"const": string(RuntimeOperationTargetPolicyProspectiveOwnerTarget)},
				"ownerSelectorRefs":         map[string]any{"type": "array", "minItems": 1, "maxItems": 1, "uniqueItems": true, "items": map[string]any{"type": "string", "enum": selectorRefs}},
				"prospectiveConstraintRefs": map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{"type": "string", "enum": constraintRefs}},
				// A prospective target is intentionally not enum-bound to the
				// current target catalog: it denotes the resource to be created
				// under the sealed selector/constraint facts.
				"prospectiveTargetRefs": map[string]any{"type": "array", "minItems": 1, "maxItems": RuntimeProspectiveTargetRefsMaxCount, "uniqueItems": true, "items": map[string]any{"type": "string", "minLength": 1}},
			},
			"required": []string{"policy", "ownerSelectorRefs", "prospectiveConstraintRefs", "prospectiveTargetRefs"},
		},
	}
	// Validation is an owner capability, not a global property. The owner
	// catalog rules below add recipe/check requirements only for owners that
	// actually publish validation recipes; owners without recipes cannot borrow
	// another owner's recipe merely because a CWI is in a validation slice.
	proposalItems["allOf"] = []any{}
	// Only owners with a typed validation observation may produce validation
	// proof. A plain shell command is an executable operation, not a validation
	// receipt, even when its command happens to run a test.
	proposalItems["allOf"] = append(proposalItems["allOf"].([]any), map[string]any{
		"if": map[string]any{"properties": map[string]any{
			"requiredEvidenceKinds": map[string]any{"contains": map[string]any{"const": EvidenceKindValidation}},
		}},
		"then": map[string]any{"properties": map[string]any{
			"operationKind": map[string]any{"enum": []string{StepKindMCPToolCall, RuntimeBlockKindManagedValidationSession}},
		}},
	})
	// Dynamic capability operations do not have static RuntimeOperationVariant
	// contracts. Their owner-scoped identity is carried by validationRecipeId
	// (for MCP tools) or the owner feasibility facts, never by operationVariantId.
	allowedKindSet := make(map[string]struct{}, len(scope.AllowedOperationKinds))
	for _, kind := range scope.AllowedOperationKinds {
		allowedKindSet[CanonicalRuntimeBlockKind(kind)] = struct{}{}
	}
	for _, kind := range []string{StepKindMCPToolCall, StepKindMCPResourceRead, StepKindMCPPromptGet, StepKindShellCommand, StepKindFileList, StepKindFileRead, StepKindFileWrite, StepKindFileEdit} {
		if _, ok := allowedKindSet[CanonicalRuntimeBlockKind(kind)]; !ok {
			continue
		}
		proposalItems["allOf"] = append(proposalItems["allOf"].([]any), map[string]any{
			"if":   map[string]any{"properties": map[string]any{"operationKind": map[string]any{"const": kind}}},
			"then": map[string]any{"not": map[string]any{"required": []string{"operationVariantId"}}},
		})
	}
	// Every owner receives only its own sealed catalog values. The manifest is
	// the bounded per-run authority; no process-global registry is introduced.
	for _, catalog := range scope.OwnerCatalogs {
		catalog = catalog.Normalized()
		ownerRule := map[string]any{
			"if": map[string]any{"properties": map[string]any{"ownerModuleId": map[string]any{"const": catalog.OwnerModuleID}}},
			"then": map[string]any{"properties": map[string]any{
				"operationKind":      map[string]any{"type": "string", "enum": normalizeStrings(catalog.OperationKinds)},
				"validationRecipeId": stringEnumSchema(catalog.ValidationRecipeRefs),
				"target": map[string]any{"properties": map[string]any{
					"exactTargetRefs":           stringEnumArraySchema(catalog.TargetRefs),
					"ownerScopeTargetRefs":      stringEnumArraySchema(catalog.TargetRefs),
					"ownerSelectorRefs":         stringEnumArraySchema(catalog.SelectorRefs),
					"prospectiveConstraintRefs": stringEnumArraySchema(catalog.ConstraintRefs),
				}},
			}},
		}
		then := ownerRule["then"].(map[string]any)
		if len(catalog.ValidationRecipeRefs) == 0 {
			then["allOf"] = []any{map[string]any{
				"if": map[string]any{"properties": map[string]any{
					"requiredEvidenceKinds": map[string]any{"contains": map[string]any{"const": EvidenceKindValidation}},
				}},
				"then": map[string]any{"properties": map[string]any{
					"requiredEvidenceKinds": map[string]any{"not": map[string]any{"contains": map[string]any{"const": EvidenceKindValidation}}},
				}},
			}}
		} else {
			then["allOf"] = []any{map[string]any{
				"if": map[string]any{"properties": map[string]any{
					"requiredEvidenceKinds": map[string]any{"contains": map[string]any{"const": EvidenceKindValidation}},
				}},
				"then": map[string]any{
					"required": []string{"validationRecipeId"},
					"properties": map[string]any{
						"validationRecipeId": stringEnumSchemaWithMinimum(catalog.ValidationRecipeRefs, 1),
					},
				},
			}}
		}
		proposalItems["allOf"] = append(proposalItems["allOf"].([]any), ownerRule)
		// Narrow target policy and selector/constraint enums by the concrete
		// owner operation fact. The broad owner rule above remains a vocabulary
		// envelope; these conditions prevent a selector from one File variant (or
		// another owner) from authorizing a different variant.
		for _, kind := range catalog.OperationKinds {
			kind = CanonicalRuntimeBlockKind(kind)
			contract, contractFound := RuntimeOperationContractForKind(kind)
			if !contractFound || len(contract.Variants) == 0 {
				allowedPolicies := runtimeSemanticOwnerTargetPolicies(catalog, kind, "")
				policyValues := make([]string, 0, len(allowedPolicies))
				for _, policy := range allowedPolicies {
					policyValues = append(policyValues, string(policy))
				}
				proposalItems["allOf"] = append(proposalItems["allOf"].([]any), map[string]any{
					"if": map[string]any{"properties": map[string]any{
						"ownerModuleId": map[string]any{"const": catalog.OwnerModuleID},
						"operationKind": map[string]any{"const": kind},
					}},
					"then": map[string]any{"properties": map[string]any{
						"target": map[string]any{"properties": map[string]any{"policy": stringEnumSchema(policyValues)}},
					}},
				})
				continue
			}
			// A static operation must carry an owner-admissible concrete variant.
			// Do not first enumerate the wider technical operation contract: a
			// provider correction must never be told to choose a variant that this
			// sealed owner catalog did not publish.
			variantIDs := runtimeSemanticCatalogVariantIDs(catalog, kind)
			proposalItems["allOf"] = append(proposalItems["allOf"].([]any), map[string]any{
				"if": map[string]any{"properties": map[string]any{
					"ownerModuleId": map[string]any{"const": catalog.OwnerModuleID},
					"operationKind": map[string]any{"const": kind},
				}},
				"then": map[string]any{
					"required": []string{"operationVariantId"},
					"properties": map[string]any{
						"operationVariantId": stringEnumSchemaWithMinimum(variantIDs, 1),
					},
				},
			})
			for _, rawVariant := range catalog.OperationVariants {
				variant := rawVariant.Normalized()
				if variant.Kind != kind || variant.VariantID == "" {
					continue
				}
				policyValues := make([]string, 0, len(variant.AllowedTargetPolicies))
				for _, policy := range variant.AllowedTargetPolicies {
					policyValues = append(policyValues, string(policy))
				}
				proposalItems["allOf"] = append(proposalItems["allOf"].([]any), map[string]any{
					"if": map[string]any{"allOf": []any{
						map[string]any{"properties": map[string]any{
							"ownerModuleId": map[string]any{"const": catalog.OwnerModuleID},
							"operationKind": map[string]any{"const": kind},
						}},
						map[string]any{"required": []string{"operationVariantId"}},
						map[string]any{"properties": map[string]any{"operationVariantId": map[string]any{"const": variant.VariantID}}},
					}},
					"then": map[string]any{"properties": map[string]any{
						"target": map[string]any{"properties": map[string]any{
							"policy":                    stringEnumSchema(policyValues),
							"ownerSelectorRefs":         stringEnumArraySchema(variant.SelectorRefs),
							"prospectiveConstraintRefs": stringEnumArraySchema(variant.ConstraintRefs),
						}},
					}},
				})
			}
		}
	}
	addRuntimeSemanticInputReviewSchema(proposalItems, manifest, reviewCoverageIDs)
	encoded, err := json.Marshal(schema)
	return string(encoded), err
}

// RuntimeSemanticPurposeChoice applies only to the coverage-order purpose
// transaction. Work context presence alone never grants purpose/intent fields.
func RuntimeSemanticPurposeChoice(manifest RuntimeSemanticPlanManifest, step RuntimeSemanticPlanStep) bool {
	if step != RuntimeSemanticPlanStepCoverageOrder {
		return false
	}
	for _, obligation := range manifest.ProofObligations {
		if obligation.ImplementationWork != nil && obligation.ImplementationWork.PurposeChoiceOnly {
			return true
		}
	}
	return false
}

// RuntimeSemanticPlanJSONSchemaForRequest narrows the sealed manifest schema
// to one provider transaction. The full manifest remains the authority used by
// the evaluator; this projection only prevents an order or proof-batch request
// from authorizing fields and coverage outside its current step.
func RuntimeSemanticPlanJSONSchemaForRequest(manifest RuntimeSemanticPlanManifest, step RuntimeSemanticPlanStep, batchID string, batchSequence int, batchCoverageIDs []common.CoverageWorkItemID) (string, error) {
	var reviewCoverageIDs []common.CoverageWorkItemID
	if step == RuntimeSemanticPlanStepProofBatch {
		reviewCoverageIDs = batchCoverageIDs
	} else if step != RuntimeSemanticPlanStepCoverageOrder {
		for _, item := range manifest.CoverageItems {
			reviewCoverageIDs = append(reviewCoverageIDs, item.ID)
		}
	}
	scope := fullRuntimeSemanticProposalScope(manifest)
	if step == RuntimeSemanticPlanStepProofBatch {
		scope = RuntimeSemanticBatchApplicableProposalScope(manifest, batchCoverageIDs)
	}
	full, err := runtimeSemanticPlanJSONSchemaWithScope(manifest, reviewCoverageIDs, scope)
	if err != nil || step == "" {
		return full, err
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(full), &schema); err != nil {
		return "", err
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		return "", fmt.Errorf("runtime semantic schema properties are missing")
	}
	properties["planStep"] = map[string]any{"const": string(step)}
	switch step {
	case RuntimeSemanticPlanStepCoverageOrder:
		normalRequired := []string{"documentKind", "schemaVersion", "manifestHash", "definitionSeedHash", "planStep", "coverageOrder", "proposals"}
		delete(properties, "batchId")
		delete(properties, "batchSequence")
		delete(properties, "batchCoverageWorkItemIds")
		properties["proposals"] = map[string]any{"type": "array", "maxItems": 0}
		for _, obligation := range manifest.ProofObligations {
			if work := obligation.ImplementationWork; work != nil && RuntimeSemanticPurposeChoice(manifest, step) && work.PurposeChoiceOnly {
				purposes := []string{}
				if work.Scope.Request.InputRevision == nil {
					purposes = append(purposes, string(RuntimeImplementationWorkPurposeTerminal))
				}
				if work.EffectAvailable {
					purposes = append(purposes, string(RuntimeImplementationWorkPurposeEffect))
				} else if work.RepeatedStateExhausted() {
					purposes = append(purposes, string(RuntimeImplementationWorkPurposeStalled))
				}
				purposes = append(purposes, string(RuntimeImplementationWorkPurposeInconclusive))
				properties["implementationPurpose"] = map[string]any{"type": "string", "enum": purposes}
				normalRequired = append(normalRequired, "implementationPurpose")
				if work.Scope.Content != nil {
					properties["implementationIntent"] = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"remainingWork", "reason"}, "properties": map[string]any{"remainingWork": map[string]any{"type": "string", "minLength": 1, "maxLength": 2048}, "reason": map[string]any{"type": "string", "minLength": 1, "maxLength": 2048}}}
					{
						intent := properties["implementationIntent"].(map[string]any)
						refs := RuntimeImplementationRequirementRefs(manifest, *work, obligation.DeclarationRef)
						addRuntimeImplementationProgressSchema(schema, intent, refs, work)
					}
					normalRequired = append(normalRequired, "implementationIntent")
				}
			}
		}
		attachRuntimeDefinitionGapSchemaForRequest(schema, normalRequired, nil)
	case RuntimeSemanticPlanStepProofBatch:
		batchID = strings.TrimSpace(batchID)
		batchCoverageIDs = normalizeOrderedCoverageWorkItemIDs(batchCoverageIDs)
		if batchID == "" || batchSequence < 0 || len(batchCoverageIDs) == 0 {
			return "", fmt.Errorf("runtime semantic proof-batch schema requires batch identity and coverage")
		}
		manifestItems := make(map[common.CoverageWorkItemID]RuntimeCoverageItem, len(manifest.CoverageItems))
		for _, item := range manifest.CoverageItems {
			manifestItems[item.ID] = item
		}
		batchCoverageSet := make(map[common.CoverageWorkItemID]struct{}, len(batchCoverageIDs))
		for _, id := range batchCoverageIDs {
			batchCoverageSet[id] = struct{}{}
		}
		sourceOutsideBatch := make(map[string]struct{})
		for _, item := range manifest.CoverageItems {
			if _, inBatch := batchCoverageSet[item.ID]; !inBatch {
				sourceOutsideBatch[strings.TrimSpace(item.SourceID)] = struct{}{}
			}
		}
		coverageIDs := make([]string, 0, len(batchCoverageIDs))
		definitionRefs := make([]string, 0, len(batchCoverageIDs)*2)
		for _, id := range batchCoverageIDs {
			item, found := manifestItems[id]
			if !found {
				return "", fmt.Errorf("runtime semantic proof-batch coverage %q is outside manifest", id)
			}
			coverageIDs = append(coverageIDs, string(id))
			definitionRefs = append(definitionRefs, string(id))
			sourceRef := strings.TrimSpace(item.SourceID)
			_, collidesWithCoverageID := manifestItems[common.CoverageWorkItemID(sourceRef)]
			if _, escapesBatch := sourceOutsideBatch[sourceRef]; !escapesBatch && !collidesWithCoverageID {
				definitionRefs = append(definitionRefs, item.SourceID)
			}
		}
		properties["batchId"] = map[string]any{"const": batchID}
		properties["batchSequence"] = map[string]any{"const": batchSequence}
		properties["batchCoverageWorkItemIds"] = map[string]any{"type": "array", "minItems": len(coverageIDs), "maxItems": len(coverageIDs), "uniqueItems": true, "items": map[string]any{"type": "string", "enum": coverageIDs}}
		properties["offendingItemRefs"] = stringEnumArraySchemaWithMaximum(definitionRefs, RuntimeDefinitionClarificationMaxOffendingRefs, 1)
		claims, ok := properties["prerequisiteClaims"].(map[string]any)
		if !ok {
			return "", fmt.Errorf("runtime semantic proof-batch prerequisite claim schema is missing")
		}
		claimItems, ok := claims["items"].(map[string]any)
		if !ok {
			return "", fmt.Errorf("runtime semantic proof-batch prerequisite claim items are missing")
		}
		claimProperties, ok := claimItems["properties"].(map[string]any)
		if !ok {
			return "", fmt.Errorf("runtime semantic proof-batch prerequisite claim properties are missing")
		}
		claimProperties["coverageWorkItemId"] = map[string]any{"type": "string", "enum": coverageIDs}
		delete(properties, "coverageOrder")
		normalRequired := []string{"documentKind", "schemaVersion", "manifestHash", "definitionSeedHash", "planStep", "batchId", "batchSequence", "batchCoverageWorkItemIds", "proposals"}
		proposals, ok := properties["proposals"].(map[string]any)
		if !ok {
			return "", fmt.Errorf("runtime semantic proof-batch schema proposals are missing")
		}
		proposals["minItems"] = len(coverageIDs)
		maxProposals := 0
		for _, coverageID := range batchCoverageIDs {
			limit := 2 // Ordinary proof: one per terminal evidence kind.
			for _, obligation := range manifest.ProofObligations {
				if obligation.CoverageWorkItemID == coverageID && obligation.ImplementationWork != nil {
					limit = obligation.ImplementationWork.Scope.Request.Policy.MaxTargetsPerRound
				}
			}
			maxProposals += limit
		}
		proposals["maxItems"] = maxProposals
		items, ok := proposals["items"].(map[string]any)
		if !ok {
			return "", fmt.Errorf("runtime semantic proof-batch schema proposal items are missing")
		}
		itemProperties, ok := items["properties"].(map[string]any)
		if !ok {
			return "", fmt.Errorf("runtime semantic proof-batch schema proposal properties are missing")
		}
		itemProperties["coverageWorkItemId"] = map[string]any{"type": "string", "enum": coverageIDs}
		if err := attachRuntimeSemanticProofObligationSchema(items, manifest, batchCoverageIDs); err != nil {
			return "", err
		}
		attachRuntimeDefinitionGapSchemaForRequest(schema, normalRequired, []string{"batchId", "batchSequence", "batchCoverageWorkItemIds"})
	default:
		return "", fmt.Errorf("runtime semantic plan has invalid request step %q", step)
	}
	encoded, err := json.Marshal(schema)
	return string(encoded), err
}

// attachRuntimeSemanticProofObligationSchema narrows each CWI to the exact
// missing-owner-fact acquisition sealed by the manifest. The Definition
// selector remains visible as lineage in the manifest projection, while only
// the capability owner's operation selector is valid in a provider proposal.
func attachRuntimeSemanticProofObligationSchema(items map[string]any, manifest RuntimeSemanticPlanManifest, coverageIDs []common.CoverageWorkItemID) error {
	allOf, ok := items["allOf"].([]any)
	if !ok {
		return fmt.Errorf("runtime semantic proposal conditional schema is missing")
	}
	obligations := make(map[common.CoverageWorkItemID]RuntimeSemanticProofObligation, len(manifest.ProofObligations))
	for _, raw := range manifest.ProofObligations {
		value := raw.Normalized()
		obligations[value.CoverageWorkItemID] = value
	}
	for _, coverageID := range normalizeOrderedCoverageWorkItemIDs(coverageIDs) {
		obligation, found := obligations[coverageID]
		if !found {
			return fmt.Errorf("runtime semantic proof-batch coverage %q has no sealed proof obligation", coverageID)
		}
		currentDeclarationRef := RuntimeSemanticCurrentDeclarationRef(obligation)
		thenProperties := map[string]any{
			"declarationRef": map[string]any{"const": currentDeclarationRef},
		}
		allOf = append(allOf, map[string]any{
			"if": map[string]any{
				"required":   []string{"coverageWorkItemId"},
				"properties": map[string]any{"coverageWorkItemId": map[string]any{"const": string(coverageID)}},
			},
			"then": map[string]any{"properties": thenProperties},
		})
		if obligation.ImplementationWork != nil {
			work := obligation.ImplementationWork
			policy := work.Scope.Request.Policy
			branches, err := compileRuntimeSemanticWorkProposalBranches(manifest, obligation)
			if err != nil {
				return err
			}
			variants := make([]any, 0, len(branches))
			operationKinds := make([]string, 0, len(branches))
			for _, branch := range branches {
				operationKinds = append(operationKinds, branch.Operation.Kind)
				properties := map[string]any{"operationKind": map[string]any{"const": branch.Operation.Kind}}
				targetProperties := map[string]any{"policy": map[string]any{"const": string(branch.Policy)}}
				targetRequired := []string{"policy"}
				if branch.Policy == RuntimeOperationTargetPolicyProspectiveOwnerTarget {
					targetRequired = append(targetRequired, "ownerSelectorRefs", "prospectiveTargetRefs", "prospectiveConstraintRefs")
					targetProperties["ownerSelectorRefs"] = stringEnumArraySchemaWithMaximum(branch.SelectorRefs, 1, 1)
					targetProperties["prospectiveConstraintRefs"] = exactStringArraySchema(policy.ProspectiveTargetAllOfConstraintRefs)
					if len(branch.TargetRefs) != 0 {
						targetProperties["prospectiveTargetRefs"] = stringEnumArraySchemaWithMaximum(branch.TargetRefs, policy.MaxTargetsPerRound, 1)
					} else {
						targetItem := map[string]any{"type": "string", "minLength": 1, "maxLength": 65536}
						if len(branch.ExcludedTargetRefs) != 0 {
							targetItem["not"] = stringEnumSchemaWithMinimum(branch.ExcludedTargetRefs, 1)
						}
						targetProperties["prospectiveTargetRefs"] = map[string]any{"type": "array", "minItems": 1, "maxItems": policy.MaxTargetsPerRound, "uniqueItems": true, "items": targetItem}
					}
				} else {
					field := "ownerScopeTargetRefs"
					if branch.Policy == RuntimeOperationTargetPolicyExactTarget {
						field = "exactTargetRefs"
					}
					targetRequired = append(targetRequired, field)
					targetProperties[field] = stringEnumArraySchemaWithMaximum(branch.TargetRefs, policy.MaxTargetsPerRound, 1)
				}
				properties["target"] = map[string]any{"required": targetRequired, "properties": targetProperties}
				variantBranch := map[string]any{"properties": properties}
				if branch.Operation.VariantID != "" {
					variantBranch["required"] = []string{"operationVariantId"}
					properties["operationVariantId"] = map[string]any{"const": branch.Operation.VariantID}
				} else {
					variantBranch["not"] = map[string]any{"required": []string{"operationVariantId"}}
				}
				variants = append(variants, variantBranch)
			}
			targetPolicies := make([]string, 0, len(policy.AllowedTargetPolicies))
			for _, targetPolicy := range policy.AllowedTargetPolicies {
				targetPolicies = append(targetPolicies, string(targetPolicy))
			}
			workingThen := map[string]any{"properties": map[string]any{
				"ownerModuleId":         map[string]any{"const": policy.OwnerModuleID},
				"operationKind":         stringEnumSchemaWithMinimum(normalizeStrings(operationKinds), 1),
				"requiredEvidenceKinds": exactStringArraySchema([]string{EvidenceKindStateChange}),
				"target": map[string]any{"properties": map[string]any{
					"policy":                    stringEnumSchemaWithMinimum(targetPolicies, 1),
					"prospectiveConstraintRefs": exactStringArraySchema(policy.ProspectiveTargetAllOfConstraintRefs),
				}},
			}, "not": map[string]any{"anyOf": []any{
				map[string]any{"required": []string{"validationRecipeId"}},
				map[string]any{"required": []string{"validationInputReview"}},
			}}}
			if len(variants) != 0 {
				workingThen["anyOf"] = variants
			}
			allOf = append(allOf, map[string]any{
				"if":   map[string]any{"required": []string{"coverageWorkItemId"}, "properties": map[string]any{"coverageWorkItemId": map[string]any{"const": string(coverageID)}}},
				"then": workingThen,
			})
			// 工作 schema 不借原 terminal recipe/check 或 acquisition 分支。
			continue
		}
		if obligation.ValidationProofRequirement != nil && obligation.ValidationFailureRepair == nil && obligation.OwnerFactAcquisition == nil {
			requirement := obligation.ValidationProofRequirement.Normalized()
			selectableRecipes := RuntimeSelectableValidationRecipeRefsForProofRequirementInCatalogs(manifest.OwnerCatalogs, requirement)
			then := map[string]any{}
			if len(selectableRecipes) == 0 {
				// The requirement does not make another validation owner invalid;
				// it only makes an unbound Shell managed-validation proposal
				// impossible for this CWI.
				then["not"] = map[string]any{}
			} else {
				then["required"] = []string{"validationRecipeId"}
				then["properties"] = map[string]any{
					"validationRecipeId": stringEnumSchemaWithMinimum(selectableRecipes, 1),
				}
			}
			allOf = append(allOf, map[string]any{
				"if": map[string]any{
					"required": []string{"coverageWorkItemId", "ownerModuleId", "operationKind"},
					"properties": map[string]any{
						"coverageWorkItemId": map[string]any{"const": string(coverageID)},
						"ownerModuleId":      map[string]any{"const": RuntimeModuleShell},
						"operationKind":      map[string]any{"const": RuntimeBlockKindManagedValidationSession},
					},
				},
				"then": then,
			})
		}
		if len(obligation.DeclarationProspectiveTargetAllOfConstraintRefs) != 0 {
			allOf = append(allOf, map[string]any{
				"if": map[string]any{
					"required": []string{"coverageWorkItemId", "target"},
					"properties": map[string]any{
						"coverageWorkItemId": map[string]any{"const": string(coverageID)},
						"target": map[string]any{
							"required":   []string{"policy"},
							"properties": map[string]any{"policy": map[string]any{"const": string(RuntimeOperationTargetPolicyProspectiveOwnerTarget)}},
						},
					},
				},
				"then": map[string]any{"properties": map[string]any{
					"target": map[string]any{
						"required":   []string{"prospectiveConstraintRefs"},
						"properties": map[string]any{"prospectiveConstraintRefs": exactStringArraySchema(obligation.DeclarationProspectiveTargetAllOfConstraintRefs)},
					},
				}},
			})
		}
		if obligation.ValidationFailureRepair != nil {
			repair := obligation.ValidationFailureRepair.Normalized()
			targetRequired := []string{"policy", "ownerSelectorRefs"}
			targetProperties := map[string]any{
				"policy":            map[string]any{"const": string(repair.RepairTargetPolicy)},
				"ownerSelectorRefs": exactStringArraySchema([]string{repair.RepairOperationTargetSelectorRef}),
			}
			if repair.RepairTargetPolicy == RuntimeOperationTargetPolicyProspectiveOwnerTarget {
				targetRequired = append(targetRequired, "prospectiveConstraintRefs", "prospectiveTargetRefs")
				targetProperties["prospectiveConstraintRefs"] = exactStringArraySchema(repair.RepairConstraintRefs)
				itemSchema := map[string]any{"type": "string", "minLength": 1, "maxLength": 65536}
				if len(repair.RepairDeclarationTargetSelectorCandidateRefs) == 1 {
					itemSchema["const"] = repair.RepairDeclarationTargetSelectorCandidateRefs[0]
				} else if len(repair.RepairDeclarationTargetSelectorCandidateRefs) > 1 {
					itemSchema["enum"] = append([]string(nil), repair.RepairDeclarationTargetSelectorCandidateRefs...)
				}
				maxItems := RuntimeProspectiveTargetRefsMaxCount
				if len(repair.RepairDeclarationTargetSelectorCandidateRefs) > 0 && len(repair.RepairDeclarationTargetSelectorCandidateRefs) < maxItems {
					maxItems = len(repair.RepairDeclarationTargetSelectorCandidateRefs)
				}
				if repair.RequireInputAddition {
					itemSchema["const"] = repair.InputAddition.TargetRef
					maxItems = 1
				}
				targetProperties["prospectiveTargetRefs"] = map[string]any{
					"type": "array", "minItems": 1, "maxItems": maxItems, "uniqueItems": true, "items": itemSchema,
				}
			}
			allOf = append(allOf, map[string]any{
				"if": map[string]any{"properties": map[string]any{"coverageWorkItemId": map[string]any{"const": string(coverageID)}}},
				"then": map[string]any{"properties": map[string]any{
					"ownerModuleId":         map[string]any{"const": repair.RepairOwnerModuleID},
					"operationKind":         map[string]any{"enum": repair.RepairOperationKinds},
					"requiredEvidenceKinds": exactStringArraySchema([]string{EvidenceKindStateChange}),
					"declarationRef":        map[string]any{"const": repair.ConvergenceID},
					"target":                map[string]any{"required": targetRequired, "properties": targetProperties},
				}},
			})
			continue
		}
		if obligation.OwnerFactAcquisition == nil {
			continue
		}
		evidenceObligation, err := ResolveRuntimeSemanticEvidenceObligation(obligation)
		if err != nil {
			return err
		}
		acquisition := obligation.OwnerFactAcquisition.Normalized()
		targetRequired := []string{"policy", "ownerSelectorRefs"}
		targetProperties := map[string]any{
			"policy":            map[string]any{"const": string(acquisition.AcquisitionTargetPolicy)},
			"ownerSelectorRefs": exactStringArraySchema([]string{acquisition.AcquisitionTargetSelectorRef}),
		}
		if acquisition.AcquisitionTargetPolicy == RuntimeOperationTargetPolicyProspectiveOwnerTarget {
			targetRequired = append(targetRequired, "prospectiveConstraintRefs", "prospectiveTargetRefs")
			targetProperties["prospectiveConstraintRefs"] = exactStringArraySchema(acquisition.AcquisitionConstraintRefs)
			prospectiveTargetItemSchema := map[string]any{"type": "string", "minLength": 1, "maxLength": 65536}
			switch len(obligation.DeclarationTargetSelectorCandidateRefs) {
			case 1:
				prospectiveTargetItemSchema["const"] = obligation.DeclarationTargetSelectorCandidateRefs[0]
			default:
				if len(obligation.DeclarationTargetSelectorCandidateRefs) > 1 {
					prospectiveTargetItemSchema["enum"] = append([]string(nil), obligation.DeclarationTargetSelectorCandidateRefs...)
				}
			}
			constraint := acquisition.ProspectiveTargetSatisfactionConstraint
			if constraint == nil {
				return fmt.Errorf("runtime semantic proof-batch coverage %q has no typed prospective target constraint", coverageID)
			}
			prospectiveTargetItemAllOf := []any{
				map[string]any{"not": map[string]any{"pattern": "^/"}},
				map[string]any{"not": map[string]any{"pattern": `(^|/)\.(/|$)`}},
				map[string]any{"not": map[string]any{"pattern": `(^|/)\.\.(/|$)`}},
				map[string]any{"not": map[string]any{"pattern": `\\`}},
			}
			prospectiveTargetItemSchema["allOf"] = prospectiveTargetItemAllOf
			prospectiveTargetRefsSchema := map[string]any{
				"type": "array", "minItems": 1, "maxItems": RuntimeProspectiveTargetRefsMaxCount,
				"uniqueItems": true, "items": prospectiveTargetItemSchema,
			}
			clauseCoverage := make([]any, 0, len(constraint.AllOf))
			for _, clause := range constraint.Normalized().AllOf {
				clausePredicates := make([]any, 0, len(clause.AllOf))
				for _, predicate := range clause.AllOf {
					switch predicate.Kind {
					case RuntimeProspectiveTargetPredicatePathSuffix:
						clausePredicates = append(clausePredicates, map[string]any{"pattern": regexp.QuoteMeta(predicate.Value) + "$"})
					case RuntimeProspectiveTargetPredicatePathPrefix:
						clausePredicates = append(clausePredicates, map[string]any{"pattern": "^" + regexp.QuoteMeta(predicate.Value)})
					case RuntimeProspectiveTargetPredicatePathExact:
						clausePredicates = append(clausePredicates, map[string]any{"const": predicate.Value})
					case RuntimeProspectiveTargetPredicatePathSegmentNotEqual:
						clausePredicates = append(clausePredicates, map[string]any{"not": map[string]any{"pattern": "(^|/)" + regexp.QuoteMeta(predicate.Value) + "(/|$)"}})
					default:
						return fmt.Errorf("runtime semantic proof-batch coverage %q has unsupported prospective target predicate %q", coverageID, predicate.Kind)
					}
				}
				clauseCoverage = append(clauseCoverage, map[string]any{
					"contains": map[string]any{"type": "string", "allOf": clausePredicates}, "minContains": 1,
				})
			}
			prospectiveTargetRefsSchema["allOf"] = clauseCoverage
			targetProperties["prospectiveTargetRefs"] = prospectiveTargetRefsSchema
		}
		proposalProperties := map[string]any{
			"ownerModuleId":         map[string]any{"const": acquisition.AcquisitionOwnerModuleID},
			"operationKind":         map[string]any{"const": acquisition.AcquisitionOperationKind},
			"requiredEvidenceKinds": exactStringArraySchema(evidenceObligation.CurrentRequiredEvidenceKinds),
			"target": map[string]any{
				"required":   targetRequired,
				"properties": targetProperties,
			},
		}
		then := map[string]any{"properties": proposalProperties}
		if acquisition.AcquisitionOperationVariantID != "" {
			then["required"] = []string{"operationVariantId"}
			proposalProperties["operationVariantId"] = map[string]any{"const": acquisition.AcquisitionOperationVariantID}
		} else {
			then["not"] = map[string]any{"required": []string{"operationVariantId"}}
		}
		allOf = append(allOf, map[string]any{
			"if":   map[string]any{"properties": map[string]any{"coverageWorkItemId": map[string]any{"const": string(coverageID)}}},
			"then": then,
		})
	}
	items["allOf"] = allOf
	return nil
}

func attachRuntimeDefinitionGapSchemaForRequest(schema map[string]any, normalRequired, gapBatchRequired []string) {
	commonRequired := []string{"documentKind", "schemaVersion", "manifestHash", "definitionSeedHash", "planStep"}
	gapRequired := append(append([]string(nil), commonRequired...), "resultKind", "gapKind", "offendingItemRefs", "diagnosticMessage")
	gapRequired = append(gapRequired, gapBatchRequired...)
	schema["required"] = commonRequired
	schema["anyOf"] = []any{
		map[string]any{
			"required": normalRequired,
			"not":      map[string]any{"required": []string{"resultKind"}},
		},
		map[string]any{
			"required": gapRequired,
			"properties": map[string]any{
				"resultKind": map[string]any{"const": RuntimeDefinitionGapResultKind},
			},
			"not": map[string]any{"anyOf": []any{
				map[string]any{"required": []string{"coverageOrder"}},
				map[string]any{"required": []string{"proposals"}},
			}},
		},
	}
	claimCondition := map[string]any{
		"if": map[string]any{
			"required":   []string{"gapKind"},
			"properties": map[string]any{"gapKind": map[string]any{"const": string(RuntimeDefinitionGapUndeclaredPrerequisite)}},
		},
		"then": map[string]any{"required": []string{"prerequisiteClaims"}},
		"else": map[string]any{"not": map[string]any{"required": []string{"prerequisiteClaims"}}},
	}
	allOf, _ := schema["allOf"].([]any)
	schema["allOf"] = append(allOf, claimCondition)
}

func stringArraySchema() map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
}

func stringEnumSchema(values []string) map[string]any {
	values = normalizeStrings(values)
	if values == nil {
		values = []string{}
	}
	return map[string]any{"type": "string", "maxLength": 65536, "enum": values}
}

func stringEnumSchemaWithMinimum(values []string, minimum int) map[string]any {
	schema := stringEnumSchema(values)
	schema["minLength"] = minimum
	return schema
}

func stringEnumArraySchema(values []string) map[string]any {
	values = normalizeStrings(values)
	if values == nil {
		values = []string{}
	}
	return map[string]any{"type": "array", "maxItems": len(values), "uniqueItems": true, "items": map[string]any{"type": "string", "maxLength": 65536, "enum": values}}
}

func stringEnumArraySchemaWithMinimum(values []string, minimum int) map[string]any {
	schema := stringEnumArraySchema(values)
	schema["minItems"] = minimum
	schema["maxItems"] = minimum
	schema["uniqueItems"] = true
	return schema
}

func exactStringArraySchema(values []string) map[string]any {
	values = normalizeStrings(values)
	if values == nil {
		values = []string{}
	}
	item := map[string]any{"type": "string", "maxLength": 65536, "enum": values}
	if len(values) == 1 {
		item = map[string]any{"const": values[0]}
	}
	return map[string]any{
		"type": "array", "minItems": len(values), "maxItems": len(values), "uniqueItems": true,
		"items": item,
	}
}

func stringEnumArraySchemaWithMaximum(values []string, maximum, minimum int) map[string]any {
	schema := stringEnumArraySchema(values)
	if maximum > len(values) {
		maximum = len(values)
	}
	schema["minItems"] = minimum
	schema["maxItems"] = maximum
	schema["uniqueItems"] = true
	return schema
}
