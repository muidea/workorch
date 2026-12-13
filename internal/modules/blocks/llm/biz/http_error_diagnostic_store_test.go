package llm

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	llmproviderconfig "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/providerconfig"
	"github.com/muidea/workorch/internal/pkg/llmaudit"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func TestHTTPErrorDiagnosticStorePersistsRawErrorLosslesslyAndSecretFree(t *testing.T) {
	const upstreamErrBody = `{"error":{"message":"Invalid schema for response_format 'workorch_runtime_candidate'","type":"invalid_request_error","code":"invalid_json_schema"}}`
	const secretAPIKey = "sk-super-secret-do-not-leak-12345"

	for _, streaming := range []bool{false, true} {
		modeName := map[bool]string{false: "complete", true: "stream"}[streaming]
		t.Run(modeName, func(t *testing.T) {
			dataDir := t.TempDir()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/models" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"object": "list",
						"data":   []any{map[string]any{"id": "model-1", "supported_endpoints": []string{"/v1/responses"}, "contextWindowTokens": 8192, "maxOutputTokens": 2048}},
					})
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(upstreamErrBody))
			}))
			defer server.Close()

			cfg := workorchconfig.DefaultLLMConfig()
			cfg.AIProxy.BaseURL = server.URL
			cfg.AIProxy.APIKey = secretAPIKey
			cfg.DefaultChat = workorchconfig.ProviderModelTargetConfig{ProviderID: "ai-proxy", ModelID: "model-1"}

			hub := magicevent.NewHub(16)
			ctx := context.Background()
			defer hub.Terminate(ctx)
			owner, err := New(hub, nil, Dependencies{
				DiagnosticDataDir: dataDir,
				LoadLLMConfig:     func() (workorchconfig.LLMConfig, error) { return cfg, nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := owner.Start(); err != nil {
				t.Fatal(err)
			}
			defer owner.Teardown(ctx)

			req, _ := frozenProviderFixture(t)
			req.SemanticContext.ProviderCeiling.ConfigurationRevision = TargetConfigurationRevision(cfg, req.SemanticContext.ProviderCeiling.Selection.Target)
			rendered, err := runtimeProviderRequest(req)
			if err != nil {
				t.Fatal(err)
			}
			req.FrozenInput, req.FrozenInputRef, err = freezeRuntimeProviderInput(req, rendered)
			if err != nil {
				t.Fatal(err)
			}

			var callErr error
			if streaming {
				got, genErr := owner.GenerateCandidate(ctx, req)
				callErr = genErr
				if strings.Contains(got.FailureReason, "invalid_json_schema") || strings.Contains(got.FailureReason, secretAPIKey) {
					t.Fatalf("raw upstream error or secret leaked in FailureReason: %q", got.FailureReason)
				}
			} else {
				pCfg := testAIProxyProviderConfig(server.URL + "/v1")
				pCfg.Model = "model-1"
				pCfg.APIKey = secretAPIKey
				pCfg.Capabilities.Streaming = false
				pCfg.Capabilities.JSONSchemaResponse = true
				pCfg.ContextProfile.ContextWindowTokens = 65536
				pCfg.ContextProfile.MaxInputTokens = 60000
				pCfg.ContextProfile.MaxRequestBytes = 256 * 1024
				rendered.Model = "model-1"
				rendered.Config = llmproviderconfig.RedactedProviderConfig(pCfg)
				if rendered.ContextBudget == nil {
					rendered.ContextBudget = &llmmodels.ProviderContextBudget{}
				}
				comp, completeErr := NewHTTPProvider(pCfg).Complete(ctx, rendered)
				callErr = completeErr
				owner.recordProviderHTTPErrorDiagnostic(llmHTTPErrorDiagnosticRecord{
					WorkspaceID:          string(req.SemanticContext.WorkspaceID),
					RunID:                string(req.SemanticContext.RunID),
					StepID:               req.Transaction.AuthoritySnapshotID,
					RequestID:            "req-complete-400",
					ProviderID:           "ai-proxy",
					ModelID:              "model-1",
					Operation:            workorchconfig.LLMOperationResponses,
					Kind:                 "runtime_semantic_plan",
					PhysicalResponseMode: comp.PhysicalResponseMode,
					WireSchemaHash:       rendered.ContextBudget.WireSchemaHash,
					RequestBytes:         comp.RequestBytes,
				}, comp.WireObservation, comp.ResponseBytes, completeErr)
			}
			if callErr == nil {
				t.Fatal("expected HTTP 400 error")
			}
			if strings.Contains(callErr.Error(), "Invalid schema") || strings.Contains(callErr.Error(), secretAPIKey) {
				t.Fatalf("raw upstream error or secret leaked across boundary: err=%q", callErr.Error())
			}
			if !strings.Contains(callErr.Error(), "400: Bad Request") {
				t.Fatalf("expected status text error, got %q", callErr.Error())
			}

			diagDir := filepath.Join(dataDir, "internal", "workspaces", string(req.SemanticContext.WorkspaceID), "runtime", "llm-http-error-diagnostics")
			dirInfo, statErr := os.Stat(diagDir)
			if statErr != nil || !dirInfo.IsDir() || dirInfo.Mode().Perm() != 0o700 {
				t.Fatalf("diagnostic dir perms invalid: info=%v err=%v", dirInfo, statErr)
			}
			entries, err := os.ReadDir(diagDir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("expected 1 diagnostic file, got %v (err=%v)", entries, err)
			}
			filePath := filepath.Join(diagDir, entries[0].Name())
			fileInfo, err := os.Stat(filePath)
			if err != nil || fileInfo.Mode().Perm() != 0o600 {
				t.Fatalf("diagnostic file perms invalid: info=%v err=%v", fileInfo, err)
			}
			rawFile, err := os.ReadFile(filePath)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(rawFile), secretAPIKey) {
				t.Fatal("diagnostic file leaked API key")
			}
			var rec llmHTTPErrorDiagnosticRecord
			if err := json.Unmarshal(rawFile, &rec); err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256([]byte(upstreamErrBody))
			wantMode := llmaudit.PhysicalResponseModeNonStreaming
			if streaming {
				wantMode = llmaudit.PhysicalResponseModeStreaming
			}
			if rec.SchemaVersion != llmHTTPErrorDiagnosticSchemaCurrent ||
				rec.StatusCode != http.StatusBadRequest ||
				rec.PhysicalResponseMode != wantMode ||
				rec.WireSchemaHash == "" ||
				rec.RequestBytes <= 0 ||
				!rec.ResponseObserved ||
				!rec.ResponseComplete ||
				!rec.ResponseSaved ||
				rec.ResponseBytes != uint64(len(upstreamErrBody)) ||
				rec.ResponseSHA256 != hex.EncodeToString(sum[:]) ||
				rec.ResponseBodyUTF8 != upstreamErrBody ||
				rec.ResponseBodyBase64 != "" {
				t.Fatalf("unexpected diagnostic record: %+v", rec)
			}
		})
	}
}

