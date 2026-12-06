package catalog

import (
	"context"

	modulecommon "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/common"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type readView struct {
	biz *Biz
}

func (m *Biz) ReadView() workorchprojectioncontract.CatalogReadView {
	return readView{biz: m}
}

func (r readView) GetSoul(ctx context.Context, soulID common.SoulID) (workorchprojectioncontract.SoulRecord, error) {
	if r.biz == nil || ctx == nil || soulID == "" {
		return workorchprojectioncontract.SoulRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.SoulRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.SoulRecord{}, err
	}
	defer leave()
	if r.biz.soulSvc == nil {
		return workorchprojectioncontract.SoulRecord{}, common.ErrInvalidArgument
	}
	item, err := r.biz.soulSvc.getSoul(ctx, soulID)
	if err != nil {
		return workorchprojectioncontract.SoulRecord{}, err
	}
	return soulRecordFromModel(item), nil
}

func (r readView) ListSouls(ctx context.Context) ([]workorchprojectioncontract.SoulRecord, error) {
	if r.biz == nil || ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.soulSvc == nil {
		return nil, common.ErrInvalidArgument
	}
	ret := make([]workorchprojectioncontract.SoulRecord, 0)
	var cursor common.SoulID
	seen := make(map[common.SoulID]struct{})
	for {
		items, nextCursor, err := r.biz.soulSvc.listSouls(ctx, cursor, modulecommon.SoulListMaxLimit)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			ret = append(ret, soulRecordFromModel(item))
		}
		if nextCursor == "" {
			return ret, nil
		}
		if _, duplicate := seen[nextCursor]; duplicate || nextCursor <= cursor {
			return nil, common.ErrConflict
		}
		seen[nextCursor] = struct{}{}
		cursor = nextCursor
	}
}

func (r readView) GetSkill(ctx context.Context, skillID common.SkillID) (workorchprojectioncontract.SkillRecord, error) {
	if r.biz == nil || ctx == nil || skillID == "" {
		return workorchprojectioncontract.SkillRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.SkillRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.SkillRecord{}, err
	}
	defer leave()
	if r.biz.skillSvc == nil {
		return workorchprojectioncontract.SkillRecord{}, common.ErrInvalidArgument
	}
	item, err := r.biz.skillSvc.getSkill(ctx, skillID)
	if err != nil {
		return workorchprojectioncontract.SkillRecord{}, err
	}
	return skillRecordFromModel(item), nil
}

func (r readView) ListSkills(ctx context.Context) ([]workorchprojectioncontract.SkillRecord, error) {
	if r.biz == nil || ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.skillSvc == nil {
		return nil, common.ErrInvalidArgument
	}
	ret := make([]workorchprojectioncontract.SkillRecord, 0)
	var cursor common.SkillID
	seen := make(map[common.SkillID]struct{})
	for {
		items, nextCursor, err := r.biz.skillSvc.listSkills(ctx, cursor, modulecommon.SkillListMaxLimit)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			ret = append(ret, skillRecordFromModel(item))
		}
		if nextCursor == "" {
			return ret, nil
		}
		if _, duplicate := seen[nextCursor]; duplicate || nextCursor <= cursor {
			return nil, common.ErrConflict
		}
		seen[nextCursor] = struct{}{}
		cursor = nextCursor
	}
}

func (r readView) GetMCPServer(ctx context.Context, serverID common.MCPServerID) (workorchprojectioncontract.MCPServerRecord, error) {
	if r.biz == nil || ctx == nil || serverID == "" {
		return workorchprojectioncontract.MCPServerRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.MCPServerRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.MCPServerRecord{}, err
	}
	defer leave()
	if r.biz.mcpSvc == nil {
		return workorchprojectioncontract.MCPServerRecord{}, common.ErrInvalidArgument
	}
	item, _, err := r.biz.mcpSvc.getServer(ctx, serverID)
	if err != nil {
		return workorchprojectioncontract.MCPServerRecord{}, err
	}
	return mcpServerRecordFromModel(item), nil
}

