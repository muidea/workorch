package workspace

import (
	"bytes"
	"encoding/json"
	"fmt"

	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// DoD source mappings must not carry even an empty Goal-only field.
// In strict JSON Schema mode, inapplicable optional fields are encoded as null.
// Non-null presence mismatch and required/duplicate/unknown violations remain rejected.
func ValidateExecutionProofMappingWireFields(raw json.RawMessage) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	var contract string
	if err := json.Unmarshal(fields["ContractRef"], &contract); err != nil {
		return err
	}
	rawGoal, ok := fields["ConsumerGoalText"]
	goal := ok && !bytes.Equal(bytes.TrimSpace(rawGoal), []byte("null"))
	if (contract == runtimecontract.RuntimeGoalSourceExecutionProof && goal) || (contract == runtimecontract.RuntimeDoDSourceExecutionProof && !goal) {
		return nil
	}
	return fmt.Errorf("execution proof mapping contract/Goal field presence mismatch")
}
