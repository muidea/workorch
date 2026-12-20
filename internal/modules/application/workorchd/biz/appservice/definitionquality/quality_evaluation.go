package definitionquality

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/muidea/workorch/internal/pkg/common"
)

// source: evaluation_keywords.go

var actionKeywords = []string{
	"implement", "add", "fix", "update", "refactor", "generate", "migrate", "optimize", "review", "document",
	"实现", "新增", "修复", "更新", "重构", "生成", "迁移", "优化", "审查", "编写",
}

var measurableDoDKeywords = []string{
	"test", "build", "lint", "diff", "artifact", "report", "evidence", "metric", "assert", "verify", "command", "output",
	"测试", "构建", "编译", "静态检查", "校验", "验证", "证据", "报告", "交付物", "输出", "命令",
}

var scopeBoundaryKeywords = []string{
	"scope", "boundary", "exclude", "only", "not include", "out of scope",
	"范围", "边界", "仅", "只", "不包含", "不修改", "排除",
}

var riskConstraintKeywords = []string{
	"risk", "limitation", "dependency", "assumption", "constraint",
	"风险", "限制", "依赖", "假设", "约束",
}

// source: evaluation_helpers.go

func normalizeText(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	replacer := strings.NewReplacer("-", " ", "_", " ", "/", " ", ".", " ", ",", " ", "，", " ", ":", " ", "：", " ", ";", " ", "；", " ", "\n", " ", "\t", " ")
	return strings.Join(strings.Fields(replacer.Replace(value)), " ")
}

func containsAny(text string, keywords []string) bool {
	for _, keyword := range keywords {
		if keyword != "" && strings.Contains(text, keyword) {
			return true
		}
	}
	return false
}

func looksQuestionOnly(text string) bool {
	return strings.Contains(text, "?") || strings.Contains(text, "？")
}

func runeCount(value string) int {
	return utf8.RuneCountInString(strings.TrimSpace(value))
}

func clampScore(value int) int {
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}

// source: resolve_dod.go

func ResolveDoD(
	ctx context.Context,
	readByID func(context.Context, common.DoDID) ([]string, common.DoDID, error),
	readLatest func(context.Context, common.WorkspaceID) ([]string, common.DoDID, error),
	workspaceID common.WorkspaceID,
	requestedID common.DoDID,
	items []string,
) ([]string, common.DoDID, error) {
	items = NormalizeDoDItems(items)
	if len(items) > 0 {
		return items, requestedID, nil
	}
	if requestedID != "" {
		items, id, err := readByID(ctx, requestedID)
		if err != nil {
			return nil, "", err
		}
		if id == "" {
			return nil, "", common.ErrNotFound
		}
		return NormalizeDoDItems(items), id, nil
	}
	items, id, err := readLatest(ctx, workspaceID)
	if err != nil {
		if errors.Is(err, common.ErrInvalidArgument) || errors.Is(err, common.ErrConflict) {
			return nil, "", nil
		}
		return nil, "", err
	}
	if id == "" {
		return nil, "", nil
	}
	return NormalizeDoDItems(items), id, nil
}

// source: resolve.go

func ResolveGoal(
	ctx context.Context,
	readByID func(context.Context, common.GoalID) (string, common.GoalID, error),
	readLatest func(context.Context, common.WorkspaceID) (string, common.GoalID, error),
	workspaceID common.WorkspaceID,
	requestedID common.GoalID,
	text string,
) (string, common.GoalID, error) {
	text = strings.TrimSpace(text)
	if text != "" {
		return text, requestedID, nil
	}
	if requestedID != "" {
		text, id, err := readByID(ctx, requestedID)
		if err != nil {
			return "", "", err
		}
		if id == "" {
			return "", "", common.ErrNotFound
		}
		return strings.TrimSpace(text), id, nil
	}
	text, id, err := readLatest(ctx, workspaceID)
	if err != nil {
		if errors.Is(err, common.ErrInvalidArgument) || errors.Is(err, common.ErrConflict) {
			return "", "", nil
		}
		return "", "", err
	}
	if id == "" {
		return "", "", nil
	}
	return strings.TrimSpace(text), id, nil
}

// source: evaluate.go

