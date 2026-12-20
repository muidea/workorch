package contextregistrycore

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/skillhubpreparation"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
)

// source: skillhub_catalog.go

func ListSkillHubSkillsForQuery(ctx context.Context, catalog SkillHubSkillCatalog, query SkillQuery) []workorchdefinitioncontract.Skill {
	if catalog == nil {
		return nil
	}
	ret, err := catalog.ListGlobalSkills(ctx)
	if err != nil {
		ret = nil
	}
	workspaceID := strings.TrimSpace(query.WorkspaceID)
	if workspaceID == "" {
		return ret
	}
	workspaceSkills, err := catalog.ListWorkspaceSkills(ctx, workspaceID)
	if err != nil {
		return ret
	}
	return append(ret, workspaceSkills...)
}

func ReadSkillHubSkill(ctx context.Context, catalog SkillHubSkillCatalog, skillID string, query SkillQuery) (workorchdefinitioncontract.Skill, error) {
	if catalog == nil {
		return workorchdefinitioncontract.Skill{}, common.ErrNotFound
	}
	scope, refWorkspaceID, sourceSkillID, isSkillHubRef := ParseSkillHubSkillRef(skillID)
	if isSkillHubRef {
		switch scope {
		case SkillScopeGlobal:
			items, err := catalog.ListGlobalSkills(ctx)
			if err != nil {
				return workorchdefinitioncontract.Skill{}, err
			}
			return FindSkillByRef(items, skillID, sourceSkillID)
		case SkillScopeWorkspace:
			workspaceID := FirstNonEmpty(refWorkspaceID, query.WorkspaceID)
			if strings.TrimSpace(workspaceID) == "" {
				return workorchdefinitioncontract.Skill{}, common.ErrInvalidArgument
			}
			items, err := catalog.ListWorkspaceSkills(ctx, workspaceID)
			if err != nil {
				return workorchdefinitioncontract.Skill{}, err
			}
			return FindSkillByRef(items, skillID, sourceSkillID)
		}
		return workorchdefinitioncontract.Skill{}, common.ErrNotFound
	}

	if strings.TrimSpace(query.WorkspaceID) != "" {
		items, err := catalog.ListWorkspaceSkills(ctx, query.WorkspaceID)
		if err == nil {
			if item, err := FindSkillByRef(items, skillID, skillID); err == nil {
				return item, nil
			}
		}
	}
	items, err := catalog.ListGlobalSkills(ctx)
	if err == nil {
		if item, err := FindSkillByRef(items, skillID, skillID); err == nil {
			return item, nil
		}
	}
	return workorchdefinitioncontract.Skill{}, common.ErrNotFound
}

// source: skillhub_frontmatter.go

func ParseSkillHubFrontMatter(content string) map[string]string {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil
	}
	ret := map[string]string{}
	var currentKey string
	for _, line := range lines[1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" {
			break
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") && currentKey != "" {
			value := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
			if value != "" {
				if ret[currentKey] != "" {
					ret[currentKey] += ","
				}
				ret[currentKey] += TrimSkillHubScalar(value)
			}
			continue
		}
		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		currentKey = key
		ret[key] = TrimSkillHubScalar(value)
	}
	return ret
}

func FrontMatterStringList(values ...string) []string {
	ret := make([]string, 0)
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
			value = strings.TrimPrefix(strings.TrimSuffix(value, "]"), "[")
		}
		for _, part := range strings.Split(value, ",") {
			part = TrimSkillHubScalar(part)
			if part == "" {
				continue
			}
			if _, ok := seen[part]; ok {
				continue
			}
			seen[part] = struct{}{}
			ret = append(ret, part)
		}
	}
	return ret
}

func TrimSkillHubScalar(value string) string {
	value = strings.TrimSpace(value)
	value = strings.Trim(value, `"'`)
	return strings.TrimSpace(value)
}

// source: skillhub_instruction.go

func ReadSkillHubInstructionAndMetadata(item SkillHubStatusItem) (string, map[string]string) {
	for _, candidate := range []string{item.TargetPath, item.LocalPath, item.SourcePath, item.RepoPath} {
		path := SkillHubInstructionPath(candidate)
		if path == "" {
			continue
		}
		data, err := os.ReadFile(path)
		if err == nil {
			instruction := string(data)
			return instruction, ParseSkillHubFrontMatter(instruction)
		}
	}
	return "", nil
}

func SkillHubInstructionPath(candidate string) string {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return ""
	}
	if filepath.Base(candidate) == "SKILL.md" {
		return candidate
	}
	return filepath.Join(candidate, "SKILL.md")
}

// source: skillhub_mapping.go

