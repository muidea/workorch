package readmodelprojection

import (
	"strings"
)

func taskPlanStateFromStep(state string) string {
	switch strings.TrimSpace(state) {
	case "succeeded":
		return "accepted"
	case "failed":
		return "rejected"
	case "executing":
		return "proposed"
	default:
		return "proposed"
	}
}

func taskPlanStateFromDecomposition(state string) string {
	switch strings.TrimSpace(state) {
	case "completed":
		return "accepted"
	case "failed":
		return "rejected"
	default:
		return "proposed"
	}
}