func TestHTTPErrorDiagnosticStoreHandlesOversizedNonUTF8NoWorkspaceAndSymlinks(t *testing.T) {
	t.Run("oversized body records observation_storage_limit without body", func(t *testing.T) {
		dataDir := t.TempDir()
		hub := magicevent.NewHub(4)
		defer hub.Terminate(context.Background())
		owner, err := New(hub, nil, Dependencies{DiagnosticDataDir: dataDir})
		if err != nil {
			t.Fatal(err)
		}
		oversized := make([]byte, llmmodels.ProviderDocumentObservationLimit+32)
		for i := range oversized {
			oversized[i] = 'a'
		}
		r := newProviderDocumentObservationReader(strings.NewReader(string(oversized)))
		buf := make([]byte, 4096)
		for {
			if _, readErr := r.Read(buf); readErr != nil {
				break
			}
		}
		obs := r.observation()
		owner.recordProviderHTTPErrorDiagnostic(llmHTTPErrorDiagnosticRecord{
			WorkspaceID: "",
			RequestID:   "req-oversized",
		}, obs, len(oversized), providerHTTPStatusError(http.StatusBadRequest))

		diagDir := filepath.Join(dataDir, "internal", "llm-http-error-diagnostics")
		entries, err := os.ReadDir(diagDir)
		if err != nil || len(entries) != 1 {
			t.Fatalf("expected 1 no-workspace diagnostic file, got %v (err=%v)", entries, err)
		}
		raw, _ := os.ReadFile(filepath.Join(diagDir, entries[0].Name()))
		var rec llmHTTPErrorDiagnosticRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			t.Fatal(err)
		}
		if rec.ResponseSaved || rec.ResponseReason != "observation_storage_limit" || rec.ResponseBodyUTF8 != "" || rec.ResponseBodyBase64 != "" || rec.ResponseBytes != uint64(len(oversized)) {
			t.Fatalf("oversized diagnostic record wrong: %+v", rec)
		}
	})

	t.Run("non-utf8 body saved losslessly as base64", func(t *testing.T) {
		dataDir := t.TempDir()
		hub := magicevent.NewHub(4)
		defer hub.Terminate(context.Background())
		owner, err := New(hub, nil, Dependencies{DiagnosticDataDir: dataDir})
		if err != nil {
			t.Fatal(err)
		}
		rawBytes := []byte{0xff, 0xfe, 'e', 'r', 'r', 0x80}
		sum := sha256.Sum256(rawBytes)
		obs := &llmmodels.ProviderObservedContent{
			Observed: true, ObservedBytes: uint64(len(rawBytes)), SHA256: hex.EncodeToString(sum[:]), Complete: true, Saved: true, Content: rawBytes,
		}
		owner.recordProviderHTTPErrorDiagnostic(llmHTTPErrorDiagnosticRecord{WorkspaceID: "ws-bin", RequestID: "req-bin"}, obs, len(rawBytes), providerHTTPStatusError(http.StatusBadGateway))
		diagDir := filepath.Join(dataDir, "internal", "workspaces", "ws-bin", "runtime", "llm-http-error-diagnostics")
		entries, err := os.ReadDir(diagDir)
		if err != nil || len(entries) != 1 {
			t.Fatalf("expected 1 binary diagnostic file, got %v (err=%v)", entries, err)
		}
		raw, _ := os.ReadFile(filepath.Join(diagDir, entries[0].Name()))
		var rec llmHTTPErrorDiagnosticRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			t.Fatal(err)
		}
		if rec.ResponseBodyUTF8 != "" || rec.ResponseBodyBase64 != base64.StdEncoding.EncodeToString(rawBytes) {
			t.Fatalf("expected exact base64 body, got %+v", rec)
		}
	})

	t.Run("symlink dir and completeProvider command hook", func(t *testing.T) {
		base := t.TempDir()
		realTarget := t.TempDir()
		symlinkDir := filepath.Join(base, "internal")
		if err := os.Symlink(realTarget, symlinkDir); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}
		hub := magicevent.NewHub(4)
		defer hub.Terminate(context.Background())
		owner, err := New(hub, nil, Dependencies{DiagnosticDataDir: base})
		if err != nil {
			t.Fatal(err)
		}
		// Must fail silently without panicking or creating files in symlink target.
		owner.recordProviderHTTPErrorDiagnostic(llmHTTPErrorDiagnosticRecord{WorkspaceID: "ws-sym"}, &llmmodels.ProviderObservedContent{Observed: true, Saved: true, Content: []byte("err")}, 3, providerHTTPStatusError(http.StatusBadRequest))
		if entries, err := os.ReadDir(realTarget); err != nil || len(entries) != 0 {
			t.Fatalf("diagnostic store wrote through symlink: entries=%v err=%v", entries, err)
		}

		// Also verify TopicLLMCommandCompleteProvider hook records non-2xx HTTP error without leaking error body.
		dataDir := t.TempDir()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/models" {
				_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{map[string]any{"id": "chat-model", "supported_endpoints": []string{"/v1/responses"}, "contextWindowTokens": 8192, "maxOutputTokens": 1024}}})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"synthetic invalid schema"}}`))
		}))
		defer server.Close()

		cfg := workorchconfig.DefaultLLMConfig()
		cfg.AIProxy.BaseURL = server.URL
		cfg.AIProxy.APIKey = "synthetic-key"
		cfg.DefaultChat = workorchconfig.ProviderModelTargetConfig{ProviderID: "ai-proxy", ModelID: "chat-model"}
		ctx := context.Background()
		hub2 := magicevent.NewHub(16)
		defer hub2.Terminate(ctx)
		owner2, err := New(hub2, nil, Dependencies{DiagnosticDataDir: dataDir, LoadLLMConfig: func() (workorchconfig.LLMConfig, error) { return cfg, nil }})
		if err != nil {
			t.Fatal(err)
		}
		if err := owner2.Start(); err != nil {
			t.Fatal(err)
		}
		defer owner2.Teardown(ctx)

		cmd := llmevents.CompleteProviderCommand{
			Target: runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "chat-model"},
			Request: llmevents.ProviderRequest{
				WorkspaceID: "ws-cmd", Model: "chat-model", Kind: "workspace/specification/derive",
				Schema:        `{"type":"object","additionalProperties":false,"properties":{"AdditionalItems":{"type":"array","items":{"type":"string"}}},"required":["AdditionalItems"]}`,
				SchemaFormat:  llmmodels.ProviderSchemaFormatJSONSchema,
				PromptContext: &llmmodels.PromptContext{Sections: []llmmodels.PromptSection{{ID: "C0", Content: "contract"}}},
			},
		}
		res := hub2.Send(magicevent.NewEventWithContext(llmevents.TopicLLMCommandCompleteProvider, llmSetupDraftAppserviceSource, llmevents.CommandDestination, magicevent.NewHeader(), ctx, cmd))
		_, gotErr := res.Get()
		if gotErr == nil {
			t.Fatal("expected HTTP 400 error from CompleteProviderCommand")
		}
		var statusErr *ProviderHTTPStatusError
		if !errors.As(gotErr, &statusErr) || statusErr.StatusCode != 400 || strings.Contains(gotErr.Error(), "synthetic invalid schema") {
			t.Fatalf("unexpected command error: %v", gotErr)
		}
		cmdDiagDir := filepath.Join(dataDir, "internal", "workspaces", "ws-cmd", "runtime", "llm-http-error-diagnostics")
		entries, err := os.ReadDir(cmdDiagDir)
		if err != nil || len(entries) != 1 {
			t.Fatalf("expected 1 CompleteProviderCommand diagnostic file, got %v (err=%v)", entries, err)
		}
	})

	t.Run("isolated test owner without DiagnosticDataDir skips cwd write", func(t *testing.T) {
		workDir := t.TempDir()
		t.Chdir(workDir)
		configDir := t.TempDir()
		tomlContent := `endpointName = "workorch"

