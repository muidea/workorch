package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	workorchdevents "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	port "github.com/muidea/workorch/internal/pkg/workorchport"
	projectioncontract "github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type stubConfigReadView struct {
	projectioncontract.ApplicationReadView
	cfg projectioncontract.ServiceConfiguration
}

func (s stubConfigReadView) GetConfiguration(context.Context) (projectioncontract.ServiceConfiguration, error) {
	return s.cfg.Clone(), nil
}

func TestEmbeddedAndRemoteModelTargetBackendsSharePortSemantics(t *testing.T) {
	ctx := context.Background()
	options := []port.ChatModelTargetOption{
		{ProviderID: "ai-proxy", ModelID: "model-a", DisplayName: "model-a", CapabilityReady: true, Source: "catalog"},
		{ProviderID: "ai-proxy", ModelID: "model-b", DisplayName: "model-b", CapabilityReady: true, Source: "catalog"},
	}

	hub := magicevent.NewHub(16)
	t.Cleanup(func() { hub.Terminate(context.Background()) })
	workorchdeps.RegisterApplicationReadView(hub, stubConfigReadView{
		cfg: projectioncontract.ServiceConfiguration{
			LLM: projectioncontract.LLMConfiguration{
				DefaultChat: runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "model-a"},
				Catalog: workorchdefinitioncontract.ProviderCatalogSummary{
					Source: "catalog",
					Models: []workorchdefinitioncontract.ProviderModelDescriptorView{
						{ProviderID: "ai-proxy", ModelID: "model-a", Operations: []string{workorchconfig.LLMOperationResponses}, CapabilityReady: true},
						{ProviderID: "ai-proxy", ModelID: "model-b", Operations: []string{workorchconfig.LLMOperationResponses}, CapabilityReady: true},
					},
				},
			},
		},
	})
	t.Cleanup(func() { workorchdeps.UnregisterApplicationReadView(hub) })
	observer := magicevent.NewSimpleObserver(workorchdevents.CommandDestination, hub)
	observer.Subscribe(workorchdevents.TopicCLIConfigurationRefreshChatModels, func(_ magicevent.Event, result magicevent.Result) {
		result.Set(workorchdevents.CLIConfigurationRefreshChatModelsResult{Configuration: port.ServiceConfig{DefaultChat: runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "model-a"}, ChatModelTargets: options}}, nil)
	})
	observer.Subscribe(workorchdevents.TopicCLIWorkspaceUpdateLLMSelection, func(event magicevent.Event, result magicevent.Result) {
		command := event.Data().(workorchdevents.CLIWorkspaceUpdateLLMSelectionCommand)
		result.Set(workorchdevents.CLIWorkspaceUpdateLLMSelectionResult{Workspace: workorchdevents.CLIWorkspaceInfo{ID: command.WorkspaceID, DefaultLLMSelection: runtimecontract.CloneProviderInferenceSelection(command.Selection)}}, nil)
	})
	t.Cleanup(func() {
		observer.Unsubscribe(workorchdevents.TopicCLIConfigurationRefreshChatModels)
		observer.Unsubscribe(workorchdevents.TopicCLIWorkspaceUpdateLLMSelection)
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/workorch/configuration":
			_, _ = w.Write([]byte(`{"configuration":{"llm":{"defaultChat":{"providerId":"ai-proxy","modelId":"model-a"},"aiProxy":{},"budget":{},"catalog":{}}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/workorch/configuration/llm/models":
			_, _ = w.Write([]byte(`{"catalog":{"providerId":"ai-proxy","state":"ready","source":"catalog","models":[{"providerId":"ai-proxy","modelId":"model-a","operations":["responses"],"capabilityReady":true},{"providerId":"ai-proxy","modelId":"model-b","operations":["responses"],"capabilityReady":true},{"providerId":"ai-proxy","modelId":"embedding-only","operations":["embeddings"],"capabilityReady":true},{"providerId":"ai-proxy","modelId":"not-ready","operations":["responses"],"capabilityReady":false}]}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/workorch/configuration/llm/models/refresh":
			_, _ = w.Write([]byte(`{"catalog":{"providerId":"ai-proxy","state":"ready","source":"catalog","models":[{"providerId":"ai-proxy","modelId":"model-a","operations":["responses"],"capabilityReady":true},{"providerId":"ai-proxy","modelId":"model-b","operations":["responses"],"capabilityReady":true},{"providerId":"ai-proxy","modelId":"embedding-only","operations":["embeddings"],"capabilityReady":true},{"providerId":"ai-proxy","modelId":"not-ready","operations":["responses"],"capabilityReady":false}]}}`))
		case (r.Method == http.MethodPut || r.Method == http.MethodDelete) && r.URL.Path == "/api/v1/workorch/workspaces/ws-model/llm-selection":
			var selection *runtimecontract.ProviderInferenceSelection
			if r.Method == http.MethodPut {
				var value struct{ ProviderID, ModelID, ReasoningEffort string }
				if err := json.NewDecoder(r.Body).Decode(&value); err != nil {
					t.Fatalf("decode target: %v", err)
				}
				selection = &runtimecontract.ProviderInferenceSelection{Target: runtimecontract.ProviderModelTarget{ProviderID: value.ProviderID, ModelID: value.ModelID}, ReasoningEffort: value.ReasoningEffort}
			}
			body := map[string]any{"workspace": map[string]any{"id": "ws-model", "revision": 2, "state": "active", "defaultLLMSelection": selection}}
			_ = json.NewEncoder(w).Encode(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	for name, be := range map[string]port.Backend{"embedded": NewEventHub(hub), "remote": NewRemote(server.URL)} {
		t.Run(name, func(t *testing.T) {
			listed, err := be.Config().ListChatModelTargets(ctx)
			if err != nil {
				t.Fatalf("list models: %v", err)
			}
			if !reflect.DeepEqual(listed, options) {
				t.Fatalf("listed = %+v, want %+v", listed, options)
			}
			refreshed, err := be.Config().RefreshChatModelTargets(ctx)
			if err != nil || !reflect.DeepEqual(refreshed, options) {
				t.Fatalf("refreshed = %+v err=%v", refreshed, err)
			}
			target := runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "model-b"}
			selection := runtimecontract.ProviderInferenceSelection{Target: target, ReasoningEffort: "high"}
			workspace, err := be.Workspace().UpdateLLMSelection(ctx, "ws-model", &selection, 1)
			if err != nil || workspace.DefaultLLMSelection == nil || !workspace.DefaultLLMSelection.Same(selection) {
				t.Fatalf("update workspace = %+v err=%v", workspace, err)
			}
			workspace, err = be.Workspace().UpdateLLMSelection(ctx, common.WorkspaceID("ws-model"), nil, 2)
			if err != nil || workspace.DefaultLLMSelection != nil {
				t.Fatalf("clear workspace = %+v err=%v", workspace, err)
			}
		})
	}
}

func cloneBackendModelTarget(input *runtimecontract.ProviderModelTarget) *runtimecontract.ProviderModelTarget {
	if input == nil {
		return nil
	}
	value := input.Clone()
	return &value
}
