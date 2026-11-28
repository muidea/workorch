package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	magicevent "github.com/muidea/magicCommon/event"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

func largeSharedSectionRequest(workspace, sharedPayload, authPayload, schema string) llmmodels.ProviderRequest {
	return llmmodels.ProviderRequest{
		WorkspaceID:     workspace,
		RunID:           "run-1",
		Kind:            "runtime_candidate",
		Model:           "test-model",
		ReasoningEffort: "high",
		Schema:          schema,
		SchemaFormat:    llmmodels.ProviderSchemaFormatJSONSchema,
		Config: llmmodels.RedactedProviderConfig{
			ID:           "ai-proxy",
			Capabilities: llmmodels.ProviderCapabilities{Responses: true, JSONSchemaResponse: true},
		},
		PromptContext: &llmmodels.PromptContext{
			SchemaVersion: "workorch.runtime_candidate_prompt",
			MessageLayout: llmmodels.PromptMessageLayoutSectionsV1,
			Sections: []llmmodels.PromptSection{
				{ID: "C0.runtime-candidate-contract", Role: "system", Cacheability: "stable", Protected: true, DisplayOrder: 0, Content: runtimeCandidateContractCatalogCurrent()},
				{ID: "C1.goal-dod", Role: "system", Cacheability: "stable", Protected: true, DisplayOrder: 1, Content: `{"goal":"g"}`},
				{ID: "C2.capability-contract", Role: "system", Cacheability: "stable", Protected: true, DisplayOrder: 2, Content: `{"cap":"c"}`},
				{ID: "C3.runtime-shared-context", Role: "user", Cacheability: "volatile", Protected: true, DisplayOrder: 3, Content: sharedPayload},
				{ID: "C3.runtime-authority", Role: "user", Cacheability: "volatile", Protected: true, DisplayOrder: 4, Content: authPayload},
				{ID: "C4.execution-tail", Role: "user", Cacheability: "volatile", Protected: true, DisplayOrder: 5, Content: `{"attempt":0}`},
			},
		},
	}
}

