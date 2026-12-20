package readmodelprojection

import (
	"fmt"
	"sort"
	"strings"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	"github.com/muidea/workorch/internal/pkg/workorcheventpayload"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: task_plan_revision_order.go

func sortTaskPlanRevisions(plans []projectioncontract.TaskPlan) {
	sort.SliceStable(plans, func(i, j int) bool {
		leftAt := strings.TrimSpace(plans[i].OccurredAt)
		rightAt := strings.TrimSpace(plans[j].OccurredAt)
		if leftAt == rightAt {
			return plans[i].RevisionStepID < plans[j].RevisionStepID
		}
		if leftAt == "" {
			return false
		}
		if rightAt == "" {
			return true
		}
		return leftAt < rightAt
	})
}

// source: task_plan_state.go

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

// source: task_plan_revisions.go

func taskPlanRevisions(grouped map[string][]projectioncontract.TaskPlan) []projectioncontract.TaskPlan {
	ret := make([]projectioncontract.TaskPlan, 0)
	anchors := make([]string, 0, len(grouped))
	for anchor := range grouped {
		anchors = append(anchors, anchor)
	}
	sort.Strings(anchors)
	for _, anchor := range anchors {
		plans := grouped[anchor]
		sortTaskPlanRevisions(plans)
		for idx := range plans {
			plans[idx].Revision = idx + 1
			plans[idx].ID = fmt.Sprintf("%s/plan/%d", plans[idx].AnchorStepID, plans[idx].Revision)
			if plans[idx].Revision > 1 && plans[idx].State == "accepted" {
				plans[idx].State = "revised"
			}
			ret = append(ret, plans[idx])
		}
	}
	return ret
}

// source: repair_escalation.go

func repairEscalationProjection(snapshot readmodelcore.RunSnapshotState, recovery projectioncontract.RecoveryPlan) (ticketID string, reason string, context workorcheventpayload.Payload, ok bool) {
	if recovery.BlockingTicketID == "" {
		return "", "", workorcheventpayload.Payload{}, false
	}
	for _, item := range snapshot.Decisions {
		if item.ID != recovery.BlockingTicketID {
			continue
		}
		attempts, _ := item.Context.Int64("attempts")
		failureClass, _ := item.Context.String("failureClass")
		failureSignature, _ := item.Context.String("failureSignature")
		if attempts > 0 || strings.TrimSpace(failureClass) != "" || strings.TrimSpace(failureSignature) != "" {
			return item.ID, firstNonEmptyTimelineString(item.Reason, item.Question), item.Context.Clone(), true
		}
		return "", "", workorcheventpayload.Payload{}, false
	}
	return "", "", workorcheventpayload.Payload{}, false
}

// source: progress_patch_state.go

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