[server]
addr = ":8080"

[repository]
backend = "file"
dataDir = ".workorch-data"

[llm.aiProxy]
baseURL = "http://127.0.0.1:9"
timeout = "180s"
catalogRequestTimeout = "1s"
catalogTTL = "5m"
catalogMaxStaleAge = "24h"
maxCatalogResponseBytes = 1048576
maxCatalogModels = 1000

[llm.defaultChat]
providerID = "ai-proxy"
modelID = "chat-model"

[llm.budget]
contextUtilizationRatio = 0.75
estimatedTokensPerByte = 0.25

[llm.aiProxy.modelOverrides.chat-model]
contextWindowTokens = 8192
maxOutputTokens = 1024
operations = ["responses"]
`
		if err := os.WriteFile(filepath.Join(configDir, "application.toml"), []byte(tomlContent), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = workorchconfig.Close()
		t.Setenv(workorchconfig.EnvConfigDir, configDir)
		t.Cleanup(func() { _ = workorchconfig.Close() })
		if _, err := workorchconfig.Current(); err != nil {
			t.Fatal(err)
		}

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/models" {
				_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{map[string]any{"id": "chat-model", "supported_endpoints": []string{"/v1/responses"}, "contextWindowTokens": 8192, "maxOutputTokens": 1024}}})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"bad request"}`))
		}))
		defer server.Close()

		cfg := workorchconfig.DefaultLLMConfig()
		cfg.AIProxy.BaseURL = server.URL
		cfg.AIProxy.APIKey = "synthetic-key"
		cfg.DefaultChat = workorchconfig.ProviderModelTargetConfig{ProviderID: "ai-proxy", ModelID: "chat-model"}
		ctx := context.Background()
		hub := magicevent.NewHub(16)
		defer hub.Terminate(ctx)
		owner, err := New(hub, nil, Dependencies{LoadLLMConfig: func() (workorchconfig.LLMConfig, error) { return cfg, nil }})
		if err != nil {
			t.Fatal(err)
		}
		if err := owner.Start(); err != nil {
			t.Fatal(err)
		}
		defer owner.Teardown(ctx)

		cmd := llmevents.CompleteProviderCommand{
			Target: runtimecontract.ProviderModelTarget{ProviderID: "ai-proxy", ModelID: "chat-model"},
			Request: llmevents.ProviderRequest{
				WorkspaceID: "ws-isolated", Model: "chat-model", Kind: "workspace/specification/derive",
				Schema:        `{"type":"object","additionalProperties":false,"properties":{"AdditionalItems":{"type":"array","items":{"type":"string"}}},"required":["AdditionalItems"]}`,
				SchemaFormat:  llmmodels.ProviderSchemaFormatJSONSchema,
				PromptContext: &llmmodels.PromptContext{Sections: []llmmodels.PromptSection{{ID: "C0", Content: "contract"}}},
			},
		}
		res := hub.Send(magicevent.NewEventWithContext(llmevents.TopicLLMCommandCompleteProvider, llmSetupDraftAppserviceSource, llmevents.CommandDestination, magicevent.NewHeader(), ctx, cmd))
		_, gotErr := res.Get()
		if gotErr == nil {
			t.Fatal("expected HTTP 400 error")
		}
		if _, statErr := os.Stat(filepath.Join(workDir, ".workorch-data")); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("isolated test owner wrote .workorch-data into cwd: statErr=%v", statErr)
		}
	})
}

