package golang

import (
	"fmt"
	"strings"
	"testing"

	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestValidationInputRepairRefusesAmbiguityAndNonSymbolChanges(t *testing.T) {
	const native = "TestWorkOrchCWI_INPUT"
	target := shellSupplementTargetRef(native)
	for _, scenario := range []string{"exact", "ambiguous declaration", "local shadow", "wrong symbol", "wrong location", "test stdout", "out of scope", "old protocol", "truncated", "input changed", "function declaration", "assertion failure", "partial diagnostics", "overflow"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			input := "package checks\nconst workorchValue = 1\nfunc helper() int { return workOrchValue }\n"
			request := toolchain.CommandRequest{ValidationScopeTargetRefs: []string{target}, ValidationCheckAttestations: []runtimecontract.RuntimeValidationCheckAttestationBinding{{RequiredCheckRef: "required", NativeCheckRef: native, SupplementalNativeCheckRef: shellSupplementCheckRef(native), ObservationProtocolRef: shellGoEntrypointObservationProtocolRef}}, ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession}}
			record := toolchain.GoTestJSONDiagnosticRecord{Action: "build-output", Output: target + ":3:28: undefined: workOrchValue\n"}
			output := toolchain.CommandResult{WorkingDirectory: root, Command: "go", Args: []string{"test", "-json", "./..."}, ExitCode: 1, ValidationSourcesUnchanged: true}
			switch scenario {
			case "ambiguous declaration":
				input += "const WORKORCHVALUE = 2\n"
			case "local shadow":
				input += "func other() { workorchValue := 2; _ = workorchValue }\n"
			case "wrong symbol":
				record.Output = strings.ReplaceAll(record.Output, "workOrchValue", "missingValue")
			case "wrong location":
				record.Output = strings.ReplaceAll(record.Output, ":3:28:", ":3:27:")
			case "test stdout":
				record.Action = "output"
			case "out of scope":
				request.ValidationScopeTargetRefs = []string{"other.go"}
			case "old protocol":
				request.ValidationCheckAttestations[0].ObservationProtocolRef = shellGoSupplementObservationProtocolRef
			case "truncated":
				output.OutputTruncated = true
			case "input changed":
				output.ValidationSourcesUnchanged = false
			case "function declaration":
				input = strings.ReplaceAll(input, "const workorchValue = 1", "func workorchValue() int { return 1 }")
			case "assertion failure":
				record.Output = target + ":3:28: expected result did not match\n"
			case "partial diagnostics":
				record.Output += "subject.go:1:1: undefined: missing\n"
			case "overflow":
				for i := 4; i < 13; i++ {
					record.Output += fmt.Sprintf("%s:%d:1: undefined: workOrchValue\n", target, i)
				}
			}
			writeNativeStructureSource(t, root, target, input)
			output.GoTestJSONFacts = &toolchain.GoTestJSONFacts{DiagnosticRecords: []toolchain.GoTestJSONDiagnosticRecord{record}}
			_, repair := shellValidationInputCompileFact(output, request, "go")
			if (repair != nil) != (scenario == "exact") {
				t.Fatalf("unsafe/absent repair: %+v", repair)
			}
		})
	}
}

func TestValidationInputCompileDiagnosticSupportsMultiCheckSupplement(t *testing.T) {
	const native = "TestWorkOrchCWI_INPUT"
	const otherNative = "TestWorkOrchCWI_OBLIGATION"
	target := shellSupplementTargetRef(native)
	otherTarget := shellSupplementTargetRef(otherNative)
	root := t.TempDir()
	input := "package checks\nconst workorchValue = 1\nfunc helper() int { return workOrchValue }\n"
	writeNativeStructureSource(t, root, target, input)
	writeNativeStructureSource(t, root, otherTarget, "package checks\n")
	checks := []runtimecontract.RuntimeValidationCheckAttestationBinding{
		{RequiredCheckRef: "workorch-cwi-check-1", NativeCheckRef: native, SupplementalNativeCheckRef: shellSupplementCheckRef(native), ObservationProtocolRef: shellGoConjunctiveEntrypointObservationProtocolRef},
		{RequiredCheckRef: "workorch-obligation-check-1", NativeCheckRef: otherNative, ObservationProtocolRef: shellGoConjunctiveEntrypointObservationProtocolRef},
	}
	request := toolchain.CommandRequest{
		ValidationScopeTargetRefs:   []string{target, otherTarget},
		ValidationCheckAttestations: checks,
		ManagedValidation:           runtimecontract.RuntimeManagedValidation{RuntimeManaged: true, Kind: runtimecontract.RuntimeBlockKindManagedValidationSession},
	}
	record := toolchain.GoTestJSONDiagnosticRecord{Action: "build-output", Output: target + ":3:28: undefined: workOrchValue\n"}
	output := toolchain.CommandResult{WorkingDirectory: root, Command: "go", Args: []string{"test", "-json", "./..."}, ExitCode: 1, ValidationSourcesUnchanged: true,
		GoTestJSONFacts: &toolchain.GoTestJSONFacts{DiagnosticRecords: []toolchain.GoTestJSONDiagnosticRecord{record}}}
	locations, repair := shellValidationInputCompileFact(output, request, "go")
	if len(locations) != 1 || repair == nil || repair.RequiredCheckRef != checks[0].RequiredCheckRef || repair.TargetRef != target {
		t.Fatalf("multi-check supplement input repair failed: locations=%+v repair=%+v", locations, repair)
	}
	ambiguous := checks
	ambiguous[1].SupplementalNativeCheckRef = shellSupplementCheckRef(otherNative)
	request.ValidationCheckAttestations = ambiguous
	if _, ambiguousRepair := shellValidationInputCompileFact(output, request, "go"); ambiguousRepair != nil {
		t.Fatalf("ambiguous multi-supplement granted repair: %+v", ambiguousRepair)
	}
}