func (r readView) ListMCPServers(ctx context.Context) ([]workorchprojectioncontract.MCPServerRecord, error) {
	if r.biz == nil || ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.mcpSvc == nil {
		return nil, common.ErrInvalidArgument
	}
	ret := make([]workorchprojectioncontract.MCPServerRecord, 0)
	var cursor common.MCPServerID
	var revision string
	seen := make(map[common.MCPServerID]struct{})
	maxPages := (modulecommon.MaxRegistryServers+modulecommon.MaxListLimit-1)/modulecommon.MaxListLimit + 1
	for page := 0; page < maxPages; page++ {
		items, nextCursor, nextRevision, err := r.biz.mcpSvc.listServers(ctx, cursor, modulecommon.MaxListLimit)
		if err != nil {
			return nil, err
		}
		if revision != "" && nextRevision != revision {
			return nil, common.ErrConflict
		}
		revision = nextRevision
		for _, item := range items {
			ret = append(ret, mcpServerRecordFromModel(item))
		}
		if len(ret) > modulecommon.MaxRegistryServers {
			return nil, common.ErrConflict
		}
		if nextCursor == "" {
			return ret, nil
		}
		if _, duplicate := seen[nextCursor]; duplicate || nextCursor <= cursor {
			return nil, common.ErrConflict
		}
		seen[nextCursor] = struct{}{}
		cursor = nextCursor
	}
	return nil, common.ErrConflict
}

func (r readView) GetMCPCapability(ctx context.Context, capabilityID common.MCPCapabilityID) (workorchprojectioncontract.MCPCapabilityRecord, error) {
	if r.biz == nil || ctx == nil || capabilityID == "" {
		return workorchprojectioncontract.MCPCapabilityRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.MCPCapabilityRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.MCPCapabilityRecord{}, err
	}
	defer leave()
	if r.biz.mcpSvc == nil {
		return workorchprojectioncontract.MCPCapabilityRecord{}, common.ErrInvalidArgument
	}
	item, _, err := r.biz.mcpSvc.getCapability(ctx, capabilityID)
	if err != nil {
		return workorchprojectioncontract.MCPCapabilityRecord{}, err
	}
	return mcpCapabilityRecordFromModel(item), nil
}

func (r readView) ListMCPCapabilities(ctx context.Context) ([]workorchprojectioncontract.MCPCapabilityRecord, error) {
	if r.biz == nil || ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.mcpSvc == nil {
		return nil, common.ErrInvalidArgument
	}
	ret := make([]workorchprojectioncontract.MCPCapabilityRecord, 0)
	var cursor common.MCPCapabilityID
	var revision string
	seen := make(map[common.MCPCapabilityID]struct{})
	maxPages := (modulecommon.MaxRegistryCapabilities+modulecommon.MaxListLimit-1)/modulecommon.MaxListLimit + 1
	for page := 0; page < maxPages; page++ {
		items, nextCursor, nextRevision, err := r.biz.mcpSvc.listCapabilities(ctx, catalogevents.CapabilityQuery{}, cursor, modulecommon.MaxListLimit)
		if err != nil {
			return nil, err
		}
		if revision != "" && nextRevision != revision {
			return nil, common.ErrConflict
		}
		revision = nextRevision
		for _, item := range items {
			ret = append(ret, mcpCapabilityRecordFromModel(item))
		}
		if len(ret) > modulecommon.MaxRegistryCapabilities {
			return nil, common.ErrConflict
		}
		if nextCursor == "" {
			return ret, nil
		}
		if _, duplicate := seen[nextCursor]; duplicate || nextCursor <= cursor {
			return nil, common.ErrConflict
		}
		seen[nextCursor] = struct{}{}
		cursor = nextCursor
	}
	return nil, common.ErrConflict
}

