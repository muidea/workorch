package definitionquality

import (
	"context"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/activationcore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/definitioncore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/definitionports"
	workspacemodel "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
)

// source: quality.go

// Package definitionquality contains Goal/DoD quality checks and owner-read
// resolution adapters for the application definition boundary.
// helpers.

// source: helpers.go

func NormalizeDoDItems(items []string) []string {
	ret := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		ret = append(ret, item)
	}
	return ret
}

// source: types.go

type Command struct {
	WorkspaceID string   `json:"workspaceId"`
	GoalID      string   `json:"goalId,omitempty"`
	DoDID       string   `json:"doDId,omitempty"`
	GoalText    string   `json:"goalText,omitempty"`
	DoDItems    []string `json:"doDItems,omitempty"`
}

type Issue struct {
	Code       string `json:"code"`
	Severity   string `json:"severity"`
	Target     string `json:"target"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion,omitempty"`
}

type Check struct {
	WorkspaceID        string   `json:"workspaceId"`
	GoalID             string   `json:"goalId,omitempty"`
	DoDID              string   `json:"doDId,omitempty"`
	GoalText           string   `json:"goalText,omitempty"`
	DoDItems           []string `json:"doDItems,omitempty"`
	Executable         bool     `json:"executable"`
	Verifiable         bool     `json:"verifiable"`
	ExecutionScore     int      `json:"executionScore"`
	VerificationScore  int      `json:"verificationScore"`
	Status             string   `json:"status"`
	MissingConstraints []string `json:"missingConstraints,omitempty"`
	Suggestions        []string `json:"suggestions,omitempty"`
	Issues             []Issue  `json:"issues,omitempty"`
}

// source: check_helpers.go

func (c *Check) hasError(code string) bool {
	for _, issue := range c.Issues {
		if issue.Code == code && issue.Severity == "error" {
			return true
		}
	}
	return false
}

func (c *Check) addIssue(code string, severity string, target string, message string, suggestion string) {
	c.Issues = append(c.Issues, Issue{
		Code:       code,
		Severity:   severity,
		Target:     target,
		Message:    message,
		Suggestion: suggestion,
	})
	if suggestion != "" {
		c.addSuggestion(suggestion)
	}
}

func (c *Check) addMissingConstraint(value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	for _, existing := range c.MissingConstraints {
		if existing == value {
			return
		}
	}
	c.MissingConstraints = append(c.MissingConstraints, value)
}

func (c *Check) addSuggestion(value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	for _, existing := range c.Suggestions {
		if existing == value {
			return
		}
	}
	c.Suggestions = append(c.Suggestions, value)
}

// source: owner_read.go

func CheckGoalDoDQuality(ctx context.Context, hub magicevent.Hub, cmd Command) (Check, error) {
	if hub == nil {
		return Check{}, common.ErrInvalidArgument
	}
	workspaceID := common.WorkspaceID(strings.TrimSpace(cmd.WorkspaceID))
	if workspaceID == "" {
		return Check{}, common.ErrInvalidArgument
	}
	scopedCtx := common.ContextWithRuntimeWorkspaceID(ctx, workspaceID)

	goalText, resolvedGoalID, err := ResolveGoal(
		scopedCtx,
		func(ctx context.Context, id common.GoalID) (string, common.GoalID, error) {
			item, err := definitionports.ReadGoal(ctx, hub, id)
			if err != nil {
				return "", "", err
			}
			return strings.TrimSpace(item.Text), item.ID, nil
		},
		func(ctx context.Context, workspaceID common.WorkspaceID) (string, common.GoalID, error) {
			item, err := activationcore.SelectWorkspaceExecutionGoal(ctx, func(ctx context.Context, workspaceID common.WorkspaceID) ([]*workspacemodel.Goal, error) {
				return definitionports.ListGoalsByWorkspace(ctx, hub, workspaceID)
			}, workspaceID, "")
			if err != nil {
				return "", "", err
			}
			if item == nil {
				return "", "", nil
			}
			return strings.TrimSpace(item.Text), item.ID, nil
		},
		workspaceID,
		common.GoalID(strings.TrimSpace(cmd.GoalID)),
		cmd.GoalText,
	)
	if err != nil {
		return Check{}, err
	}
	dodItems, resolvedDoDID, err := ResolveDoD(
		scopedCtx,
		func(ctx context.Context, id common.DoDID) ([]string, common.DoDID, error) {
			item, err := definitionports.ReadDoD(ctx, hub, id)
			if err != nil {
				return nil, "", err
			}
			return definitioncore.NormalizeDoDItems(item.Items), item.ID, nil
		},
		func(ctx context.Context, workspaceID common.WorkspaceID) ([]string, common.DoDID, error) {
			item, err := activationcore.SelectWorkspaceExecutionDoD(ctx, func(ctx context.Context, workspaceID common.WorkspaceID) ([]*workspacemodel.DoD, error) {
				return definitionports.ListDoDsByWorkspace(ctx, hub, workspaceID)
			}, workspaceID, "")
			if err != nil {
				return nil, "", err
			}
			if item == nil {
				return nil, "", nil
			}
			return definitioncore.NormalizeDoDItems(item.Items), item.ID, nil
		},
		workspaceID,
		common.DoDID(strings.TrimSpace(cmd.DoDID)),
		cmd.DoDItems,
	)
	if err != nil {
		return Check{}, err
	}

	return Evaluate(workspaceID, resolvedGoalID, resolvedDoDID, goalText, dodItems), nil
}
