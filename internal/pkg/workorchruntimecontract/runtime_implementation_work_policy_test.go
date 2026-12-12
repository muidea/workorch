package workorchruntimecontract

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func implementationWorkPolicyFixture() RuntimeImplementationWorkPolicy {
	return RuntimeImplementationWorkPolicy{
		ProtocolRef: RuntimeImplementationWorkProtocolV1, OwnerModuleID: RuntimeModuleFile,
		AllowedOperations:     []RuntimeOperationVariantRef{{Kind: StepKindFileWrite}, {Kind: RuntimeBlockKindPatchApply, VariantID: "text_replace"}},
		AllowedTargetPolicies: []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExistingOwnerScope, RuntimeOperationTargetPolicyProspectiveOwnerTarget},
		TargetSelectorRef:     "work-scope", TargetSelectorOwnerRef: "profile/example", TargetSelectorSubjectRef: "implementation",
		TargetSelectorCandidateRefs:          []string{"resource-a", "resource-b"},
		ProspectiveTargetAllOfConstraintRefs: []string{"constraint-a", "constraint-b"},
		MaxRepeatedWorkStates:                2, MaxTargetsPerRound: 2,
		RequireFreshObservation: true, RequireFreshValidation: true, ProtectValidationInputs: true,
	}
}

func implementationWorkProfilesFixture() []RuntimeProfileContract {
	policy := implementationWorkPolicyFixture()
	return []RuntimeProfileContract{{ID: "example", EvidenceRequirements: []RuntimeProfileEvidenceRequirement{{
		ID: "*", Scope: "dodItem", RequiredEvidenceKinds: []string{EvidenceKindValidation},
		AcceptedStepKinds: []string{RuntimeBlockKindManagedValidationSession}, ImplementationWorkPolicy: &policy,
	}}}}
}

