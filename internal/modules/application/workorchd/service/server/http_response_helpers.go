package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/content"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/workspaceviewcore"
	governancecommon "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/common"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func (m *serverMetrics) render(projection WorkspaceProjection) string {
	body := fmt.Sprintf(
		"# TYPE workorch_http_requests_total counter\n"+
			"workorch_http_requests_total{endpoint=\"healthz\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"readyz\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"metrics\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"workspace_create\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"workspace_delete\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"workspace_list\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"workspace_get\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"workspace_snapshot\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"goal_define\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"goal_list\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"goal_get\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"dod_define\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"dod_list\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"dod_get\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"run_list\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"run_get\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"run_snapshot\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"run_status\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"run_observability\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"artifact_content\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"run_task_progress\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"run_context_bundle\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"run_task_decomposition\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"workspace_execution_activation\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"decision_list\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"decision_get\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"decision_resolve\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"approval_list\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"approval_get\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"approval_approve\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"approval_reject\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"configuration_read\"} %d\n"+
			"workorch_http_requests_total{endpoint=\"configuration_update\"} %d\n"+
			"# TYPE workorch_run_outcomes_total counter\n"+
			"workorch_run_outcomes_total{status=\"succeeded\"} %d\n"+
			"workorch_run_outcomes_total{status=\"failed\"} %d\n"+
			"workorch_run_outcomes_total{status=\"rejected\"} %d\n"+
			"workorch_run_outcomes_total{status=\"canceled\"} %d\n",
		m.healthzRequests.Load(),
		m.readyzRequests.Load(),
		m.metricsRequests.Load(),
		m.workspaceCreateRequests.Load(),
		m.workspaceDeleteRequests.Load(),
		m.workspaceListRequests.Load(),
		m.workspaceGetRequests.Load(),
		m.workspaceSnapshotRequests.Load(),
		m.goalDefineRequests.Load(),
		m.goalListRequests.Load(),
		m.goalGetRequests.Load(),
		m.dodDefineRequests.Load(),
		m.dodListRequests.Load(),
		m.dodGetRequests.Load(),
		m.runListRequests.Load(),
		m.runGetRequests.Load(),
		m.runSnapshotRequests.Load(),
		m.runStatusRequests.Load(),
		m.runObservabilityRequests.Load(),
		m.artifactContentRequests.Load(),
		m.runTaskProgressRequests.Load(),
		m.runContextBundleRequests.Load(),
		m.runTaskDecompositionRequests.Load(),
		m.workspaceActivationRequests.Load(),
		m.decisionListRequests.Load(),
		m.decisionGetRequests.Load(),
		m.decisionResolveRequests.Load(),
		m.approvalListRequests.Load(),
		m.approvalGetRequests.Load(),
		m.approvalApproveRequests.Load(),
		m.approvalRejectRequests.Load(),
		m.configurationReadRequests.Load(),
		m.configurationUpdateRequests.Load(),
		m.runSucceeded.Load(),
		m.runFailed.Load(),
		m.runRejected.Load(),
		m.runCanceled.Load(),
	)
	if m != nil {
		body += m.executionAdmissionMetrics.render()
		body += m.renderRuntimeDriveMetrics()
	}
	return body + renderWorkspaceProjectionMetrics(projection)
}

