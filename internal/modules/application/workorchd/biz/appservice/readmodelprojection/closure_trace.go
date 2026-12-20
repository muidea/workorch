package readmodelprojection

import (
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/readmodelcore"
	gitcommon "github.com/muidea/workorch/internal/modules/blocks/git/pkg/common"
	webcommon "github.com/muidea/workorch/internal/modules/blocks/web/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

// source: closure_trace.go

func mapClosureTraces(_ readmodelcore.RunSnapshotState) []workorchprojectioncontract.ClosureTrace {
	return make([]workorchprojectioncontract.ClosureTrace, 0)
}

// source: git_operation_trace.go

func mapGitOperationTraces(steps []workorchprojectioncontract.StepView) []workorchprojectioncontract.GitOperationTrace {
	if len(steps) == 0 {
		return nil
	}
	ret := make([]workorchprojectioncontract.GitOperationTrace, 0)
	for _, step := range steps {
		if step.Kind != gitcommon.StepKindRead && step.Kind != gitcommon.StepKindWrite {
			continue
		}
		if len(step.Output) == 0 {
			continue
		}
		ret = append(ret, projectGitOperationTrace(step))
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}

// source: web_source_trace.go

func mapWebSourceTraces(steps []workorchprojectioncontract.StepView) []workorchprojectioncontract.WebSourceTrace {
	if len(steps) == 0 {
		return nil
	}
	ret := make([]workorchprojectioncontract.WebSourceTrace, 0)
	for _, step := range steps {
		if step.Output == nil {
			continue
		}
		switch step.Kind {
		case webcommon.StepKindSearch:
			trace := webSearchTrace(step)
			if len(trace.Sources) > 0 || trace.Query != "" {
				ret = append(ret, trace)
			}
		case webcommon.StepKindFetch:
			trace := webFetchTrace(step)
			if len(trace.FetchedSources) > 0 || trace.ApprovalID != "" {
				ret = append(ret, trace)
			}
		}
	}
	if len(ret) == 0 {
		return nil
	}
	return ret
}