func TestRuntimeImplementationWorkPolicyRejectsUnboundedOrExpandedAuthority(t *testing.T) {
	base := implementationWorkPolicyFixture()
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*RuntimeImplementationWorkPolicy){
		"unknown protocol":  func(p *RuntimeImplementationWorkPolicy) { p.ProtocolRef = "next" },
		"cross owner":       func(p *RuntimeImplementationWorkPolicy) { p.OwnerModuleID = RuntimeModuleShell },
		"unknown operation": func(p *RuntimeImplementationWorkPolicy) { p.AllowedOperations[0].Kind = "unknown" },
		"read is not work": func(p *RuntimeImplementationWorkPolicy) {
			p.AllowedOperations = []RuntimeOperationVariantRef{{Kind: StepKindFileRead}}
		},
		"unscoped effect": func(p *RuntimeImplementationWorkPolicy) {
			p.OwnerModuleID = RuntimeModuleShell
			p.AllowedOperations = []RuntimeOperationVariantRef{{Kind: StepKindShellCommand}}
		},
		"unknown variant": func(p *RuntimeImplementationWorkPolicy) { p.AllowedOperations[0].VariantID = "invented" },
		"duplicate operation": func(p *RuntimeImplementationWorkPolicy) {
			p.AllowedOperations = append(p.AllowedOperations, p.AllowedOperations[0])
		},
		"missing operations":  func(p *RuntimeImplementationWorkPolicy) { p.AllowedOperations = nil },
		"oversize operations": func(p *RuntimeImplementationWorkPolicy) { p.AllowedOperations = make([]RuntimeOperationVariantRef, 9) },
		"unknown policy":      func(p *RuntimeImplementationWorkPolicy) { p.AllowedTargetPolicies[0] = "unrestricted" },
		"duplicate policy": func(p *RuntimeImplementationWorkPolicy) {
			p.AllowedTargetPolicies = append(p.AllowedTargetPolicies, p.AllowedTargetPolicies[0])
		},
		"missing policies":                func(p *RuntimeImplementationWorkPolicy) { p.AllowedTargetPolicies = nil },
		"missing selector":                func(p *RuntimeImplementationWorkPolicy) { p.TargetSelectorRef = "" },
		"wildcard owner":                  func(p *RuntimeImplementationWorkPolicy) { p.TargetSelectorOwnerRef = "*" },
		"invalid subject":                 func(p *RuntimeImplementationWorkPolicy) { p.TargetSelectorSubjectRef = "bad\nsubject" },
		"oversize subject":                func(p *RuntimeImplementationWorkPolicy) { p.TargetSelectorSubjectRef = strings.Repeat("x", 513) },
		"bad utf8":                        func(p *RuntimeImplementationWorkPolicy) { p.TargetSelectorSubjectRef = string([]byte{255}) },
		"zero repeated-state guard":       func(p *RuntimeImplementationWorkPolicy) { p.MaxRepeatedWorkStates = 0 },
		"negative repeated-state guard":   func(p *RuntimeImplementationWorkPolicy) { p.MaxRepeatedWorkStates = -1 },
		"oversize repeated-state guard":   func(p *RuntimeImplementationWorkPolicy) { p.MaxRepeatedWorkStates = 9 },
		"input revision without protocol": func(p *RuntimeImplementationWorkPolicy) { p.MaxInputRevisionsPerCWI = 1 },
		"negative input revision limit": func(p *RuntimeImplementationWorkPolicy) {
			p.InputRevisionProtocolRef = RuntimeValidationInputRevisionProtocolV1
			p.MaxInputRevisionsPerCWI = -1
		},
		"zero targets":      func(p *RuntimeImplementationWorkPolicy) { p.MaxTargetsPerRound = 0 },
		"oversize targets":  func(p *RuntimeImplementationWorkPolicy) { p.MaxTargetsPerRound = 9 },
		"no observation":    func(p *RuntimeImplementationWorkPolicy) { p.RequireFreshObservation = false },
		"no validation":     func(p *RuntimeImplementationWorkPolicy) { p.RequireFreshValidation = false },
		"weaken old inputs": func(p *RuntimeImplementationWorkPolicy) { p.ProtectValidationInputs = false },
		"unbounded creation": func(p *RuntimeImplementationWorkPolicy) {
			p.TargetSelectorCandidateRefs = nil
			p.ProspectiveTargetAllOfConstraintRefs = nil
		},
		"duplicate candidates": func(p *RuntimeImplementationWorkPolicy) { p.TargetSelectorCandidateRefs = []string{"same", " same "} },
		"blank candidate":      func(p *RuntimeImplementationWorkPolicy) { p.TargetSelectorCandidateRefs = []string{" "} },
		"wildcard candidate":   func(p *RuntimeImplementationWorkPolicy) { p.TargetSelectorCandidateRefs = []string{"*"} },
		"oversize candidates":  func(p *RuntimeImplementationWorkPolicy) { p.TargetSelectorCandidateRefs = make([]string, 9) },
		"duplicate constraints": func(p *RuntimeImplementationWorkPolicy) {
			p.ProspectiveTargetAllOfConstraintRefs = []string{"same", "same"}
		},
		"unused constraints": func(p *RuntimeImplementationWorkPolicy) {
			p.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExactTarget}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p := base.Clone()
			mutate(&p)
			if err := p.Validate(); err == nil {
				t.Fatal("invalid declaration accepted")
			}
			if err := p.Normalized().Validate(); err == nil {
				t.Fatal("normalization erased invalid declaration")
			}
		})
	}
}

