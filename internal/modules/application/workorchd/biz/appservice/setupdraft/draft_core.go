package setupdraft

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerreadports"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/workspacecore"
	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/workspaceports"
	soulmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	"github.com/muidea/workorch/internal/pkg/events"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
)

// source: draft.go

// Package setupdraft contains workspace setup draft DTO, normalization, and
// typed owner/LLM generation helpers.

// source: soul.go

func SoulFromRepository(item *soulmodel.Soul) Soul {
	if item == nil {
		return Soul{}
	}
	return Soul{
		ID:          string(item.ID),
		Name:        item.Name,
		Description: item.Description,
		SoulMd:      item.SoulMD,
	}
}

// source: types.go

type Workspace struct {
	Title                string `json:"title,omitempty"`
	Description          string `json:"description,omitempty"`
	DeliverableDirectory string `json:"deliverableDirectory,omitempty"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Draft struct {
	GoalText             string   `json:"goalText,omitempty"`
	DoDItems             []string `json:"doDItems,omitempty"`
	Assumptions          []string `json:"assumptions,omitempty"`
	ClarifyingQuestions  []string `json:"clarifyingQuestions,omitempty"`
	Warnings             []string `json:"warnings,omitempty"`
	Confidence           string   `json:"confidence,omitempty"`
	NeedsClarification   bool     `json:"needsClarification"`
	GenerationSummary    string   `json:"generationSummary,omitempty"`
	TemplateContextUsed  bool     `json:"templateContextUsed"`
	PreviousDraftApplied bool     `json:"previousDraftApplied"`
}

type GenerationCommand struct {
	TemplateID     string    `json:"templateId,omitempty"`
	Workspace      Workspace `json:"workspace,omitempty"`
	Messages       []Message `json:"messages,omitempty"`
	CurrentDraft   Draft     `json:"currentDraft,omitempty"`
	DialogLanguage string    `json:"dialogLanguage,omitempty"`
	Regenerate     bool      `json:"regenerate,omitempty"`
}

type GenerationRequest struct {
	Template       workorchdefinitioncontract.WorkspaceTemplate `json:"template,omitempty"`
	Souls          []Soul                                       `json:"souls,omitempty"`
	Workspace      Workspace                                    `json:"workspace,omitempty"`
	Messages       []Message                                    `json:"messages,omitempty"`
	CurrentDraft   Draft                                        `json:"currentDraft,omitempty"`
	DialogLanguage string                                       `json:"dialogLanguage,omitempty"`
	Regenerate     bool                                         `json:"regenerate,omitempty"`
}

type Soul struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	SoulMd      string `json:"soulMd,omitempty"`
}

// source: context.go

func BuildGenerationRequest(ctx context.Context, hub magicevent.Hub, cmd GenerationCommand) (GenerationRequest, error) {
	workspace := Workspace{
		Title:                strings.TrimSpace(cmd.Workspace.Title),
		Description:          strings.TrimSpace(cmd.Workspace.Description),
		DeliverableDirectory: strings.TrimSpace(cmd.Workspace.DeliverableDirectory),
	}
	messages := NormalizeMessages(cmd.Messages)
	if workspace.Title == "" && len(messages) == 0 && strings.TrimSpace(cmd.CurrentDraft.GoalText) == "" {
		return GenerationRequest{}, common.ErrInvalidArgument
	}
	template, souls, err := TemplateContext(ctx, hub, cmd.TemplateID)
	if err != nil {
		return GenerationRequest{}, err
	}
	return GenerationRequest{
		Template:       template,
		Souls:          souls,
		Workspace:      workspace,
		Messages:       messages,
		CurrentDraft:   NormalizeDraft(cmd.CurrentDraft),
		DialogLanguage: strings.TrimSpace(cmd.DialogLanguage),
		Regenerate:     cmd.Regenerate,
	}, nil
}

func TemplateContext(ctx context.Context, hub magicevent.Hub, templateID string) (workorchdefinitioncontract.WorkspaceTemplate, []Soul, error) {
	templateID = strings.TrimSpace(templateID)
	if templateID == "" {
		return workorchdefinitioncontract.WorkspaceTemplate{}, nil, nil
	}
	if hub == nil {
		return workorchdefinitioncontract.WorkspaceTemplate{}, nil, common.ErrInvalidArgument
	}
	item, err := workspaceports.ReadWorkspaceTemplateRecord(ctx, hub, templateID)
	if err != nil {
		return workorchdefinitioncontract.WorkspaceTemplate{}, nil, err
	}
	template := workspacecore.WorkspaceTemplateFromOwner(item)
	return template, templateSouls(ctx, hub, template), nil
}

func templateSouls(ctx context.Context, hub magicevent.Hub, template workorchdefinitioncontract.WorkspaceTemplate) []Soul {
	ids := map[string]struct{}{}
	if strings.TrimSpace(template.DefaultSoulID) != "" {
		ids[strings.TrimSpace(template.DefaultSoulID)] = struct{}{}
	}
	for _, soulID := range template.SoulBindings {
		soulID = strings.TrimSpace(soulID)
		if soulID != "" {
			ids[soulID] = struct{}{}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	ret := make([]Soul, 0, len(ids))
	for soulID := range ids {
		item, err := ownerreadports.ReadSoulByOwnerCommand(ctx, hub, common.SoulID(soulID))
		if err == nil {
			ret = append(ret, SoulFromRepository(item))
		}
	}
	return ret
}

// source: generator.go

const WorkspaceSetupDraftSchemaName = "workorch.workspaceSetupDraft"

type EventHubGenerator struct {
	CommandHub magicevent.Hub
}

func (g EventHubGenerator) GenerateWorkspaceSetupDraft(ctx context.Context, request GenerationRequest) (Draft, error) {
	if g.CommandHub == nil {
		return Draft{}, common.ErrInvalidArgument
	}
	contractPayload, err := json.Marshal(struct {
		Instructions []string       `json:"instructions"`
		OutputSchema map[string]any `json:"outputSchema"`
	}{
		Instructions: Instructions(),
		OutputSchema: OutputSchema(),
	})
	if err != nil {
		return Draft{}, err
	}
	requestPayload, err := json.Marshal(request)
	if err != nil {
		return Draft{}, err
	}
	command := llmevents.CompleteProviderCommand{
		Request: llmevents.ProviderRequestFromModel(llmmodels.ProviderRequest{
			Kind:           "workspace/setup_draft",
			Schema:         WorkspaceSetupDraftSchemaName,
			DialogLanguage: request.DialogLanguage,
			PromptContext: &llmmodels.PromptContext{SchemaVersion: "workorch.workspace_setup_prompt", Sections: []llmmodels.PromptSection{
				{ID: "C0.workspace-setup-contract", Name: "Workspace setup contract", Role: "system", Cacheability: "stable", Protected: true, DisplayOrder: 0, Content: string(contractPayload)},
				{ID: "C3.workspace-setup-request", Name: "Workspace setup request", Role: "user", Cacheability: "volatile", Protected: true, DisplayOrder: 3, Content: string(requestPayload)},
			}},
			TraceRefs: map[string]string{
				"templateId": request.Template.ID,
			},
		}),
	}
	ev := magicevent.NewEventWithContext(llmevents.TopicLLMCommandCompleteProvider, "application/workorchd/appservice", llmevents.CommandDestination, magicevent.NewHeader(), ctx, command)
	ev.BindLaneKey(events.EventHubLaneKeyFor(llmevents.Contracts(), llmevents.TopicLLMCommandCompleteProvider, eventcontract.LaneScope{SubjectType: "workspace_setup_draft"}))
	result := g.CommandHub.Send(ev)
	if result == nil {
		return Draft{}, common.ErrInvalidArgument
	}
	if resultErr := result.Error(); resultErr != nil {
		if resultErr.Cause != nil {
			return Draft{}, resultErr.Cause
		}
		return Draft{}, resultErr
	}
	data, resultErr := result.Get()
	if resultErr != nil {
		return Draft{}, resultErr
	}
	response, ok := data.(llmevents.CompleteProviderResult)
	if !ok {
		return Draft{}, fmt.Errorf("%w: llm completion result type %T", common.ErrInvalidArgument, data)
	}
	if err := response.ValidateFor(command); err != nil {
		return Draft{}, err
	}
	return ParseCompletion([]byte(response.Completion.Content))
}
