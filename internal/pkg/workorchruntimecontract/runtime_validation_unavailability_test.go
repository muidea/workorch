package workorchruntimecontract

import (
	"encoding/json"
	"testing"
)

func TestValidationDiagnosticUnavailabilityIsExactAndCannotGrantRepair(t *testing.T) {
	d := ValidationFailureDiagnostic{SchemaVersion: ValidationFailureDiagnosticSchemaVersion, Class: ValidationDiagnosticOutputInconclusive, Unavailability: ValidationDiagnosticAssertionsUnavailable, OwnerCode: "owner_assertions_incomplete", Stage: "ordinary-test", Operation: RuntimeBlockKindManagedValidationSession, RecommendedEvidenceTargetType: ValidationEvidenceTargetValidationOutput}
	if err := validateRuntimeValidationInputDiagnostic(d); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRuntimeValidationDiagnosticFailureObservation(nil, RuntimeValidationProofRequirementBinding{}, nil, &RuntimeValidationFailureObservation{}, &d); err == nil {
		t.Fatal("unavailable diagnostic granted a separate failure target observation")
	}
	hash := StableRuntimeValidationFailureObservationDiagnosticHash(d, []string{"scope"})
	for _, change := range []func(*ValidationFailureDiagnostic){func(v *ValidationFailureDiagnostic) { v.Unavailability = ValidationDiagnosticInputChanged }, func(v *ValidationFailureDiagnostic) { v.Unavailability = "" }} {
		other := d.Clone()
		change(&other)
		if hash == StableRuntimeValidationFailureObservationDiagnosticHash(other, []string{"scope"}) || SameValidationFailureDiagnostic(&d, &other) {
			t.Fatal("diagnostic outcome lost identity")
		}
	}
	for name, change := range map[string]func(*ValidationFailureDiagnostic){"unknown": func(v *ValidationFailureDiagnostic) { v.Unavailability = "invented" }, "target": func(v *ValidationFailureDiagnostic) { v.TargetRefs = []string{"source"} }, "class": func(v *ValidationFailureDiagnostic) { v.Class = ValidationDiagnosticTestFailed }, "missing-owner": func(v *ValidationFailureDiagnostic) { v.OwnerCode = "" }} {
		t.Run(name, func(t *testing.T) {
			other := d.Clone()
			change(&other)
			if validateRuntimeValidationInputDiagnostic(other) == nil {
				t.Fatal("unavailable diagnostic accepted ambiguous/repair authority")
			}
		})
	}
	body, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var loaded ValidationFailureDiagnostic
	if err = json.Unmarshal(body, &loaded); err != nil {
		t.Fatal(err)
	}
	if !SameValidationFailureDiagnostic(&loaded, &d) {
		t.Fatal("persistence lost outcome")
	}
}

func TestValidationDiagnosticCapacityExceededProtectedInputTargetBoundary(t *testing.T) {
	d := ValidationFailureDiagnostic{
		SchemaVersion:                 ValidationFailureDiagnosticSchemaVersion,
		Class:                         ValidationDiagnosticOutputInconclusive,
		Unavailability:                ValidationDiagnosticCapacityExceeded,
		OwnerCode:                     "validation_failure_assertion_body_exceeded",
		Stage:                         "reviewed-cwi-behavior",
		Operation:                     RuntimeBlockKindManagedValidationSession,
		RecommendedEvidenceTargetType: ValidationEvidenceTargetValidationInput,
		FailureLocations:              []RuntimeValidationFailureLocation{{TargetRef: "workorch_validation/project/abc/input_test.go", Line: 14, Message: "native assertion body reached bytes=16419 above limit=16384"}},
	}
	if err := validateRuntimeValidationInputDiagnostic(d); err != nil {
		t.Fatalf("expected protected-input capacity_exceeded diagnostic to pass: %v", err)
	}
	if err := ValidateRuntimeValidationDiagnosticFailureObservation(nil, RuntimeValidationProofRequirementBinding{}, nil, &RuntimeValidationFailureObservation{}, &d); err == nil {
		t.Fatal("protected-input capacity diagnostic granted repair observation authority")
	}
	for name, change := range map[string]func(*ValidationFailureDiagnostic){
		"timed_out":       func(v *ValidationFailureDiagnostic) { v.TimedOut = true },
		"empty_locations": func(v *ValidationFailureDiagnostic) { v.FailureLocations = nil },
		"with_targets":    func(v *ValidationFailureDiagnostic) { v.TargetRefs = []string{"input.go"} },
		"with_input_loc": func(v *ValidationFailureDiagnostic) {
			v.InputLocations = []RuntimeValidationInputLocation{{TargetRef: "input.go", Line: 1, Column: 1, Code: "c", Symbol: "s"}}
		},
		"with_input_repair": func(v *ValidationFailureDiagnostic) {
			v.InputRepair = &RuntimeValidationInputRepair{ContractRef: "ref", TargetRef: "input.go"}
		},
		"with_input_addition": func(v *ValidationFailureDiagnostic) {
			v.InputAddition = RuntimeValidationInputAddition{RequiredCheckRef: "c", NativeCheckRef: "TestC", TargetRef: "x.go", ContentContractRef: "r", ContentRequirements: "q"}
		},
		"assertions_unavail":  func(v *ValidationFailureDiagnostic) { v.Unavailability = ValidationDiagnosticAssertionsUnavailable },
		"behavior_unobserved": func(v *ValidationFailureDiagnostic) { v.Unavailability = ValidationDiagnosticBehaviorUnobserved },
		"sources_unavail":     func(v *ValidationFailureDiagnostic) { v.Unavailability = ValidationDiagnosticSourcesUnavailable },
	} {
		t.Run(name, func(t *testing.T) {
			other := d.Clone()
			change(&other)
			if validateRuntimeValidationInputDiagnostic(other) == nil {
				t.Fatalf("case %q unexpectedly passed validateRuntimeValidationInputDiagnostic", name)
			}
		})
	}
}