func TestRuntimeImplementationWorkPolicyEveryFieldIsHashBound(t *testing.T) {
	base := implementationWorkProfilesFixture()
	policy := base[0].EvidenceRequirements[0].ImplementationWorkPolicy
	for i := 0; i < reflect.TypeOf(*policy).NumField(); i++ {
		field := reflect.TypeOf(*policy).Field(i)
		t.Run(field.Name, func(t *testing.T) {
			changed := CloneRuntimeProfileContracts(base)
			p := changed[0].EvidenceRequirements[0].ImplementationWorkPolicy
			v := reflect.ValueOf(p).Elem().Field(i)
			switch v.Kind() {
			case reflect.String:
				v.SetString(v.String() + "-changed")
			case reflect.Bool:
				v.SetBool(!v.Bool())
			case reflect.Int:
				v.SetInt(v.Int() + 1)
			case reflect.Slice:
				if v.Len() == 0 {
					v.Set(reflect.Append(v, reflect.ValueOf("mutated")))
				} else {
					v.SetLen(v.Len() - 1)
				}
			default:
				t.Fatalf("add a hash mutation for %s", field.Name)
			}
			if SameRuntimeProfileContracts(base, changed) || StableRuntimeProfileContractsHash(base) == StableRuntimeProfileContractsHash(changed) {
				t.Fatal("policy change lost from sealed profile identity")
			}
			if StableRuntimeImplementationWorkPolicyHash(*policy) == StableRuntimeImplementationWorkPolicyHash(*p) {
				t.Fatal("policy hash lost field")
			}
		})
	}
	if err := policy.Validate(); err != nil {
		t.Fatalf("clone mutated source: %v", err)
	}
	clone := CloneRuntimeProfileContracts(base)
	clone[0].EvidenceRequirements[0].ImplementationWorkPolicy.AllowedOperations[0].Kind = "changed"
	clone[0].EvidenceRequirements[0].ImplementationWorkPolicy.TargetSelectorCandidateRefs[0] = "changed"
	if err := policy.Validate(); err != nil {
		t.Fatalf("nested clone alias: %v", err)
	}
	if policy.TargetSelectorCandidateRefs[0] != "resource-a" {
		t.Fatal("target clone alias")
	}
}

func TestRuntimeImplementationWorkPolicyCanonicalAndRawRoundTrips(t *testing.T) {
	base := implementationWorkPolicyFixture()
	reordered := base.Clone()
	slices.Reverse(reordered.AllowedOperations)
	slices.Reverse(reordered.AllowedTargetPolicies)
	slices.Reverse(reordered.TargetSelectorCandidateRefs)
	slices.Reverse(reordered.ProspectiveTargetAllOfConstraintRefs)
	if !SameRuntimeImplementationWorkPolicy(&base, &reordered) || StableRuntimeImplementationWorkPolicyHash(base) != StableRuntimeImplementationWorkPolicyHash(reordered) {
		t.Fatal("ordering changes policy identity")
	}
	profiles := implementationWorkProfilesFixture()
	profiles[0].EvidenceRequirements[0].ImplementationWorkPolicy.TargetSelectorCandidateRefs = []string{" x ", "x", " "}
	clone := CloneRuntimeProfileContracts(profiles)
	if !reflect.DeepEqual(clone, profiles) {
		t.Fatal("raw clone normalized invalid policy")
	}
	wire, err := json.Marshal(profiles)
	if err != nil {
		t.Fatal(err)
	}
	var restored []RuntimeProfileContract
	if err := json.Unmarshal(wire, &restored); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(restored, profiles) {
		t.Fatal("current JSON round trip lost declaration")
	}
	if err := ValidateRuntimeProfileContracts(restored); err == nil {
		t.Fatal("invalid stored declaration was repaired by load")
	}
}

func supportedImplementationWorkProfilesFixture() []RuntimeProfileContract {
	profiles := implementationWorkProfilesFixture()
	policy := profiles[0].EvidenceRequirements[0].ImplementationWorkPolicy
	policy.AllowedOperations = []RuntimeOperationVariantRef{{Kind: StepKindFileWrite}, {Kind: StepKindFileEdit}}
	policy.TargetSelectorRef = RuntimeImplementationWorkFileWorkspaceDeliverableSelectorRef
	policy.TargetSelectorCandidateRefs = nil
	policy.ProspectiveTargetAllOfConstraintRefs = []string{
		RuntimeImplementationWorkConstraintWorkspaceRelativePath,
		RuntimeImplementationWorkConstraintNewTargetOwnerSelector,
	}
	return profiles
}