func MapSkillHubStatusItem(item SkillHubStatusItem, scope string, workspaceID string, status SkillHubStatus, instruction string, metadata map[string]string) workorchdefinitioncontract.Skill {
	sourceSkillID := strings.TrimSpace(item.SkillID)
	if sourceSkillID == "" {
		return workorchdefinitioncontract.Skill{}
	}
	ret := workorchdefinitioncontract.Skill{
		ID:           SkillHubSkillRef(scope, workspaceID, sourceSkillID),
		Name:         FirstNonEmpty(metadata["name"], sourceSkillID),
		Version:      FirstNonEmpty(item.Version, item.LocalVersion, item.RepoVersion, metadata["version"]),
		Description:  FirstNonEmpty(metadata["description"], strings.TrimSpace(item.Message)),
		TriggerRules: FrontMatterStringList(metadata["triggerRules"], metadata["trigger_rules"], metadata["triggers"]),
		Instruction:  instruction,
		RequiredToolKinds: FrontMatterStringList(
			metadata["requiredToolKinds"],
			metadata["required_tool_kinds"],
			metadata["requiredTools"],
			metadata["required_tools"],
		),
		RequiredMCPServerRefs: FrontMatterStringList(
			metadata["requiredMCPServerRefs"],
			metadata["required_mcp_server_refs"],
			metadata["requiredMcpServers"],
			metadata["required_mcp_servers"],
		),
		Constraints:      FrontMatterStringList(metadata["constraints"]),
		Source:           SkillSourceSkillHub,
		Scope:            scope,
		WorkspaceID:      strings.TrimSpace(workspaceID),
		Status:           item.Status,
		SourceRepository: item.SourceRepository,
		SourcePath:       item.SourcePath,
		TargetPath:       item.TargetPath,
		LocalPath:        item.LocalPath,
		RepoPath:         item.RepoPath,
		GlobalPath:       status.GlobalPath,
		ProjectPath:      status.ProjectPath,
		SourceHash:       item.SourceHash,
		AppliedHash:      item.AppliedHash,
		ActualHash:       item.ActualHash,
		Agent:            item.Agent,
		ManagedBy:        SkillManagedBySkillHub,
		SourceSkillID:    sourceSkillID,
	}
	ret.ContentHash = workorchgovernancecontract.StableContentHash(skillContent(ret))
	return ret
}

func skillContent(item workorchdefinitioncontract.Skill) workorchgovernancecontract.Content {
	return workorchgovernancecontract.Content{
		ID: item.ID, Name: item.Name, Version: item.Version, Description: item.Description,
		TriggerRules: append([]string(nil), item.TriggerRules...), Instruction: item.Instruction,
		ReferenceRefs: append([]string(nil), item.ReferenceRefs...), RequiredToolKinds: append([]string(nil), item.RequiredToolKinds...),
		RequiredMCPServerRefs: append([]string(nil), item.RequiredMCPServerRefs...), RequiredCapabilityRefs: append([]string(nil), item.RequiredCapabilityRefs...),
		Constraints: append([]string(nil), item.Constraints...),
	}
}

func MapSkillHubStatusItemWithLocalInstruction(item SkillHubStatusItem, scope string, workspaceID string, status SkillHubStatus) workorchdefinitioncontract.Skill {
	instruction, metadata := ReadSkillHubInstructionAndMetadata(item)
	return MapSkillHubStatusItem(item, scope, workspaceID, status, instruction, metadata)
}

// source: skillhub_preparation_mapping.go

// MapPreparationSkillHubItem only projects already observed bytes. Status,
// directory hashes and a successful projection do not confer currentness.
func MapPreparationSkillHubItem(item SkillHubStatusItem, scope, workspaceID string, status SkillHubStatus, instruction []byte, metadata skillhubpreparation.SkillHubPreparationMetadata) workorchdefinitioncontract.Skill {
	value := workorchdefinitioncontract.Skill{
		ID: SkillHubSkillRef(scope, workspaceID, item.SkillID), Name: FirstNonEmpty(metadata.Name, item.SkillID),
		// Prefer metadata from the actual installed bytes. Repository version
		// is a distinct diagnostic field, never an installed-content fallback.
		Version:     FirstNonEmpty(metadata.Version, item.LocalVersion, item.Version),
		Description: FirstNonEmpty(metadata.Description, item.Message), Instruction: string(instruction),
		TriggerRules: slices.Clone(metadata.TriggerRules), ReferenceRefs: slices.Clone(metadata.ReferenceRefs),
		RequiredToolKinds: slices.Clone(metadata.RequiredToolKinds), RequiredMCPServerRefs: slices.Clone(metadata.RequiredMCPServerRefs),
		RequiredCapabilityRefs: slices.Clone(metadata.RequiredCapabilityRefs), Constraints: slices.Clone(metadata.Constraints),
		Source: SkillSourceSkillHub, Scope: scope, WorkspaceID: workspaceID, Status: item.Status,
		SourceRepository: item.SourceRepository, SourcePath: item.SourcePath, TargetPath: item.TargetPath,
		LocalPath: item.LocalPath, RepoPath: item.RepoPath, GlobalPath: status.GlobalPath, ProjectPath: status.ProjectPath,
		SourceHash: item.SourceHash, AppliedHash: item.AppliedHash, ActualHash: item.ActualHash,
		Agent: item.Agent, ManagedBy: SkillManagedBySkillHub, SourceSkillID: item.SkillID,
	}
	value.ContentHash = workorchgovernancecontract.StableContentHash(skillContent(value))
	return value
}