func (r readView) ReadMCPSelectionSnapshot(ctx context.Context, serverIDs []string, capabilityIDs []string) (workorchprojectioncontract.MCPSelectionSnapshot, error) {
	if r.biz == nil || ctx == nil {
		return workorchprojectioncontract.MCPSelectionSnapshot{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.MCPSelectionSnapshot{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.MCPSelectionSnapshot{}, err
	}
	defer leave()
	if r.biz.mcpSvc == nil {
		return workorchprojectioncontract.MCPSelectionSnapshot{}, common.ErrInvalidArgument
	}
	srvIDs := make([]common.MCPServerID, 0, len(serverIDs))
	for _, id := range serverIDs {
		srvIDs = append(srvIDs, common.MCPServerID(id))
	}
	capIDs := make([]common.MCPCapabilityID, 0, len(capabilityIDs))
	for _, id := range capabilityIDs {
		capIDs = append(capIDs, common.MCPCapabilityID(id))
	}
	snapshot, revision, err := r.biz.mcpSvc.selectionSnapshot(ctx, srvIDs, capIDs)
	if err != nil {
		return workorchprojectioncontract.MCPSelectionSnapshot{}, err
	}
	servers := make([]workorchprojectioncontract.MCPServerRecord, 0, len(snapshot.Servers))
	for _, server := range snapshot.Servers {
		servers = append(servers, mcpServerRecordFromModel(server))
	}
	capabilities := make([]workorchprojectioncontract.MCPCapabilityRecord, 0, len(snapshot.Capabilities))
	for _, capability := range snapshot.Capabilities {
		capabilities = append(capabilities, mcpCapabilityRecordFromModel(capability))
	}
	return (workorchprojectioncontract.MCPSelectionSnapshot{
		Servers:      servers,
		Capabilities: capabilities,
		SnapshotHash: revision,
	}).Clone(), nil
}

func (r readView) GetMemory(ctx context.Context, workspaceID common.WorkspaceID, memoryID common.MemoryID) (workorchprojectioncontract.MemoryItemRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" || memoryID == "" {
		return workorchprojectioncontract.MemoryItemRecord{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.MemoryItemRecord{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.MemoryItemRecord{}, err
	}
	defer leave()
	if r.biz.memorySvc == nil {
		return workorchprojectioncontract.MemoryItemRecord{}, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return workorchprojectioncontract.MemoryItemRecord{}, err
	}
	unlock := r.biz.lockWorkspaceMutation(workspaceID)
	defer unlock()
	item, err := r.biz.memorySvc.getMemoryItemScoped(commandCtx, workspaceID, memoryID)
	if err != nil {
		return workorchprojectioncontract.MemoryItemRecord{}, err
	}
	return memoryItemRecordFromModel(item), nil
}

func (r readView) ListMemoriesByWorkspace(ctx context.Context, workspaceID common.WorkspaceID) ([]workorchprojectioncontract.MemoryItemRecord, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.memorySvc == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockWorkspaceMutation(workspaceID)
	defer unlock()
	ret := make([]workorchprojectioncontract.MemoryItemRecord, 0)
	var cursor common.MemoryID
	seen := make(map[common.MemoryID]struct{})
	for {
		items, nextCursor, err := r.biz.memorySvc.listMemoryByWorkspace(commandCtx, workspaceID, cursor, modulecommon.MemoryListMaxLimit)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			ret = append(ret, memoryItemRecordFromModel(item))
		}
		if nextCursor == "" {
			return ret, nil
		}
		if _, duplicate := seen[nextCursor]; duplicate || nextCursor <= cursor {
			return nil, common.ErrConflict
		}
		seen[nextCursor] = struct{}{}
		cursor = nextCursor
	}
}

func (r readView) ListMemoriesPageByWorkspace(ctx context.Context, workspaceID common.WorkspaceID, cursorAfterID common.MemoryID, limit int) (workorchprojectioncontract.MemoryListPage, error) {
	if r.biz == nil || ctx == nil || workspaceID == "" {
		return workorchprojectioncontract.MemoryListPage{}, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return workorchprojectioncontract.MemoryListPage{}, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return workorchprojectioncontract.MemoryListPage{}, err
	}
	defer leave()
	if r.biz.memorySvc == nil {
		return workorchprojectioncontract.MemoryListPage{}, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return workorchprojectioncontract.MemoryListPage{}, err
	}
	unlock := r.biz.lockWorkspaceMutation(workspaceID)
	defer unlock()
	items, nextCursor, err := r.biz.memorySvc.listMemoryByWorkspace(commandCtx, workspaceID, cursorAfterID, limit)
	if err != nil {
		return workorchprojectioncontract.MemoryListPage{}, err
	}
	records := make([]workorchprojectioncontract.MemoryItemRecord, 0, len(items))
	for _, item := range items {
		records = append(records, memoryItemRecordFromModel(item))
	}
	return workorchprojectioncontract.MemoryListPage{Items: records, NextCursor: nextCursor}.Clone(), nil
}

func (r readView) SearchMemories(ctx context.Context, query workorchprojectioncontract.MemorySearchQuery) ([]workorchprojectioncontract.MemoryItemRecord, error) {
	if r.biz == nil || ctx == nil || query.WorkspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.memorySvc == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, query.WorkspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockWorkspaceMutation(query.WorkspaceID)
	defer unlock()
	items, err := r.biz.memorySvc.searchMemory(commandCtx, query)
	if err != nil {
		return nil, err
	}
	ret := make([]workorchprojectioncontract.MemoryItemRecord, 0, len(items))
	for _, item := range items {
		ret = append(ret, memoryItemRecordFromModel(item))
	}
	return ret, nil
}

func (r readView) ListMemoryRecallTraces(ctx context.Context, query workorchprojectioncontract.MemoryRecallTraceQuery) ([]workorchprojectioncontract.MemoryRecallTraceRecord, error) {
	if r.biz == nil || ctx == nil || query.WorkspaceID == "" {
		return nil, common.ErrInvalidArgument
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leave, err := r.biz.enterOwner(true)
	if err != nil {
		return nil, err
	}
	defer leave()
	if r.biz.memorySvc == nil {
		return nil, common.ErrInvalidArgument
	}
	commandCtx, err := common.BindRuntimeWorkspaceContext(ctx, query.WorkspaceID)
	if err != nil {
		return nil, err
	}
	unlock := r.biz.lockWorkspaceMutation(query.WorkspaceID)
	defer unlock()
	items, _, err := r.biz.memorySvc.listMemoryRecallTraces(commandCtx, query)
	if err != nil {
		return nil, err
	}
	ret := make([]workorchprojectioncontract.MemoryRecallTraceRecord, 0, len(items))
	for _, item := range items {
		ret = append(ret, memoryRecallTraceRecordFromModel(item))
	}
	return ret, nil
}

func soulRecordFromModel(item *catalogmodel.Soul) workorchprojectioncontract.SoulRecord {
	if item == nil {
		return workorchprojectioncontract.SoulRecord{}
	}
	return (workorchprojectioncontract.SoulRecord{
		ID:                          item.ID,
		Revision:                    item.Revision,
		ContentHash:                 item.ContentHash,
		SourceProvenance:            item.SourceProvenance,
		Name:                        item.Name,
		Description:                 item.Description,
		BusinessDomains:             append([]string(nil), item.BusinessDomains...),
		SoulMD:                      item.SoulMD,
		AllowedSkillRefs:            append([]string(nil), item.AllowedSkillRefs...),
		AllowedMCPServerRefs:        append([]string(nil), item.AllowedMCPServerRefs...),
		AllowedCapabilityRefs:       append([]string(nil), item.AllowedCapabilityRefs...),
		AllowedCapabilityCategories: append([]string(nil), item.AllowedCapabilityCategories...),
		AllowedToolKinds:            append([]string(nil), item.AllowedToolKinds...),
	}).Clone()
}

func skillRecordFromModel(item *catalogmodel.Skill) workorchprojectioncontract.SkillRecord {
	if item == nil {
		return workorchprojectioncontract.SkillRecord{}
	}
	return (workorchprojectioncontract.SkillRecord{
		ID:                     item.ID,
		Name:                   item.Name,
		Version:                item.Version,
		Description:            item.Description,
		TriggerRules:           append([]string(nil), item.TriggerRules...),
		Instruction:            item.Instruction,
		ReferenceRefs:          append([]string(nil), item.ReferenceRefs...),
		RequiredToolKinds:      append([]string(nil), item.RequiredToolKinds...),
		RequiredMCPServerRefs:  append([]string(nil), item.RequiredMCPServerRefs...),
		RequiredCapabilityRefs: append([]string(nil), item.RequiredCapabilityRefs...),
		Constraints:            append([]string(nil), item.Constraints...),
		Provenance:             item.Provenance,
	}).Clone()
}

func mcpServerRecordFromModel(item *catalogmodel.Server) workorchprojectioncontract.MCPServerRecord {
	if item == nil {
		return workorchprojectioncontract.MCPServerRecord{}
	}
	var env map[string]string
	if len(item.Env) > 0 {
		env = make(map[string]string, len(item.Env))
		for key, val := range item.Env {
			env[key] = val
		}
	}
	return (workorchprojectioncontract.MCPServerRecord{
		ID:                    item.ID,
		Name:                  item.Name,
		Transport:             item.Transport,
		Endpoint:              item.Endpoint,
		Command:               item.Command,
		Args:                  append([]string(nil), item.Args...),
		Env:                   env,
		Enabled:               item.Enabled,
		AllowedTools:          append([]string(nil), item.AllowedTools...),
		AllowedResources:      append([]string(nil), item.AllowedResources...),
		AllowedPrompts:        append([]string(nil), item.AllowedPrompts...),
		DefaultApprovalPolicy: item.DefaultApprovalPolicy,
		SessionPolicy:         item.SessionPolicy,
		TimeoutMillis:         item.TimeoutMillis,
	}).Clone()
}

func mcpCapabilityRecordFromModel(item *catalogmodel.Capability) workorchprojectioncontract.MCPCapabilityRecord {
	if item == nil {
		return workorchprojectioncontract.MCPCapabilityRecord{}
	}
	return (workorchprojectioncontract.MCPCapabilityRecord{
		ID:                           item.ID,
		ServerID:                     item.ServerID,
		Kind:                         item.Kind,
		Name:                         item.Name,
		DisplayName:                  item.DisplayName,
		Description:                  item.Description,
		Category:                     item.Category,
		Tags:                         append([]string(nil), item.Tags...),
		UsageHint:                    item.UsageHint,
		InputSummary:                 item.InputSummary,
		OutputSummary:                item.OutputSummary,
		StageHints:                   append([]string(nil), item.StageHints...),
		RiskLevel:                    item.RiskLevel,
		EffectScope:                  item.EffectScope,
		IdempotencyClass:             item.IdempotencyClass,
		ValidationProofApplicability: item.ValidationProofApplicability,
		Schema:                       item.Schema.Clone(),
		URI:                          item.URI,
		Enabled:                      item.Enabled,
		ApprovalPolicy:               item.ApprovalPolicy,
		Source:                       item.Source,
		SourceRef:                    item.SourceRef,
		Revision:                     item.Revision,
	}).Clone()
}

func memoryItemRecordFromModel(item *catalogmodel.MemoryItem) workorchprojectioncontract.MemoryItemRecord {
	if item == nil {
		return workorchprojectioncontract.MemoryItemRecord{}
	}
	return (workorchprojectioncontract.MemoryItemRecord{
		ID:                  item.ID,
		WorkspaceID:         item.WorkspaceID,
		RunID:               item.RunID,
		SourceType:          item.SourceType,
		SourceRef:           item.SourceRef,
		MemoryType:          item.MemoryType,
		Content:             item.Content,
		Summary:             item.Summary,
		Tags:                append([]string(nil), item.Tags...),
		Importance:          item.Importance,
		Confidence:          item.Confidence,
		Visibility:          item.Visibility,
		EmbeddingProviderID: item.EmbeddingProviderID,
		EmbeddingModel:      item.EmbeddingModel,
		EmbeddingText:       item.EmbeddingText,
		Vector:              append([]float64(nil), item.Vector...),
		VectorScore:         item.VectorScore,
	}).Clone()
}

func memoryRecallTraceRecordFromModel(item *catalogmodel.MemoryRecallTrace) workorchprojectioncontract.MemoryRecallTraceRecord {
	if item == nil {
		return workorchprojectioncontract.MemoryRecallTraceRecord{}
	}
	var typeQuota map[string]int
	if len(item.TypeQuota) > 0 {
		typeQuota = make(map[string]int, len(item.TypeQuota))
		for key, val := range item.TypeQuota {
			typeQuota[key] = val
		}
	}
	return (workorchprojectioncontract.MemoryRecallTraceRecord{
		ID:                     item.ID,
		WorkspaceID:            item.WorkspaceID,
		RunID:                  item.RunID,
		StepID:                 item.StepID,
		GraphNodeID:            item.GraphNodeID,
		Stage:                  item.Stage,
		Source:                 item.Source,
		Policy:                 item.Policy,
		Status:                 item.Status,
		ProviderID:             item.ProviderID,
		ModelID:                item.ModelID,
		Operation:              item.Operation,
		QueryTextPreview:       item.QueryTextPreview,
		QueryTextSha256:        item.QueryTextSha256,
		MinScore:               item.MinScore,
		Limit:                  item.Limit,
		EmbeddingModel:         item.EmbeddingModel,
		VectorDimension:        item.VectorDimension,
		RefreshSource:          item.RefreshSource,
		SelectionPolicyVersion: item.SelectionPolicyVersion,
		CandidateMemoryIDs:     item.CandidateMemoryIDs,
		SelectedMemoryIDs:      item.SelectedMemoryIDs,
		ExcludedMemoryIDs:      item.ExcludedMemoryIDs,
		TypeQuota:              typeQuota,
		SelectionScores:        item.SelectionScores,
		RetrievedMemoryIDs:     item.RetrievedMemoryIDs,
		RetrievedMemoryHits:    item.RetrievedMemoryHits,
		ContextBudget:          item.ContextBudget,
		SemanticRecall:         item.SemanticRecall,
		FallbackFrom:           item.FallbackFrom,
		Reason:                 item.Reason,
		OccurredAt:             item.OccurredAt,
		EvidenceRef:            item.EvidenceRef,
	}).Clone()
}