func (m *serverMetrics) renderRuntimeDriveMetrics() string {
	if m == nil {
		return ""
	}
	var b strings.Builder
	metrics := m.runtimeDriveMetricSnapshot()
	if len(metrics) == 0 {
		return ""
	}
	b.WriteString("# TYPE workorch_runtime_drive_observations_total counter\n")
	for _, metric := range metrics {
		kinds := make([]string, 0, len(metric.Counts))
		for kind := range metric.Counts {
			kinds = append(kinds, kind)
		}
		sort.Strings(kinds)
		for _, kind := range kinds {
			b.WriteString(fmt.Sprintf("workorch_runtime_drive_observations_total{workspace=\"%s\",run=\"%s\",kind=\"%s\"} %d\n",
				prometheusLabelValue(metric.WorkspaceID), prometheusLabelValue(metric.RunID), prometheusLabelValue(kind), metric.Counts[kind]))
		}
	}
	b.WriteString("# TYPE workorch_runtime_drive_last_observation_info gauge\n")
	for _, metric := range metrics {
		b.WriteString(fmt.Sprintf("workorch_runtime_drive_last_observation_info{workspace=\"%s\",run=\"%s\",aggregate_revision=\"%d\",recovery_generation=\"%d\",failure_category=\"%s\",lease_state=\"%s\",source=\"%s\"} 1\n",
			prometheusLabelValue(metric.WorkspaceID), prometheusLabelValue(metric.RunID), metric.AggregateRevision, metric.RecoveryGeneration,
			prometheusLabelValue(metric.FailureCategory), prometheusLabelValue(metric.LeaseState), prometheusLabelValue(metric.Source)))
	}
	return b.String()
}

func renderWorkspaceProjectionMetrics(projection WorkspaceProjection) string {
	var metrics workspaceviewcore.Metrics
	if projection != nil {
		metrics = projection.Metrics()
	}
	var b strings.Builder
	b.WriteString("# TYPE workorch_workspace_projection_rebuild_total counter\n")
	b.WriteString(fmt.Sprintf("workorch_workspace_projection_rebuild_total{scope=\"full\"} %d\n", metrics.FullRebuildTotal))
	for _, item := range metrics.WorkspaceRebuilds {
		b.WriteString(fmt.Sprintf("workorch_workspace_projection_rebuild_total{scope=\"workspace\",workspace=\"%s\"} %d\n", prometheusLabelValue(item.WorkspaceID), item.RebuildTotal))
	}
	b.WriteString("# TYPE workorch_workspace_projection_rebuild_failed_total counter\n")
	b.WriteString(fmt.Sprintf("workorch_workspace_projection_rebuild_failed_total{scope=\"full\"} %d\n", metrics.FullRebuildFailedTotal))
	for _, item := range metrics.WorkspaceRebuilds {
		b.WriteString(fmt.Sprintf("workorch_workspace_projection_rebuild_failed_total{scope=\"workspace\",workspace=\"%s\"} %d\n", prometheusLabelValue(item.WorkspaceID), item.FailedTotal))
	}
	b.WriteString("# TYPE workorch_workspace_projection_rebuild_duration_ms_total counter\n")
	b.WriteString(fmt.Sprintf("workorch_workspace_projection_rebuild_duration_ms_total{scope=\"full\"} %d\n", metrics.FullRebuildDurationMsTotal))
	for _, item := range metrics.WorkspaceRebuilds {
		b.WriteString(fmt.Sprintf("workorch_workspace_projection_rebuild_duration_ms_total{scope=\"workspace\",workspace=\"%s\"} %d\n", prometheusLabelValue(item.WorkspaceID), item.DurationMsTotal))
	}
	b.WriteString("# TYPE workorch_workspace_projection_pending_rebuilds gauge\n")
	b.WriteString(fmt.Sprintf("workorch_workspace_projection_pending_rebuilds %d\n", metrics.PendingWorkspaceRebuilds))
	b.WriteString("# TYPE workorch_workspace_projection_debounced_rebuild_total counter\n")
	b.WriteString(fmt.Sprintf("workorch_workspace_projection_debounced_rebuild_total %d\n", metrics.WorkspaceRebuildDebouncedTotal))
	b.WriteString("# TYPE workorch_workspace_projection_schedule_dropped_total counter\n")
	b.WriteString(fmt.Sprintf("workorch_workspace_projection_schedule_dropped_total %d\n", metrics.ScheduleDroppedTotal))
	b.WriteString("# TYPE workorch_workspace_projection_active_run_heartbeats gauge\n")
	b.WriteString(fmt.Sprintf("workorch_workspace_projection_active_run_heartbeats %d\n", metrics.ActiveRunHeartbeatTotal))
	b.WriteString("# TYPE workorch_workspace_projection_active_run_heartbeat_age_seconds_max gauge\n")
	b.WriteString(fmt.Sprintf("workorch_workspace_projection_active_run_heartbeat_age_seconds_max %d\n", metrics.ActiveRunHeartbeatAgeSecondsMax))
	b.WriteString("# TYPE workorch_workspace_projection_stalled_runs gauge\n")
	b.WriteString(fmt.Sprintf("workorch_workspace_projection_stalled_runs %d\n", metrics.StalledRunTotal))
	b.WriteString("# TYPE workorch_workspace_projection_ineffective_retry_runs gauge\n")
	b.WriteString(fmt.Sprintf("workorch_workspace_projection_ineffective_retry_runs %d\n", metrics.IneffectiveRetryRunTotal))
	b.WriteString("# TYPE workorch_convergence_active_slices gauge\n")
	b.WriteString(fmt.Sprintf("workorch_convergence_active_slices %d\n", metrics.ConvergenceActiveSlices))
	b.WriteString("# TYPE workorch_convergence_open_focuses gauge\n")
	b.WriteString(fmt.Sprintf("workorch_convergence_open_focuses %d\n", metrics.ConvergenceOpenFocuses))
	b.WriteString("# TYPE workorch_convergence_repair_attempts_total counter\n")
	b.WriteString(fmt.Sprintf("workorch_convergence_repair_attempts_total %d\n", metrics.ConvergenceRepairAttemptsTotal))
	b.WriteString("# TYPE workorch_convergence_no_delta_rounds_total counter\n")
	b.WriteString(fmt.Sprintf("workorch_convergence_no_delta_rounds_total %d\n", metrics.ConvergenceNoDeltaRoundsTotal))
	b.WriteString("# TYPE workorch_convergence_budget_escalations_total counter\n")
	b.WriteString(fmt.Sprintf("workorch_convergence_budget_escalations_total %d\n", metrics.ConvergenceBudgetEscalations))
	return b.String()
}