// source: skillhub_ref.go

func SkillHubSkillRef(scope string, workspaceID string, skillID string) string {
	switch scope {
	case SkillScopeWorkspace:
		if strings.TrimSpace(workspaceID) != "" {
			return "skillhub:workspace:" + strings.TrimSpace(workspaceID) + ":" + strings.TrimSpace(skillID)
		}
		return "skillhub:workspace:" + strings.TrimSpace(skillID)
	default:
		return "skillhub:global:" + strings.TrimSpace(skillID)
	}
}

func ParseSkillHubSkillRef(ref string) (scope string, workspaceID string, sourceSkillID string, ok bool) {
	ref = strings.TrimSpace(ref)
	if !strings.HasPrefix(ref, "skillhub:") {
		return "", "", "", false
	}
	parts := strings.Split(ref, ":")
	if len(parts) < 3 {
		return "", "", "", false
	}
	switch parts[1] {
	case SkillScopeGlobal:
		if len(parts) != 3 || strings.TrimSpace(parts[2]) == "" {
			return "", "", "", false
		}
		return SkillScopeGlobal, "", parts[2], true
	case SkillScopeWorkspace:
		if len(parts) == 4 && strings.TrimSpace(parts[2]) != "" && strings.TrimSpace(parts[3]) != "" {
			return SkillScopeWorkspace, parts[2], parts[3], true
		}
		if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
			return SkillScopeWorkspace, "", parts[2], true
		}
	}
	return "", "", "", false
}

func FirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// source: skillhub_types.go

const (
	SkillSourceSkillHub    = workorchgovernancecontract.SourceSkillHub
	SkillScopeGlobal       = workorchgovernancecontract.ScopeGlobal
	SkillScopeWorkspace    = workorchgovernancecontract.ScopeWorkspace
	SkillManagedBySkillHub = "skill-hub"
)

type SkillHubStatus struct {
	Scope       string               `json:"scope"`
	GlobalPath  string               `json:"global_path"`
	ProjectPath string               `json:"project_path"`
	SkillCount  int                  `json:"skill_count"`
	Items       []SkillHubStatusItem `json:"items"`
	Agents      []SkillHubAgentInfo  `json:"agents,omitempty"`
	Orphaned    []SkillHubStatusItem `json:"orphaned,omitempty"`
	GeneratedAt string               `json:"generated_at,omitempty"`
}

type SkillHubAgentInfo struct {
	Name       string `json:"name"`
	SkillsDir  string `json:"skills_dir"`
	Detected   bool   `json:"detected"`
	Configured bool   `json:"configured"`
	Reason     string `json:"reason,omitempty"`
}

type SkillHubStatusItem struct {
	SkillID          string `json:"skill_id"`
	Agent            string `json:"agent,omitempty"`
	Status           string `json:"status,omitempty"`
	LegacyStatus     string `json:"legacy_status,omitempty"`
	Reason           string `json:"reason,omitempty"`
	Message          string `json:"message,omitempty"`
	SourceRepository string `json:"source_repository,omitempty"`
	Version          string `json:"version,omitempty"`
	SourceHash       string `json:"source_hash,omitempty"`
	AppliedHash      string `json:"applied_hash,omitempty"`
	ActualHash       string `json:"actual_hash,omitempty"`
	SourcePath       string `json:"source_path,omitempty"`
	TargetPath       string `json:"target_path,omitempty"`
	LocalVersion     string `json:"local_version,omitempty"`
	RepoVersion      string `json:"repo_version,omitempty"`
	LocalPath        string `json:"local_path,omitempty"`
	RepoPath         string `json:"repo_path,omitempty"`
}

type SkillHubSkillCatalog interface {
	ListGlobalSkills(ctx context.Context) ([]workorchdefinitioncontract.Skill, error)
	ListWorkspaceSkills(ctx context.Context, workspaceID string) ([]workorchdefinitioncontract.Skill, error)
}