func TestRuntimeImplementationWorkAvailabilityRequiresIntegratedOwnerProtocol(t *testing.T) {
	profiles := implementationWorkProfilesFixture()
	if err := ValidateRuntimeProfileContracts(profiles); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRuntimeImplementationWorkAvailability(profiles); !errors.Is(err, ErrRuntimeImplementationWorkUnavailable) {
		t.Fatalf("availability = %v", err)
	}
	report := ExplainRuntimeImplementationWorkAvailability(profiles)
	if report.Available || len(report.Blockers) != 1 || report.Blockers[0].ProfileID != profiles[0].ID {
		t.Fatalf("unexpected readiness report: %#v", report)
	}
	if !strings.HasPrefix(report.Blockers[0].Reason, ErrRuntimeImplementationWorkUnavailable.Error()) {
		t.Fatalf("unexpected valid-policy blocker: %#v", report.Blockers[0])
	}
	invalid := CloneRuntimeProfileContracts(profiles)
	invalid[0].EvidenceRequirements[0].ImplementationWorkPolicy.MaxRepeatedWorkStates = 0
	invalidReport := ExplainRuntimeImplementationWorkAvailability(invalid)
	if invalidReport.Available || len(invalidReport.Blockers) != 1 || !strings.Contains(invalidReport.Blockers[0].Reason, "invalid implementation work declaration") {
		t.Fatalf("invalid declaration was not diagnosed: %#v", invalidReport)
	}
	execution := RuntimeExecutionContract{StateChangePolicy: RuntimeStateChangeAllowedButNotRequired, ProfileContracts: profiles}
	if err := execution.Validate(); err != nil {
		t.Fatalf("pure execution source contract rejected valid declaration: %v", err)
	}
	if err := execution.ValidateExecutableAdmission(); !errors.Is(err, ErrRuntimeImplementationWorkUnavailable) {
		t.Fatalf("executable ingress bypassed readiness: %v", err)
	}
	supported := supportedImplementationWorkProfilesFixture()
	if err := ValidateRuntimeProfileContracts(supported); err != nil {
		t.Fatal(err)
	}
	if report := ExplainRuntimeImplementationWorkAvailability(supported); !report.Available || len(report.Blockers) != 0 {
		t.Fatalf("integrated owner protocol unavailable: %#v", report)
	}
	if err := ValidateRuntimeImplementationWorkAvailability(supported); err != nil {
		t.Fatalf("integrated protocol: %v", err)
	}
	if err := (RuntimeExecutionContract{StateChangePolicy: RuntimeStateChangeAllowedButNotRequired, ProfileContracts: supported}).ValidateExecutableAdmission(); err != nil {
		t.Fatalf("integrated executable admission: %v", err)
	}
	unsupported := CloneRuntimeProfileContracts(supported)
	unsupported[0].EvidenceRequirements[0].ImplementationWorkPolicy.TargetSelectorRef = "file/not-integrated"
	if err := unsupported[0].EvidenceRequirements[0].ImplementationWorkPolicy.Validate(); err != nil {
		t.Fatalf("unsupported fixture must remain syntactically valid: %v", err)
	}
	if err := ValidateRuntimeImplementationWorkAvailability(unsupported); !errors.Is(err, ErrRuntimeImplementationWorkUnavailable) {
		t.Fatalf("unintegrated selector became executable: %v", err)
	}
	profiles[0].EvidenceRequirements[0].ImplementationWorkPolicy = nil
	if report := ExplainRuntimeImplementationWorkAvailability(profiles); !report.Available || len(report.Blockers) != 0 {
		t.Fatalf("cleared policy remains blocked: %#v", report)
	}
	if err := ValidateRuntimeImplementationWorkAvailability(profiles); err != nil {
		t.Fatal(err)
	}
	if err := (RuntimeExecutionContract{StateChangePolicy: RuntimeStateChangeAllowedButNotRequired, ProfileContracts: profiles}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeImplementationWorkAvailabilityRejectsUnsupportedCombinations(t *testing.T) {
	for name, change := range map[string]func(*RuntimeImplementationWorkPolicy){
		"edit cannot create": func(p *RuntimeImplementationWorkPolicy) {
			p.AllowedOperations = []RuntimeOperationVariantRef{{Kind: StepKindFileEdit}}
		},
		"write cannot replace": func(p *RuntimeImplementationWorkPolicy) {
			p.AllowedOperations = []RuntimeOperationVariantRef{{Kind: StepKindFileWrite}}
		},
		"selector":         func(p *RuntimeImplementationWorkPolicy) { p.TargetSelectorRef = "file/not-integrated" },
		"fixed candidates": func(p *RuntimeImplementationWorkPolicy) { p.TargetSelectorCandidateRefs = []string{"resource-a"} },
		"additional constraint": func(p *RuntimeImplementationWorkPolicy) {
			p.ProspectiveTargetAllOfConstraintRefs = append(p.ProspectiveTargetAllOfConstraintRefs, "undeclared-owner-contract")
		},
		"missing owner selector": func(p *RuntimeImplementationWorkPolicy) {
			p.ProspectiveTargetAllOfConstraintRefs = []string{RuntimeImplementationWorkConstraintWorkspaceRelativePath}
		},
		"unintegrated variant": func(p *RuntimeImplementationWorkPolicy) {
			p.AllowedOperations = []RuntimeOperationVariantRef{{Kind: RuntimeBlockKindPatchApply, VariantID: "text_replace"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			profiles := supportedImplementationWorkProfilesFixture()
			change(profiles[0].EvidenceRequirements[0].ImplementationWorkPolicy)
			if err := ValidateRuntimeProfileContracts(profiles); err != nil {
				t.Fatalf("negative must remain a valid declaration: %v", err)
			}
			if err := ValidateRuntimeImplementationWorkAvailability(profiles); !errors.Is(err, ErrRuntimeImplementationWorkUnavailable) {
				t.Fatalf("unsupported combination admitted: %v", err)
			}
		})
	}
}

func TestRuntimeImplementationWorkPolicyCannotWeakenTerminalProofOrConflict(t *testing.T) {
	profiles := implementationWorkProfilesFixture()
	profiles[0].EvidenceRequirements[0].RequiredEvidenceKinds = []string{EvidenceKindStateChange}
	if err := ValidateRuntimeProfileContracts(profiles); err == nil {
		t.Fatal("intermediate work became terminal proof")
	}
	profiles = implementationWorkProfilesFixture()
	exact := CloneRuntimeProfileContracts(profiles)[0].EvidenceRequirements[0]
	exact.ID = "exact-cwi"
	profiles[0].EvidenceRequirements = append(profiles[0].EvidenceRequirements, exact)
	if err := ValidateRuntimeProfileContracts(profiles); err != nil {
		t.Fatal(err)
	}
	exact.ImplementationWorkPolicy.MaxRepeatedWorkStates++
	if err := ValidateRuntimeProfileContracts(profiles); err == nil {
		t.Fatal("exact policy silently overrides wildcard boundary")
	}
}

func TestRuntimeImplementationWorkAvailabilityAcceptsOnlyMatchingFileTargetPolicies(t *testing.T) {
	for _, policy := range []RuntimeOperationTargetPolicy{RuntimeOperationTargetPolicyExactTarget, RuntimeOperationTargetPolicyExistingOwnerScope, RuntimeOperationTargetPolicyProspectiveOwnerTarget} {
		profiles := supportedImplementationWorkProfilesFixture()
		p := profiles[0].EvidenceRequirements[0].ImplementationWorkPolicy
		p.AllowedTargetPolicies = []RuntimeOperationTargetPolicy{policy}
		if policy == RuntimeOperationTargetPolicyProspectiveOwnerTarget {
			p.AllowedOperations = []RuntimeOperationVariantRef{{Kind: StepKindFileWrite}}
		} else {
			p.AllowedOperations = []RuntimeOperationVariantRef{{Kind: StepKindFileEdit}}
			p.ProspectiveTargetAllOfConstraintRefs = nil
		}
		if err := ValidateRuntimeProfileContracts(profiles); err != nil {
			t.Fatal(err)
		}
		if err := ValidateRuntimeImplementationWorkAvailability(profiles); err != nil {
			t.Fatalf("matching File policy %s: %v", policy, err)
		}
	}
}

func TestInputRevisionMethodHasNoCumulativeAllowanceAndPreservesSourceImage(t *testing.T) {
	p := implementationWorkPolicyFixture()
	p.InputRevisionProtocolRef = RuntimeValidationInputRevisionProtocolV1
	for _, count := range []int{0, 4, 12, 64} {
		p.MaxInputRevisionsPerCWI = count
		if err := p.Validate(); err != nil {
			t.Fatal(count, err)
		}
		original, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var restored RuntimeImplementationWorkPolicy
		if err := json.Unmarshal(original, &restored); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(p, restored) || StableRuntimeImplementationWorkPolicyHash(p) != StableRuntimeImplementationWorkPolicyHash(restored) {
			t.Fatal("source image changed on load")
		}
		method := restored.ExecutionMethod()
		if method.MaxInputRevisionsPerCWI != 0 || method.InputRevisionProtocolRef != p.InputRevisionProtocolRef || restored.MaxInputRevisionsPerCWI != count {
			t.Fatal("method lost permission or modified original source")
		}
		if err := method.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRuntimeImplementationWorkPolicyUnverifiedCheckpointAndInitialProofRoles(t *testing.T) {
	base := implementationWorkPolicyFixture()
	base.MaxUnverifiedEffectRounds = 3
	base.InitialTerminalProofEvidenceRoles = []string{" role_b ", "role_a"}
	normalized := base.Normalized()
	if !slices.Equal(normalized.InitialTerminalProofEvidenceRoles, []string{"role_a", "role_b"}) {
		t.Fatalf("Normalized InitialTerminalProofEvidenceRoles = %v", normalized.InitialTerminalProofEvidenceRoles)
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("valid checkpoint/initial-role policy rejected: %v", err)
	}
	cloned := base.Clone()
	cloned.InitialTerminalProofEvidenceRoles[0] = "mutated"
	if base.InitialTerminalProofEvidenceRoles[0] == "mutated" {
		t.Fatal("Clone aliased InitialTerminalProofEvidenceRoles")
	}
	method := base.ExecutionMethod()
	if method.MaxUnverifiedEffectRounds != 3 || !slices.Equal(method.InitialTerminalProofEvidenceRoles, base.InitialTerminalProofEvidenceRoles) {
		t.Fatalf("ExecutionMethod altered checkpoint/role fields: %+v", method)
	}

	other := implementationWorkPolicyFixture()
	other.MaxUnverifiedEffectRounds = 2
	other.InitialTerminalProofEvidenceRoles = []string{"role_a", "role_b"}
	if SameRuntimeImplementationWorkPolicy(&base, &other) || StableRuntimeImplementationWorkPolicyHash(base) == StableRuntimeImplementationWorkPolicyHash(other) {
		t.Fatal("MaxUnverifiedEffectRounds change lost from equality/hash")
	}

	for name, mutate := range map[string]func(*RuntimeImplementationWorkPolicy){
		"negative checkpoint": func(p *RuntimeImplementationWorkPolicy) { p.MaxUnverifiedEffectRounds = -1 },
		"checkpoint above 8":  func(p *RuntimeImplementationWorkPolicy) { p.MaxUnverifiedEffectRounds = 9 },
		"too many roles": func(p *RuntimeImplementationWorkPolicy) {
			p.InitialTerminalProofEvidenceRoles = []string{"r1", "r2", "r3", "r4", "r5", "r6", "r7", "r8", "r9"}
		},
		"blank role":             func(p *RuntimeImplementationWorkPolicy) { p.InitialTerminalProofEvidenceRoles = []string{" "} },
		"wildcard role":          func(p *RuntimeImplementationWorkPolicy) { p.InitialTerminalProofEvidenceRoles = []string{"role*"} },
		"duplicate initial role": func(p *RuntimeImplementationWorkPolicy) { p.InitialTerminalProofEvidenceRoles = []string{"dup", "dup"} },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := base.Clone()
			mutate(&invalid)
			if err := invalid.Validate(); err == nil {
				t.Fatal("invalid checkpoint/role policy accepted")
			}
		})
	}
}