func TestResponsesPrefixCheckpointWarmsAndReusesAcrossAuthoritiesAndIsolation(t *testing.T) {
	const strictSchema = `{"type":"object","additionalProperties":false,"properties":{"operations":{"type":"array","items":{"type":"string"}}},"required":["operations"]}`
	largeShared := `{"workspaceId":"ws-a","shared":"` + strings.Repeat("S", defaultResponsesPrefixCheckpointMinBytes+1024) + `"}`
	largeSharedOther := `{"workspaceId":"ws-b","shared":"` + strings.Repeat("S", defaultResponsesPrefixCheckpointMinBytes+1024) + `"}`
	largeSharedUpdated := `{"workspaceId":"ws-a","shared":"` + strings.Repeat("U", defaultResponsesPrefixCheckpointMinBytes+1024) + `"}`

	for _, streaming := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", streaming), func(t *testing.T) {
			var mu sync.Mutex
			var recorded []responsesRequest
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var wire responsesRequest
				if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
					t.Error(err)
					http.Error(w, "bad", 400)
					return
				}
				var msgs []responsesInputMessage
				if err := json.Unmarshal(wire.Input, &msgs); err != nil {
					t.Error(err)
					http.Error(w, "bad input", 400)
					return
				}
				mu.Lock()
				recorded = append(recorded, wire)
				mu.Unlock()
				usage := `{"input_tokens":100,"input_tokens_details":{"cached_tokens":90},"output_tokens":5,"total_tokens":105}`
				outText := `{\"operations\":[\"ok\"]}`
				if len(msgs) == 1 {
					// Checkpoint call
					usage = `{"input_tokens":8000,"input_tokens_details":{"cached_tokens":1000},"output_tokens":12,"total_tokens":8012}`
					outText = `{\"operations\":[]}`
				}
				if streaming {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":%q}\n\n", strings.ReplaceAll(outText, `\"`, `"`))
					_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":%s}}\n\n", usage)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"status":"completed","output_text":%q,"usage":%s}`, strings.ReplaceAll(outText, `\"`, `"`), usage)
			}))
			defer server.Close()

			now := time.Unix(1700000000, 0).UTC()
			tracker := newResponsesPrefixCheckpointTracker(defaultResponsesPrefixCheckpointMinBytes, 4*time.Minute+30*time.Second, 2, func() time.Time { return now })
			cfg := testAIProxyProviderConfig(server.URL)
			cfg.Capabilities.Streaming = streaming
			cfg.Capabilities.JSONSchemaResponse = true
			cfg.ContextProfile.MaxRequestBytes = 256 * 1024
			provider := NewHTTPProvider(cfg).withPrefixCheckpointTracker(tracker)

			callComplete := func(req llmmodels.ProviderRequest) llmmodels.ProviderCompletionResult {
				var emitted []string
				var res llmmodels.ProviderCompletionResult
				var err error
				if streaming {
					res, err = provider.StreamComplete(context.Background(), req, func(ev llmmodels.ProviderStreamEvent) error {
						if ev.Type == "delta" {
							emitted = append(emitted, ev.Delta)
						}
						return nil
					})
				} else {
					res, err = provider.Complete(context.Background(), req)
				}
				if err != nil {
					t.Fatalf("provider call failed: %v", err)
				}
				if streaming && strings.Join(emitted, "") != `{"operations":["ok"]}` {
					t.Fatalf("stream deltas polluted by checkpoint output: %v", emitted)
				}
				return res
			}

			// 1. Cold ws-a -> triggers 1 checkpoint + 1 main call = 2 HTTP calls.
			res1 := callComplete(largeSharedSectionRequest("ws-a", largeShared, `{"auth":"1"}`, strictSchema))
			if res1.Usage == nil || res1.Usage.InputTokens != 8100 || res1.Usage.OutputTokens != 17 || res1.Usage.TotalTokens != 8117 ||
				!res1.Usage.CacheReadTokensKnown || res1.Usage.CacheReadTokens != 1090 {
				t.Fatalf("merged checkpoint+main usage mismatch: %+v", res1.Usage)
			}
			mu.Lock()
			if len(recorded) != 2 {
				t.Fatalf("cold request made %d calls, want 2", len(recorded))
			}
			cpWire, mainWire := recorded[0], recorded[1]
			mu.Unlock()
			var cpMsgs, mainMsgs []responsesInputMessage
			_ = json.Unmarshal(cpWire.Input, &cpMsgs)
			_ = json.Unmarshal(mainWire.Input, &mainMsgs)
			cpTextJSON, _ := json.Marshal(cpWire.Text)
			mainTextJSON, _ := json.Marshal(mainWire.Text)
			if cpWire.Instructions == "" || cpWire.Instructions != mainWire.Instructions ||
				cpWire.Model != mainWire.Model || cpWire.PromptCacheKey != mainWire.PromptCacheKey ||
				string(cpTextJSON) != string(mainTextJSON) ||
				len(cpMsgs) != 1 || len(mainMsgs) != 3 ||
				cpMsgs[0].Content[0].Text != mainMsgs[0].Content[0].Text ||
				cpWire.MaxOutputTokens != defaultResponsesPrefixCheckpointMaxOutputTokens {
				t.Fatalf("checkpoint wire diverged from main prefix/schema: cp=%+v main=%+v", cpWire, mainWire)
			}

			// 2. Warm ws-a with different authority -> skips checkpoint (total calls 2 -> 3).
			res2 := callComplete(largeSharedSectionRequest("ws-a", largeShared, `{"auth":"2"}`, strictSchema))
			if res2.Usage == nil || res2.Usage.InputTokens != 100 || res2.Usage.TotalTokens != 105 {
				t.Fatalf("warm hit usage unexpected: %+v", res2.Usage)
			}
			mu.Lock()
			if len(recorded) != 3 {
				t.Fatalf("warm request made %d total calls, want 3", len(recorded))
			}
			mu.Unlock()

			// 3. Different workspace ws-b -> triggers new checkpoint (+2 calls -> 5).
			_ = callComplete(largeSharedSectionRequest("ws-b", largeSharedOther, `{"auth":"1"}`, strictSchema))
			mu.Lock()
			if len(recorded) != 5 {
				t.Fatalf("ws-b cold request made %d total calls, want 5", len(recorded))
			}
			mu.Unlock()

			// 4. Schema change on ws-a -> misses checkpoint (+2 calls -> 7).
			// With maxEntries=2, inserting (ws-a, schema2) after ws-a and ws-b evicts oldest!
			schema2 := `{"type":"object","additionalProperties":false,"properties":{"focusId":{"type":"string"},"disposition":{"type":"string"}},"required":["focusId","disposition"]}`
			_ = callComplete(largeSharedSectionRequest("ws-a", largeShared, `{"auth":"3"}`, schema2))
			mu.Lock()
			if len(recorded) != 7 {
				t.Fatalf("schema drift made %d total calls, want 7", len(recorded))
			}
			schema2TextJSON, _ := json.Marshal(recorded[5].Text)
			mu.Unlock()
			if string(schema2TextJSON) == string(mainTextJSON) {
				t.Fatalf("expected schema2 strict wire schema to differ from mainTextJSON: %s", schema2TextJSON)
			}

			// 5. Shared content change on ws-b -> triggers checkpoint (+2 calls -> 9).
			_ = callComplete(largeSharedSectionRequest("ws-b", largeSharedUpdated, `{"auth":"1"}`, strictSchema))
			mu.Lock()
			if len(recorded) != 9 {
				t.Fatalf("shared change made %d total calls, want 9", len(recorded))
			}
			mu.Unlock()

			// 6. TTL expiry triggers re-checkpoint (+2 calls -> 11).
			now = now.Add(5 * time.Minute)
			_ = callComplete(largeSharedSectionRequest("ws-b", largeSharedUpdated, `{"auth":"2"}`, strictSchema))
			mu.Lock()
			if len(recorded) != 11 {
				t.Fatalf("TTL expired request made %d total calls, want 11", len(recorded))
			}
			mu.Unlock()
		})
	}
}

func TestResponsesPrefixCheckpointSingleflightConcurrencyBelowThresholdAndErrorHandling(t *testing.T) {
	const strictSchema = `{"type":"object","additionalProperties":false,"properties":{"ok":{"type":"boolean"}},"required":["ok"]}`
	largeShared := `{"workspaceId":"ws-concurrent","shared":"` + strings.Repeat("C", defaultResponsesPrefixCheckpointMinBytes+256) + `"}`

	t.Run("concurrent singleflight", func(t *testing.T) {
		var cpCalls, mainCalls atomic.Int32
		gate := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var wire responsesRequest
			_ = json.NewDecoder(r.Body).Decode(&wire)
			var msgs []responsesInputMessage
			_ = json.Unmarshal(wire.Input, &msgs)
			if len(msgs) == 1 {
				if cpCalls.Add(1) == 1 {
					<-gate
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"status":"completed","output_text":"{\"ok\":true}","usage":{"input_tokens":500,"output_tokens":5,"total_tokens":505}}`))
				return
			}
			mainCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"completed","output_text":"{\"ok\":true}","usage":{"input_tokens":50,"input_tokens_details":{"cached_tokens":45},"output_tokens":5,"total_tokens":55}}`))
		}))
		defer server.Close()

		tracker := newResponsesPrefixCheckpointTracker(defaultResponsesPrefixCheckpointMinBytes, time.Minute, 16, nil)
		cfg := testAIProxyProviderConfig(server.URL)
		cfg.Capabilities.JSONSchemaResponse = true
		cfg.ContextProfile.MaxRequestBytes = 256 * 1024
		provider := NewHTTPProvider(cfg).withPrefixCheckpointTracker(tracker)

		const workers = 6
		var wg sync.WaitGroup
		results := make([]llmmodels.ProviderCompletionResult, workers)
		errs := make([]error, workers)
		for i := range workers {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				req := largeSharedSectionRequest("ws-concurrent", largeShared, fmt.Sprintf(`{"auth":%d}`, idx), strictSchema)
				results[idx], errs[idx] = provider.Complete(context.Background(), req)
			}(i)
		}
		for cpCalls.Load() == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		close(gate)
		wg.Wait()

		if cpCalls.Load() != 1 || mainCalls.Load() != workers {
			t.Fatalf("cpCalls=%d mainCalls=%d, want 1 checkpoint and %d main", cpCalls.Load(), mainCalls.Load(), workers)
		}
		unknownPreserved := false
		for i, err := range errs {
			if err != nil {
				t.Fatalf("worker %d err = %v", i, err)
			}
			if results[i].Usage == nil {
				t.Fatalf("worker %d missing usage", i)
			}
			if !results[i].Usage.CacheReadTokensKnown {
				unknownPreserved = true
				if results[i].Usage.CacheReadTokens != 0 {
					t.Fatalf("unknown cache read became non-zero: %+v", results[i].Usage)
				}
			}
		}
		if !unknownPreserved {
			t.Fatal("leader worker dropped unknown cache_read presence from checkpoint")
		}
	})

	t.Run("checkpoint HTTP error does not warm or send main request", func(t *testing.T) {
		var calls atomic.Int32
		failCheckpoint := true
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := calls.Add(1)
			var wire responsesRequest
			_ = json.NewDecoder(r.Body).Decode(&wire)
			var msgs []responsesInputMessage
			_ = json.Unmarshal(wire.Input, &msgs)
			if len(msgs) > 1 && n == 2 {
				t.Error("main request sent immediately after checkpoint error")
			}
			if len(msgs) == 1 && failCheckpoint {
				http.Error(w, `{"error":"rate_limited"}`, http.StatusTooManyRequests)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"completed","output_text":"{\"ok\":true}","usage":{"input_tokens":50,"output_tokens":5,"total_tokens":55}}`))
		}))
		defer server.Close()

		tracker := newResponsesPrefixCheckpointTracker(defaultResponsesPrefixCheckpointMinBytes, time.Minute, 16, nil)
		cfg := testAIProxyProviderConfig(server.URL)
		cfg.Capabilities.JSONSchemaResponse = true
		cfg.ContextProfile.MaxRequestBytes = 256 * 1024
		provider := NewHTTPProvider(cfg).withPrefixCheckpointTracker(tracker)

		req := largeSharedSectionRequest("ws-err", largeShared, `{"auth":"1"}`, strictSchema)
		req.CaptureDocumentObservation = true
		res, err := provider.Complete(context.Background(), req)
		var statusErr *ProviderHTTPStatusError
		if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusTooManyRequests || !res.ProviderSubmitted || calls.Load() != 1 {
			t.Fatalf("unexpected checkpoint failure result: err=%v calls=%d res=%+v", err, calls.Load(), res)
		}
		if res.WireObservation == nil || !strings.Contains(string(res.WireObservation.Content), "rate_limited") {
			t.Fatalf("checkpoint error lost WireObservation: %+v", res.WireObservation)
		}

		// Recovery retry: checkpoint was NOT marked warm, so retry checkpoints again (+cp +main = 3 calls).
		failCheckpoint = false
		res2, err2 := provider.Complete(context.Background(), largeSharedSectionRequest("ws-err", largeShared, `{"auth":"1"}`, strictSchema))
		if err2 != nil || calls.Load() != 3 || res2.Usage == nil || res2.Usage.TotalTokens != 110 {
			t.Fatalf("recovery after checkpoint failure failed: err=%v calls=%d res=%+v", err2, calls.Load(), res2)
		}
	})

	t.Run("below threshold skips checkpoint", func(t *testing.T) {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"completed","output_text":"{\"ok\":true}","usage":{"input_tokens":20,"output_tokens":2,"total_tokens":22}}`))
		}))
		defer server.Close()

		tracker := newResponsesPrefixCheckpointTracker(defaultResponsesPrefixCheckpointMinBytes, time.Minute, 16, nil)
		cfg := testAIProxyProviderConfig(server.URL)
		cfg.Capabilities.JSONSchemaResponse = true
		provider := NewHTTPProvider(cfg).withPrefixCheckpointTracker(tracker)

		smallShared := `{"workspaceId":"ws-small","shared":"tiny"}`
		_, err := provider.Complete(context.Background(), largeSharedSectionRequest("ws-small", smallShared, `{"auth":"1"}`, strictSchema))
		if err != nil || calls.Load() != 1 {
			t.Fatalf("below-threshold request err=%v calls=%d, want 1 call", err, calls.Load())
		}
	})
}

func TestBizGenerateCandidateSharesPrefixCheckpointAcrossCalls(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var wire responsesRequest
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &wire); err != nil {
			t.Error(err)
			http.Error(w, "bad", 400)
			return
		}
		var msgs []responsesInputMessage
		_ = json.Unmarshal(wire.Input, &msgs)
		w.Header().Set("Content-Type", "text/event-stream")
		if len(msgs) == 1 {
			_, _ = w.Write([]byte(`data: {"type":"response.completed","response":{"status":"completed","output_text":"{}","usage":{"input_tokens":500,"input_tokens_details":{"cached_tokens":0},"output_tokens":10,"total_tokens":510}}}` + "\n\n"))
			return
		}
		_, _ = w.Write([]byte(`data: {"type":"response.completed","response":{"status":"completed","output_text":"{}","usage":{"input_tokens":520,"input_tokens_details":{"cached_tokens":500},"output_tokens":10,"total_tokens":530}}}` + "\n\n"))
	}))
	defer server.Close()

	cfg := workorchconfig.DefaultLLMConfig()
	cfg.AIProxy.BaseURL = server.URL
	cfg.DefaultChat = workorchconfig.ProviderModelTargetConfig{ProviderID: "ai-proxy", ModelID: "model-1"}
	hub := magicevent.NewHub(16)
	ctx := context.Background()
	defer hub.Terminate(ctx)
	owner, err := New(hub, nil, Dependencies{LoadLLMConfig: func() (workorchconfig.LLMConfig, error) { return cfg, nil }})
	if err != nil {
		t.Fatal(err)
	}
	owner.prefixCheckpoints = newResponsesPrefixCheckpointTracker(32, time.Minute, 16, nil)
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	defer owner.Teardown(ctx)

	r, _ := frozenProviderFixture(t)
	r.SemanticContext.ProviderCeiling.ConfigurationRevision = TargetConfigurationRevision(cfg, r.SemanticContext.ProviderCeiling.Selection.Target)
	p, err := runtimeProviderRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	r.FrozenInput, r.FrozenInputRef, err = freezeRuntimeProviderInput(r, p)
	if err != nil {
		t.Fatal(err)
	}
	// Trigger first call (cold shared section >= 1024 bytes in fixture -> checkpoint + main = 2 calls).
	got, err := owner.GenerateCandidate(ctx, r)
	if err != nil {
		t.Fatalf("GenerateCandidate failed: %v", err)
	}
	if calls.Load() != 2 || got.Usage == nil || got.Usage.TotalTokens != 1040 || got.Audit.ContextBudget.ActualTokens != 1040 {
		t.Fatalf("unexpected calls/usage after Biz checkpoint: calls=%d got=%+v", calls.Load(), got)
	}
	if got.Usage.CacheReadTokens != 500 || !got.Usage.CacheReadTokensKnown {
		t.Fatalf("unexpected cache read tokens: %+v", got.Usage)
	}
	if err := (&llmevents.RequestRuntimeCandidateResult{
		WorkspaceID:          common.WorkspaceID(got.Audit.WorkspaceID),
		RunID:                common.RunID(got.Audit.RunID),
		Transaction:          r.Transaction,
		DocumentKind:         r.DocumentKind,
		RequestIdentity:      r.RequestIdentity,
		ExpectedDocumentHash: r.ExpectedDocument.Normalized().Hash,
		DocumentOutcome: &llmevents.RuntimeProviderDocumentOutcome{
			Framing: runtimecontract.RuntimeProviderDocumentFraming{
				Disposition:          runtimecontract.RuntimeProviderDocumentComplete,
				ExpectedDocumentHash: r.ExpectedDocument.Normalized().Hash,
				ResponseHash:         runtimecontract.StableRuntimeProviderResponseHash(got.Payload),
				ResponseBytes:        int64(len(got.Payload)),
			},
			Content: got.Payload,
		},
		Audit: providerRequestAuditView(got.Audit),
		Usage: got.Usage,
	}).Validate(); err != nil {
		t.Fatalf("result validation failed with merged checkpoint usage: %v", err)
	}

	// Second call with new PhysicalCallID shares warm checkpoint (total calls = 3).
	r.RequestIdentity.Sequence = 2
	r.RequestIdentity.PhysicalCallID = r.RequestIdentity.LogicalRequestID + ":2"
	got2, err := owner.GenerateCandidate(ctx, r)
	if err != nil {
		t.Fatalf("second GenerateCandidate failed: %v", err)
	}
	if calls.Load() != 3 || got2.Usage == nil || got2.Usage.TotalTokens != 530 {
		t.Fatalf("second call did not reuse warm checkpoint: calls=%d got2=%+v", calls.Load(), got2)
	}
}