func Evaluate(
	workspaceID common.WorkspaceID,
	goalID common.GoalID,
	dodID common.DoDID,
	goalText string,
	dodItems []string,
) Check {
	ret := Check{
		WorkspaceID:       string(workspaceID),
		GoalID:            string(goalID),
		DoDID:             string(dodID),
		GoalText:          goalText,
		DoDItems:          append([]string(nil), dodItems...),
		ExecutionScore:    100,
		VerificationScore: 100,
	}

	goalTextNorm := normalizeText(goalText)
	dodCombinedNorm := normalizeText(strings.Join(dodItems, " "))

	measurableCount := measurableDoDItemCount(dodItems)
	applyGoalQualitySignals(&ret, goalText, goalTextNorm)
	applyDoDQualitySignals(&ret, dodItems, measurableCount)
	applyCoverageConstraintSignals(&ret, goalTextNorm+" "+dodCombinedNorm)

	ret.ExecutionScore = clampScore(ret.ExecutionScore)
	ret.VerificationScore = clampScore(ret.VerificationScore)
	ret.Executable = ret.ExecutionScore >= 60 && !ret.hasError("goal_missing")
	ret.Verifiable = ret.VerificationScore >= 60 && len(dodItems) > 0 && measurableCount > 0 && !ret.hasError("dod_missing") && !ret.hasError("dod_not_measurable")
	if ret.Executable && ret.Verifiable {
		ret.Status = "ready"
	} else {
		ret.Status = "needs_refinement"
	}
	if len(ret.Suggestions) == 0 && ret.Status != "ready" {
		ret.addSuggestion("补充 Goal / DoD 的执行边界和验收证据，再重新发起预检。")
	}
	return ret
}

// source: evaluation_signals.go

func measurableDoDItemCount(items []string) int {
	var ret int
	for _, item := range items {
		itemNorm := normalizeText(item)
		if containsAny(itemNorm, measurableDoDKeywords) {
			ret++
		}
	}
	return ret
}

func applyGoalQualitySignals(check *Check, goalText string, goalTextNorm string) {
	if strings.TrimSpace(goalText) == "" {
		check.ExecutionScore -= 70
		check.addIssue("goal_missing", "error", "goal", "缺少 Goal，无法判断执行目标。", "补充一个明确、单一的目标描述。")
	}
	if runeCount(goalText) > 0 && runeCount(goalText) < 8 {
		check.ExecutionScore -= 15
		check.addIssue("goal_too_short", "warning", "goal", "Goal 过短，可能缺少上下文。", "补充目标对象、范围和期望结果。")
	}
	if looksQuestionOnly(goalTextNorm) && !containsAny(goalTextNorm, actionKeywords) {
		check.ExecutionScore -= 10
		check.addIssue("goal_ambiguous", "warning", "goal", "Goal 更像问题陈述，执行动作不够明确。", "在 Goal 中补充要执行的动作和期望交付。")
	}
}

func applyDoDQualitySignals(check *Check, dodItems []string, measurableCount int) {
	if len(dodItems) == 0 {
		check.ExecutionScore -= 30
		check.VerificationScore -= 80
		check.addIssue("dod_missing", "error", "dod", "缺少 DoD，无法验证完成标准。", "补充可验证的 DoD 条目。")
	}
	if len(dodItems) > 0 && len(dodItems) < 2 {
		check.VerificationScore -= 15
		check.addIssue("dod_too_few_items", "warning", "dod", "DoD 条目较少，可能无法覆盖验收范围。", "增加至少一条验证性条目（例如测试、输出或证据要求）。")
	}
	for _, item := range dodItems {
		if runeCount(item) < 6 {
			check.VerificationScore -= 5
			check.addIssue("dod_item_too_short", "warning", "dod_item", "DoD 条目过短，可验证性不足。", "补充可观察结果或验证方式。")
		}
	}

	if len(dodItems) > 0 && measurableCount == 0 {
		check.VerificationScore -= 50
		check.addIssue("dod_not_measurable", "error", "dod", "DoD 缺少可验证信号（命令、输出、证据或度量）。", "补充 build/test/lint、交付物或 evidenceRefs 要求。")
		check.addMissingConstraint("可验证证据")
	}
	if len(dodItems) > 0 && measurableCount > 0 && measurableCount*2 < len(dodItems) {
		check.VerificationScore -= 20
		check.addIssue("dod_measurability_low", "warning", "dod", "DoD 中可验证条目占比偏低。", "将更多条目改为可执行、可验证的形式。")
	}
}

func applyCoverageConstraintSignals(check *Check, combinedText string) {
	if !containsAny(combinedText, scopeBoundaryKeywords) {
		check.ExecutionScore -= 10
		check.addMissingConstraint("范围边界")
		check.addSuggestion("补充范围边界，说明包含与不包含内容。")
	}
	if !containsAny(combinedText, riskConstraintKeywords) {
		check.VerificationScore -= 10
		check.addMissingConstraint("风险与限制")
		check.addSuggestion("补充风险、限制或已知依赖假设，便于验收判定。")
	}
}