func prometheusLabelValue(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	return value
}

func resourceIDFromPath(path string, prefix string) (string, bool) {
	if !strings.HasPrefix(path, prefix) {
		return "", false
	}
	trimmed := strings.TrimPrefix(path, prefix)
	if trimmed == "" || strings.Contains(trimmed, "/") {
		return "", false
	}
	return trimmed, true
}

func memoryQueryFromValues(values url.Values) workorchprojectioncontract.MemorySearchQuery {
	limit, _ := strconv.Atoi(strings.TrimSpace(values.Get("limit")))
	return workorchprojectioncontract.MemorySearchQuery{
		WorkspaceID: common.WorkspaceID(strings.TrimSpace(values.Get("workspaceId"))),
		Query:       strings.TrimSpace(values.Get("q")),
		Tags:        compactQueryValues(values["tag"]),
		Types:       compactQueryValues(values["type"]),
		Limit:       limit,
	}
}

func memoryRecallTraceQueryFromValues(values url.Values) workorchprojectioncontract.MemoryRecallTraceQuery {
	limit, _ := strconv.Atoi(strings.TrimSpace(values.Get("limit")))
	return workorchprojectioncontract.MemoryRecallTraceQuery{
		WorkspaceID:   common.WorkspaceID(strings.TrimSpace(values.Get("workspaceId"))),
		RunID:         common.RunID(strings.TrimSpace(values.Get("runId"))),
		StepID:        common.StepID(strings.TrimSpace(values.Get("stepId"))),
		Stage:         strings.TrimSpace(values.Get("stage")),
		Source:        strings.TrimSpace(values.Get("source")),
		Status:        strings.TrimSpace(values.Get("status")),
		CursorAfterID: common.MemoryRecallTraceID(strings.TrimSpace(values.Get("cursorAfterId"))),
		Limit:         limit,
	}
}

