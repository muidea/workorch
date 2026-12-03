package workspace

import (
	"testing"

	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
)

func TestCompileTemplateProofProfilesSupportsOptionalEvidenceRole(t *testing.T) {
	policyPayload, err := workorcheventpayload.FromMap(map[string]any{"id": "artifact-recipe"})
	if err != nil {
		t.Fatal(err)
	}
	template := &WorkspaceTemplate{
		ID: "software-dev",
		DoDItems: []string{
			"Goal implemented",
			"Delivery entrypoint check",
			"Final result summary",
		},
		EvidencePolicies: []workorcheventpayload.Payload{policyPayload},
	}
	items := []DefinitionCandidateItem{
		{CandidateItemRef: "derived-dod:user:000001", Text: "User leaf feature"},
		{CandidateItemRef: "derived-dod:template:000001", Text: "Goal implemented"},
		{CandidateItemRef: "derived-dod:template:000002", Text: "Delivery entrypoint check"},
		{CandidateItemRef: "derived-dod:template:000003", Text: "Final result summary"},
	}
	hints := map[string]any{
		"templateProofBindings": map[string]any{
			"protocolRef": TemplateProofBindingsV1,
			"bindings": []any{
				map[string]any{
					"candidateItemRef": "derived-dod:template:000001",
					"text":             "Goal implemented",
					"profileId":        "software-dev",
					"evidenceRole":     "template_closeout",
					"lineageAssertions": []any{
						map[string]any{
							"ref":                 "template-goal-receipt",
							"kind":                "terminal_owner_operation_receipt",
							"consumptionPoint":    "post_terminal_delivery",
							"terminalContractRef": "runtime/terminal-receipt-proof",
							"receiptSourceScope":  "deliverable",
							"receiptSourceId":     "source_change",
							"ownerModuleId":       "blocks/file",
							"operationKind":       "file/write",
							"requiredEffectScope": "workspace_durable",
						},
					},
				},
				map[string]any{
					"candidateItemRef": "derived-dod:template:000002",
					"text":             "Delivery entrypoint check",
					"profileId":        "software-dev",
					"evidenceRole":     "template_closeout",
				},
				map[string]any{
					"candidateItemRef":   "derived-dod:template:000003",
					"text":               "Final result summary",
					"profileId":          "software-dev",
					"evidenceRole":       "template_closeout",
					"validationRecipeId": "artifact-recipe",
					"lineageAssertions": []any{
						map[string]any{
							"ref":                 "template-final-result-summary",
							"kind":                "terminal_result_evidence_index",
							"consumptionPoint":    "post_terminal_delivery",
							"terminalContractRef": "runtime/terminal-receipt-proof",
						},
					},
				},
			},
		},
	}
	profiles := map[string]any{
		"software-dev": map[string]any{
			"evidenceRequirements": []any{
				map[string]any{
					"id":                    "*",
					"scope":                 "dodItem",
					"requiredEvidenceKinds": []any{"validation"},
					"acceptedStepKinds":     []any{"validation/managed_session"},
				},
			},
		},
	}
	hintsPayload, err := workorcheventpayload.FromMap(hints)
	if err != nil {
		t.Fatal(err)
	}
	template.ContextHints = hintsPayload
	compiled, err := CompileTemplateProofProfiles(template, nil, profiles, items)
	if err != nil {
		t.Fatalf("CompileTemplateProofProfiles: %v", err)
	}
	reqs := compiled["software-dev"].(map[string]any)["evidenceRequirements"].([]any)
	rolesByID := map[string]string{}
	recipesByID := map[string]string{}
	for _, raw := range reqs {
		req := raw.(map[string]any)
		id, _ := req["id"].(string)
		if role, ok := req["evidenceRole"].(string); ok {
			rolesByID[id] = role
		}
		if recipe, ok := req["validationRecipeId"].(string); ok {
			recipesByID[id] = recipe
		}
	}
	// items order: user -> dod-001, template:000001 -> dod-002, template:000002 -> dod-003, template:000003 -> dod-004
	for _, id := range []string{"dod-002", "dod-003", "dod-004"} {
		if rolesByID[id] != "template_closeout" {
			t.Fatalf("%s evidenceRole = %q, want template_closeout", id, rolesByID[id])
		}
	}
	if recipesByID["dod-003"] != "" {
		t.Fatalf("role-only binding unexpectedly added validationRecipeId %q", recipesByID["dod-003"])
	}
	if recipesByID["dod-004"] != "artifact-recipe" {
		t.Fatalf("dod-004 validationRecipeId = %q, want artifact-recipe", recipesByID["dod-004"])
	}

	// Reject non-string / empty / control-character evidenceRole values.
	for _, badRole := range []any{123, "   ", "bad\nrole"} {
		badBindings := []any{
			map[string]any{
				"candidateItemRef": "derived-dod:template:000002",
				"text":             "Delivery entrypoint check",
				"profileId":        "software-dev",
				"evidenceRole":     badRole,
			},
		}
		badTemplate := *template
		badHints, err := workorcheventpayload.FromMap(map[string]any{
			"templateProofBindings": map[string]any{
				"protocolRef": TemplateProofBindingsV1,
				"bindings":    badBindings,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		badTemplate.ContextHints = badHints
		if _, err := CompileTemplateProofProfiles(&badTemplate, nil, profiles, items); err == nil {
			t.Fatalf("accepted invalid evidenceRole %#v", badRole)
		}
	}
}
