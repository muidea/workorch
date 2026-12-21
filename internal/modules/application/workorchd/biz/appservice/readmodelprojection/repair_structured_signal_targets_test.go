package readmodelprojection

import (
	"testing"
)

func TestReadModelFallbackFailureTargetRefsUsesProgressFailureTargetScope(t *testing.T) {
	output := map[string]any{
		"currentExecutionProgress": map[string]any{
			"lastObservedFailure": map[string]any{
				"failureTargetScope": "failureTargets=target.txt",
			},
		},
	}

	targets := readModelFallbackFailureTargetRefs(output, "class=runtime_failed")

	if len(targets) != 1 || targets[0] != "target.txt" {
		t.Fatalf("targetRefs = %#v, want target from progress failure target scope", targets)
	}
}