func compactQueryValues(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	ret := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		ret = append(ret, value)
	}
	return ret
}

func workspaceActionFromPath(path string) (workspaceID string, action string, ok bool) {
	if !strings.HasPrefix(path, "/api/v1/workorch/workspaces/") {
		return "", "", false
	}
	trimmed := strings.TrimPrefix(path, "/api/v1/workorch/workspaces/")
	if trimmed == "" {
		return "", "", false
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) == 1 && parts[0] != "" {
		return parts[0], "", true
	}
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		return parts[0], parts[1], true
	}
	return "", "", false
}

func workspaceResourceIDFromPath(path string, resource string) (workspaceID string, resourceID string, ok bool) {
	if !strings.HasPrefix(path, "/api/v1/workorch/workspaces/") {
		return "", "", false
	}
	trimmed := strings.TrimPrefix(path, "/api/v1/workorch/workspaces/")
	if trimmed == "" {
		return "", "", false
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) == 3 && parts[0] != "" && parts[1] == resource && parts[2] != "" {
		return parts[0], parts[2], true
	}
	return "", "", false
}

func workspaceRunActionFromPath(path string) (workspaceID string, runID string, action string, ok bool) {
	if !strings.HasPrefix(path, "/api/v1/workorch/workspaces/") {
		return "", "", "", false
	}
	trimmed := strings.TrimPrefix(path, "/api/v1/workorch/workspaces/")
	if trimmed == "" {
		return "", "", "", false
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) == 3 && parts[0] != "" && parts[1] == "runs" && parts[2] != "" {
		return parts[0], parts[2], "", true
	}
	if len(parts) == 4 && parts[0] != "" && parts[1] == "runs" && parts[2] != "" && parts[3] != "" {
		return parts[0], parts[2], parts[3], true
	}
	return "", "", "", false
}

func decisionActionFromPath(path string) (ticketID string, action string, ok bool) {
	if !strings.HasPrefix(path, "/api/v1/workorch/decisions/") {
		return "", "", false
	}
	trimmed := strings.TrimPrefix(path, "/api/v1/workorch/decisions/")
	if trimmed == "" {
		return "", "", false
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) == 1 && parts[0] != "" {
		return parts[0], "", true
	}
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		return parts[0], parts[1], true
	}
	return "", "", false
}

func approvalActionFromPath(path string) (approvalID string, action string, ok bool) {
	if !strings.HasPrefix(path, "/api/v1/workorch/approvals/") {
		return "", "", false
	}
	trimmed := strings.TrimPrefix(path, "/api/v1/workorch/approvals/")
	if trimmed == "" {
		return "", "", false
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) == 1 && parts[0] != "" {
		return parts[0], "", true
	}
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		return parts[0], parts[1], true
	}
	return "", "", false
}

func mcpServerActionFromPath(path string) (serverID string, action string, ok bool) {
	if !strings.HasPrefix(path, "/api/v1/workorch/mcp/servers/") {
		return "", "", false
	}
	trimmed := strings.TrimPrefix(path, "/api/v1/workorch/mcp/servers/")
	if trimmed == "" {
		return "", "", false
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) == 1 && parts[0] != "" {
		return parts[0], "", true
	}
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		return parts[0], parts[1], true
	}
	return "", "", false
}

func durationFromValues(values map[string]string, name string, fallback time.Duration) (time.Duration, error) {
	return durationFromValue(name, values[name], fallback)
}

func durationFromValue(name string, value string, fallback time.Duration) (time.Duration, error) {
	if value == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("invalid duration for %s: %w", name, err)
	}
	return duration, nil
}

func firstNonEmpty(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func writeMethodNotAllowed(w http.ResponseWriter) {
	writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "method not allowed"})
}

