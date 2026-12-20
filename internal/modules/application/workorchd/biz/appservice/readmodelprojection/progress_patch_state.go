package readmodelprojection

import (
	"strings"

	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

func appliedPatchTargetCount(items []projectioncontract.Patch) int {
	if len(items) == 0 {
		return 0
	}
	targets := map[string]struct{}{}
	for _, item := range items {
		if item.State != "applied" {
			continue
		}
		target := strings.TrimSpace(item.TargetRef)
		if target == "" {
			target = strings.TrimSpace(item.ID)
		}
		if target == "" {
			continue
		}
		targets[target] = struct{}{}
	}
	return len(targets)
}