func TestHTTPErrorDiagnosticStorePersistsStreamingProtocolAndTransportFailures(t *testing.T) {
	const secretAPIKey = "sk-stream-secret-must-not-leak"

	for _, tc := range []struct {
		name      string
		wantClass string
		wantCode  string
		handler   http.HandlerFunc
	}{
		{
			name:      "premature_stream_eof",
			wantClass: string(runtimecontract.RuntimeCandidateFailureClassProviderTransient),
			wantCode:  "stream_ended_before_completion",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/models" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"object": "list",
						"data":   []any{map[string]any{"id": "model-1", "supported_endpoints": []string{"/v1/responses"}, "contextWindowTokens": 8192, "maxOutputTokens": 2048}},
					})
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"{\\\"partial\\\":\"}\n\n"))
			},
		},
		{
			name:      "stream_transport_drop",
			wantClass: string(runtimecontract.RuntimeCandidateFailureClassProviderTransient),
			wantCode:  "request_failed",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/models" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"object": "list",
						"data":   []any{map[string]any{"id": "model-1", "supported_endpoints": []string{"/v1/responses"}, "contextWindowTokens": 8192, "maxOutputTokens": 2048}},
					})
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				if hj, ok := w.(http.Hijacker); ok {
					conn, _, err := hj.Hijack()
					if err == nil {
						chunk := "event: response.created\ndata: {\"type\":\"response.created\"}\n\n"
						_, _ = fmt.Fprintf(conn, "%x\r\n%s\r\n10\r\npartial", len(chunk), chunk)
						_ = conn.Close()
					}
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := t.TempDir()
			server := httptest.NewServer(tc.handler)
			defer server.Close()

			cfg := workorchconfig.DefaultLLMConfig()
			cfg.AIProxy.BaseURL = server.URL
			cfg.AIProxy.APIKey = secretAPIKey
			cfg.DefaultChat = workorchconfig.ProviderModelTargetConfig{ProviderID: "ai-proxy", ModelID: "model-1"}

			ctx := context.Background()
			hub := magicevent.NewHub(16)
			defer hub.Terminate(ctx)
			owner, err := New(hub, nil, Dependencies{
				DiagnosticDataDir: dataDir,
				LoadLLMConfig:     func() (workorchconfig.LLMConfig, error) { return cfg, nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := owner.Start(); err != nil {
				t.Fatal(err)
			}
			defer owner.Teardown(ctx)

			req, _ := frozenProviderFixture(t)
			req.SemanticContext.ProviderCeiling.ConfigurationRevision = TargetConfigurationRevision(cfg, req.SemanticContext.ProviderCeiling.Selection.Target)
			rendered, err := runtimeProviderRequest(req)
			if err != nil {
				t.Fatal(err)
			}
			req.FrozenInput, req.FrozenInputRef, err = freezeRuntimeProviderInput(req, rendered)
			if err != nil {
				t.Fatal(err)
			}

			got, genErr := owner.GenerateCandidate(ctx, req)
			if genErr == nil || got.Status != llmmodels.RuntimeCandidateStatusFailed {
				t.Fatalf("expected failed streaming candidate generation, got status=%s err=%v", got.Status, genErr)
			}
			if got.Usage != nil && (got.Usage.InputTokens != 0 || got.Usage.OutputTokens != 0) {
				t.Fatalf("stream failure fabricated non-zero token usage: %+v", got.Usage)
			}
			if strings.Contains(got.FailureReason, secretAPIKey) || strings.Contains(got.FailureReason, server.URL) {
				t.Fatalf("failure reason leaked secret or internal endpoint: %q", got.FailureReason)
			}

			diagDir := filepath.Join(dataDir, "internal", "workspaces", string(req.SemanticContext.WorkspaceID), "runtime", "llm-http-error-diagnostics")
			entries, err := os.ReadDir(diagDir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("expected 1 streaming diagnostic file, got %v (err=%v)", entries, err)
			}
			rawFile, err := os.ReadFile(filepath.Join(diagDir, entries[0].Name()))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(rawFile), secretAPIKey) {
				t.Fatal("streaming diagnostic leaked secret API key")
			}
			var rec llmHTTPErrorDiagnosticRecord
			if err := json.Unmarshal(rawFile, &rec); err != nil {
				t.Fatal(err)
			}
			if rec.StatusCode != 0 ||
				!rec.ProviderSubmitted ||
				rec.PhysicalResponseMode != llmaudit.PhysicalResponseModeStreaming ||
				rec.ErrorClass != tc.wantClass ||
				rec.ErrorCode != tc.wantCode ||
				rec.ErrorMessage == "" ||
				rec.ResponseBytes == 0 {
				t.Fatalf("unexpected streaming diagnostic record: %+v", rec)
			}
		})
	}

	t.Run("unsubmitted_streaming_error_does_not_persist_diagnostic", func(t *testing.T) {
		dataDir := t.TempDir()
		owner, err := New(magicevent.NewHub(8), nil, Dependencies{DiagnosticDataDir: dataDir})
		if err != nil {
			t.Fatal(err)
		}
		owner.recordProviderHTTPErrorDiagnostic(llmHTTPErrorDiagnosticRecord{
			WorkspaceID:          "ws-unsubmitted",
			RequestID:            "req-unsubmitted",
			PhysicalResponseMode: llmaudit.PhysicalResponseModeStreaming,
			ProviderSubmitted:    false,
		}, nil, 0, errors.New("pre-submission invalid request"))
		diagDir := filepath.Join(dataDir, "internal", "workspaces", "ws-unsubmitted", "runtime", "llm-http-error-diagnostics")
		if _, statErr := os.Stat(diagDir); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("unsubmitted streaming error unexpectedly wrote diagnostic dir: %v", statErr)
		}
	})
}