func writeBusinessError(w http.ResponseWriter, err error) {
	var actionConflict *governancecommon.ResolutionActionConflictError
	var creationFailure *workorchdefinitioncontract.DefinitionAuthoringCreationError
	var creationRejected *workorchdefinitioncontract.DefinitionAuthoringCreationRejectedBeforeDispatchError
	var sourceConflict *runtimecontract.RuntimeSourceObligationConflictError
	switch {
	case errors.As(err, &creationFailure):
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{
			Error: creationFailure.Error(), Code: "workspace_creation_incomplete", CreationRecovery: &creationFailure.Recovery,
			Remediation: "保留原 requestId 和创建内容；先查询服务端状态，再以同一请求恢复，勿新建重复容器",
		})
	case errors.As(err, &creationRejected):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: creationRejected.Error(), Code: "workspace_creation_rejected_before_dispatch"})
	case errors.As(err, &actionConflict):
		writeJSON(w, http.StatusConflict, errorResponse{
			Error:                   actionConflict.Error(),
			Code:                    "runtime_decision_action_unsupported",
			TicketID:                string(actionConflict.TicketID),
			RequestedResolutionType: actionConflict.RequestedType,
			AllowedActions:          append([]string(nil), actionConflict.AllowedActions...),
			Remediation:             actionConflict.Remediation,
		})
	case errors.As(err, &sourceConflict):
		writeJSON(w, http.StatusConflict, errorResponse{
			Error: err.Error(), Code: runtimecontract.RuntimeSourceObligationConflictCode, Stage: sourceConflict.Stage,
		})
	case errors.Is(err, common.ErrInvalidArgument):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
	case errors.Is(err, common.ErrBlocked):
		writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
	case errors.Is(err, common.ErrConflict):
		writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
	case errors.Is(err, common.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: err.Error()})
	default:
		// An unclassified owner/transport failure may contain provider payloads,
		// endpoint details or credentials. Keep the concrete cause in the
		// application call chain, but never serialize it through HTTP.
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal server error"})
	}
}

func writeArtifactContent(w http.ResponseWriter, item content.ArtifactContent) {
	contentType := strings.TrimSpace(item.ContentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	fileName := strings.TrimSpace(item.FileName)
	if fileName == "" {
		fileName = "artifact"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fileName}))
	w.Header().Set("X-Workorch-Artifact-URI", item.URI)
	if item.ContentSHA256 != "" {
		w.Header().Set("X-Workorch-Content-SHA256", item.ContentSHA256)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(item.Content)
}

func writeRuntimeRawContent(w http.ResponseWriter, item content.RuntimeRawContent) {
	contentType := strings.TrimSpace(item.ContentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	fileName := strings.TrimSpace(item.FileName)
	if fileName == "" {
		fileName = "payload"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fileName}))
	w.Header().Set("X-Workorch-Raw-Ref", item.Ref)
	if item.ContentSHA256 != "" {
		w.Header().Set("X-Workorch-Content-SHA256", item.ContentSHA256)
	}
	if identity := item.OutputIdentity; identity != nil {
		w.Header().Set("X-Workorch-Output-Bytes", fmt.Sprint(identity.Bytes))
		w.Header().Set("X-Workorch-Output-SHA256", identity.SHA256)
		w.Header().Set("X-Workorch-Output-Saved-Bytes", fmt.Sprint(identity.SavedBytes))
		w.Header().Set("X-Workorch-Output-Complete", fmt.Sprint(identity.Complete))
		if identity.OmittedReason != "" {
			w.Header().Set("X-Workorch-Output-Omitted-Reason", identity.OmittedReason)
		}
		if identity.Storage != nil && identity.Storage.OmittedReason != "" {
			w.Header().Set("X-Workorch-Output-Storage-Omitted-Reason", identity.Storage.OmittedReason)
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(item.Content)
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("%w: invalid request body: %v", common.ErrInvalidArgument, err)
	}
	return nil
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	if r.Body == nil || r.ContentLength == 0 {
		return nil
	}
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("%w: invalid request body: %v", common.ErrInvalidArgument, err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(payload)
}
