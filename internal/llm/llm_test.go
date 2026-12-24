package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOpenAIChatStreamToolCallsAndCacheUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"plan \"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi \"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{\\\"path\\\":\"}}]}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\\\"a.go\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":42,\"prompt_tokens_details\":{\"cached_tokens\":800}}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	p := NewOpenAIChatProvider("openai", srv.URL, "k", "m", 128000, 1024, 5*time.Second)
	var text, think strings.Builder
	msg, usage, err := p.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "go")}}, func(c StreamChunk) error {
		text.WriteString(c.TextDelta)
		think.WriteString(c.ThinkingDelta)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if think.String() != "plan " || text.String() != "hi " {
		t.Fatalf("unexpected deltas think=%q text=%q", think.String(), text.String())
	}
	if usage.InputTokens != 1000 || usage.CachedInputTokens != 800 || usage.OutputTokens != 42 {
		t.Fatalf("unexpected usage: %+v", usage)
	}
	uses := msg.ToolUses()
	if len(uses) != 1 || uses[0].ToolCallID != "call_1" || uses[0].ToolName != "read_file" || uses[0].Arguments != `{"path":"a.go"}` {
		t.Fatalf("unexpected tool uses: %+v", uses)
	}
}

func TestOpenAIResponsesStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"think\"}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.output_item.added\",\"item\":{\"id\":\"fc1\",\"type\":\"function_call\",\"call_id\":\"c1\",\"name\":\"glob\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.function_call_arguments.delta\",\"item_id\":\"fc1\",\"delta\":\"{\\\"pattern\\\":\\\"*.go\\\"}\"}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":500,\"output_tokens\":20,\"input_tokens_details\":{\"cached_tokens\":300}}}}\n\n")
	}))
	defer srv.Close()

	p := NewOpenAIResponsesProvider("openai-responses", srv.URL, "k", "m", 128000, 1024, 5*time.Second)
	msg, usage, err := p.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "go")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if usage.CachedInputTokens != 300 || msg.PlainText() != "ok" || len(msg.ToolUses()) != 1 {
		t.Fatalf("unexpected responses result: msg=%+v usage=%+v", msg, usage)
	}
}

func TestAnthropicStreamAndCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":100,\"cache_read_input_tokens\":900,\"output_tokens\":1}}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"tool_use\",\"id\":\"tu_1\",\"name\":\"grep\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"pattern\\\":\\\"foo\\\"}\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"output_tokens\":55}}\n\n")
	}))
	defer srv.Close()

	p := NewAnthropicProvider("anthropic", srv.URL, "k", "claude", 200000, 1024, 5*time.Second)
	msg, usage, err := p.Stream(context.Background(), ChatRequest{SystemPrompt: "sys", Messages: []Message{TextMessage(RoleUser, "go")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if usage.InputTokens != 1000 || usage.CachedInputTokens != 900 || usage.OutputTokens != 55 {
		t.Fatalf("unexpected usage: %+v", usage)
	}
	if msg.PlainText() != "hello" || len(msg.ToolUses()) != 1 {
		t.Fatalf("unexpected message: %+v", msg)
	}
}

func TestGeminiStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"done\"},{\"functionCall\":{\"name\":\"glob\",\"args\":{\"pattern\":\"*\"}}}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":400,\"cachedContentTokenCount\":200,\"candidatesTokenCount\":10}}\n\n")
	}))
	defer srv.Close()

	p := NewGeminiProvider("gemini", srv.URL, "k", "gemini-2.5", 1000000, 1024, 5*time.Second)
	msg, usage, err := p.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "go")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if usage.CachedInputTokens != 200 || msg.PlainText() != "done" || len(msg.ToolUses()) != 1 {
		t.Fatalf("unexpected gemini result: msg=%+v usage=%+v", msg, usage)
	}
}

func TestRetryAndDiagnosticStore(t *testing.T) {
	diagDir := t.TempDir()
	orig := DiagnosticDir
	DiagnosticDir = func() string { return diagDir }
	defer func() { DiagnosticDir = orig }()

	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"error":{"message":"rate limited"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"recovered\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	p := NewOpenAIChatProvider("openai", srv.URL, "k", "m", 128000, 1024, 5*time.Second)
	p.retry = RetryPolicy{Backoffs: []time.Duration{5 * time.Millisecond, 5 * time.Millisecond, 5 * time.Millisecond}, Budget: time.Second}
	msg, _, err := p.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "go")}}, nil)
	if err != nil {
		t.Fatalf("expected retry recovery, got %v", err)
	}
	if msg.PlainText() != "recovered" || attempts.Load() != 3 {
		t.Fatalf("unexpected retry outcome: text=%q attempts=%d", msg.PlainText(), attempts.Load())
	}

	// Non-retryable 400 returns immediately and writes 0600 diagnostic file.
	srv400 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"bad request payload"}}`)
	}))
	defer srv400.Close()
	p400 := NewOpenAIChatProvider("openai", srv400.URL, "k", "m", 128000, 1024, 5*time.Second)
	p400.retry = RetryPolicy{Backoffs: []time.Duration{5 * time.Millisecond}, Budget: time.Second}
	_, _, err = p400.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "go")}}, nil)
	var httpErr *HTTPStatusError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != 400 || httpErr.DiagnosticPath == "" {
		t.Fatalf("expected HTTPStatusError 400 with diagnostic path, got %v", err)
	}
	info, statErr := os.Stat(httpErr.DiagnosticPath)
	if statErr != nil {
		t.Fatal(statErr)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("expected diagnostic perm 0600, got %o", perm)
		}
	}
}

func TestStreamIdleTimeoutAndActiveHeartbeat(t *testing.T) {
	// Active stream sending chunks every 40ms with a 120ms idle timeout must complete
	// even though total duration (>160ms) exceeds idleTimeout.
	slowOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < 4; i++ {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"%d\"}}]}\n\n", i)
			if fl != nil {
				fl.Flush()
			}
			time.Sleep(45 * time.Millisecond)
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer slowOK.Close()

	pOK := NewOpenAIChatProvider("openai", slowOK.URL, "k", "m", 128000, 1024, 120*time.Millisecond)
	pOK.retry = RetryPolicy{Backoffs: []time.Duration{5 * time.Millisecond}, Budget: time.Second}
	msg, _, err := pOK.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "go")}}, nil)
	if err != nil || msg.PlainText() != "0123" {
		t.Fatalf("active stream should not idle-timeout: msg=%+v err=%v", msg, err)
	}

	// Stalled stream must trigger StreamDropError with idle timeout.
	stalled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"part\"}}]}\n\n")
		if fl != nil {
			fl.Flush()
		}
		<-r.Context().Done()
	}))
	defer stalled.Close()

	pStall := NewOpenAIChatProvider("openai", stalled.URL, "k", "m", 128000, 1024, 80*time.Millisecond)
	pStall.retry = RetryPolicy{Backoffs: []time.Duration{5 * time.Millisecond}, Budget: 500 * time.Millisecond}
	_, _, err = pStall.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "go")}}, nil)
	var dropErr *StreamDropError
	if !errors.As(err, &dropErr) || !errors.Is(dropErr, errStreamIdleTimeout) {
		t.Fatalf("expected StreamDropError(errStreamIdleTimeout), got %v", err)
	}
}

func TestAnthropicThinkingSignatureRoundTrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":10,\"output_tokens\":1}}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"hmm\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"sig_abc\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"text\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":5}}\n\n")
	}))
	defer srv.Close()

	p := NewAnthropicProvider("anthropic", srv.URL, "k", "claude", 200000, 1024, 5*time.Second)
	msg, _, err := p.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "hi")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.Content) != 2 || msg.Content[0].Type != "thinking" || msg.Content[0].Signature != "sig_abc" {
		t.Fatalf("expected thinking signature captured, got %+v", msg.Content)
	}

	// Verify buildPayload keeps signed thinking and drops unsigned thinking.
	raw, _, err := p.buildPayload(ChatRequest{
		Messages: []Message{
			{Role: RoleAssistant, Content: []ContentBlock{
				{Type: "thinking", Text: "unsigned"},
				{Type: "thinking", Text: "signed", Signature: "sig_xyz"},
				{Type: "text", Text: "done"},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	if strings.Contains(body, `"unsigned"`) || !strings.Contains(body, `"sig_xyz"`) {
		t.Fatalf("unexpected anthropic payload: %s", body)
	}
}

func TestNoRetryAfterPartialDeltaAndEmptyEOFRetries(t *testing.T) {
	// 1. After emitting a text delta, a stream error must NOT retry.
	var partialAttempts atomic.Int32
	srvPartial := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		partialAttempts.Add(1)
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"half \"}}]}\n\n")
		if fl != nil {
			fl.Flush()
		}
		fmt.Fprint(w, "data: {bad json\n\n")
	}))
	defer srvPartial.Close()

	p := NewOpenAIChatProvider("openai", srvPartial.URL, "k", "m", 128000, 1024, 5*time.Second)
	p.retry = RetryPolicy{Backoffs: []time.Duration{5 * time.Millisecond, 5 * time.Millisecond}, Budget: time.Second}
	_, _, err := p.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "go")}}, func(StreamChunk) error { return nil })
	if err == nil || partialAttempts.Load() != 1 {
		t.Fatalf("expected single attempt when drop happens after delta, attempts=%d err=%v", partialAttempts.Load(), err)
	}

	// 2. Empty 200 EOF on Anthropic retries and recovers.
	var emptyAnthropicAttempts atomic.Int32
	srvAnt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if emptyAnthropicAttempts.Add(1) == 1 {
			return
		}
		fmt.Fprint(w, "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\n")
	}))
	defer srvAnt.Close()

	pa := NewAnthropicProvider("anthropic", srvAnt.URL, "k", "claude", 200000, 1024, 5*time.Second)
	pa.retry = RetryPolicy{Backoffs: []time.Duration{5 * time.Millisecond}, Budget: time.Second}
	msg, _, err := pa.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "go")}}, nil)
	if err != nil || msg.PlainText() != "ok" || emptyAnthropicAttempts.Load() != 2 {
		t.Fatalf("expected anthropic empty EOF retry recovery, attempts=%d msg=%+v err=%v", emptyAnthropicAttempts.Load(), msg, err)
	}

	// 3. Empty 200 EOF on Gemini retries and recovers.
	var emptyGemAttempts atomic.Int32
	srvGem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if emptyGemAttempts.Add(1) == 1 {
			return
		}
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"gem-ok\"}]},\"finishReason\":\"STOP\"}]}\n\n")
	}))
	defer srvGem.Close()

	pg := NewGeminiProvider("gemini", srvGem.URL, "k", "gemini", 1000000, 1024, 5*time.Second)
	pg.retry = RetryPolicy{Backoffs: []time.Duration{5 * time.Millisecond}, Budget: time.Second}
	msg, _, err = pg.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "go")}}, nil)
	if err != nil || msg.PlainText() != "gem-ok" || emptyGemAttempts.Load() != 2 {
		t.Fatalf("expected gemini empty EOF retry recovery, attempts=%d msg=%+v err=%v", emptyGemAttempts.Load(), msg, err)
	}
}

func TestThinkingOnlyDropRetriesWithResetAndResponsesFallbacks(t *testing.T) {
	// 1. Thinking-only stream interrupted by unexpected EOF must retry and emit ResetThinking.
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		if attempts.Add(1) == 1 {
			fmt.Fprint(w, "data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"stale thought \"}\n\n")
			if fl != nil {
				fl.Flush()
			}
			// Simulate abrupt stream failure mid-thinking.
			fmt.Fprint(w, "data: {\"type\":\"response.failed\",\"error\":{\"message\":\"eof\"}}\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"fresh thought\"}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"final answer\"}]}],\"usage\":{\"input_tokens\":10,\"output_tokens\":5}}}\n\n")
	}))
	defer srv.Close()

	p := NewOpenAIResponsesProvider("openai-responses", srv.URL, "k", "deepseek-flash", 128000, 1024, 5*time.Second)
	p.retry = RetryPolicy{Backoffs: []time.Duration{5 * time.Millisecond}, Budget: time.Second}

	var thinkBuf string
	var sawReset bool
	msg, usage, err := p.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "hi")}}, func(c StreamChunk) error {
		if c.ResetThinking {
			sawReset = true
			thinkBuf = ""
		}
		thinkBuf += c.ThinkingDelta
		return nil
	})
	if err != nil {
		t.Fatalf("expected thinking-only drop to retry and succeed, got %v", err)
	}
	if attempts.Load() != 2 || !sawReset || thinkBuf != "fresh thought" {
		t.Fatalf("unexpected retry behavior: attempts=%d sawReset=%v think=%q", attempts.Load(), sawReset, thinkBuf)
	}
	if msg.PlainText() != "final answer" || usage.InputTokens != 10 {
		t.Fatalf("expected response.completed output fallback, got msg=%+v usage=%+v", msg, usage)
	}

	// 2. response.output_item.done fallback populates function_call even without output_item.added.
	srvDone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"id\":\"fc_9\",\"type\":\"function_call\",\"call_id\":\"call_9\",\"name\":\"shell\",\"arguments\":\"{\\\"command\\\":\\\"ls\\\"}\"}}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n")
	}))
	defer srvDone.Close()

	pd := NewOpenAIResponsesProvider("openai-responses", srvDone.URL, "k", "deepseek-flash", 128000, 1024, 5*time.Second)
	msg, _, err = pd.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "ls")}}, nil)
	if err != nil {
		t.Fatalf("output_item.done fallback failed: %v", err)
	}
	uses := msg.ToolUses()
	if len(uses) != 1 || uses[0].ToolCallID != "call_9" || uses[0].ToolName != "shell" || uses[0].Arguments != `{"command":"ls"}` {
		t.Fatalf("unexpected tool uses from output_item.done: %+v", uses)
	}
}

func TestAnthropicCacheControlBreakpoints(t *testing.T) {
	p := NewAnthropicProvider("anthropic", "https://api.anthropic.com", "k", "claude-sonnet-4", 200000, 1024, 5*time.Second)

	hasEphemeral := func(m map[string]any) bool {
		cc, ok := m["cache_control"].(map[string]any)
		return ok && cc["type"] == "ephemeral"
	}

	cases := []struct {
		name string
		msgs []Message
	}{
		{
			name: "user-last",
			msgs: []Message{TextMessage(RoleUser, "hello")},
		},
		{
			name: "tool-result-last",
			msgs: []Message{
				TextMessage(RoleUser, "read"),
				{Role: RoleAssistant, Content: []ContentBlock{{Type: "tool_use", ToolCallID: "t1", ToolName: "read_file", Arguments: `{"path":"a.go"}`}}},
				{Role: RoleTool, Content: []ContentBlock{
					{Type: "tool_result", ToolCallID: "t1", Text: "package a"},
					{Type: "tool_result", ToolCallID: "t2", Text: "package b"},
				}},
			},
		},
	}

	for _, tc := range cases {
		raw, _, err := p.buildPayload(ChatRequest{
			SystemPrompt: "sys prompt",
			Tools: []ToolSpec{
				{Name: "a", Parameters: map[string]any{"type": "object"}},
				{Name: "b", Parameters: map[string]any{"type": "object"}},
			},
			Messages: tc.msgs,
		})
		if err != nil {
			t.Fatalf("%s: buildPayload failed: %v", tc.name, err)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("%s: unmarshal failed: %v", tc.name, err)
		}
		sysBlocks := body["system"].([]any)
		if !hasEphemeral(sysBlocks[0].(map[string]any)) {
			t.Fatalf("%s: expected cache_control on system block", tc.name)
		}
		tools := body["tools"].([]any)
		if hasEphemeral(tools[0].(map[string]any)) || !hasEphemeral(tools[1].(map[string]any)) {
			t.Fatalf("%s: expected cache_control only on last tool", tc.name)
		}
		msgs := body["messages"].([]any)
		lastMsg := msgs[len(msgs)-1].(map[string]any)
		content := lastMsg["content"].([]any)
		if !hasEphemeral(content[len(content)-1].(map[string]any)) {
			t.Fatalf("%s: expected cache_control on last content block of last message", tc.name)
		}
		if len(content) > 1 && hasEphemeral(content[0].(map[string]any)) {
			t.Fatalf("%s: expected cache_control only on last block of last message", tc.name)
		}
	}

	// Merging consecutive tool_result + user messages into one user turn (compact path).
	rawMerged, _, err := p.buildPayload(ChatRequest{
		Messages: []Message{
			TextMessage(RoleUser, "start"),
			{Role: RoleAssistant, Content: []ContentBlock{{Type: "tool_use", ToolCallID: "t1", ToolName: "read_file", Arguments: `{}`}}},
			{Role: RoleTool, Content: []ContentBlock{{Type: "tool_result", ToolCallID: "t1", Text: "ok"}}},
			TextMessage(RoleUser, "summarize"),
		},
	})
	if err != nil {
		t.Fatalf("anthropic merge buildPayload failed: %v", err)
	}
	var mergedBody map[string]any
	if err := json.Unmarshal(rawMerged, &mergedBody); err != nil {
		t.Fatalf("anthropic merge unmarshal failed: %v", err)
	}
	mMsgs := mergedBody["messages"].([]any)
	if len(mMsgs) != 3 {
		t.Fatalf("expected 3 alternating messages after merging tool+user, got %d: %+v", len(mMsgs), mMsgs)
	}
	lastContent := mMsgs[2].(map[string]any)["content"].([]any)
	if len(lastContent) != 2 || !hasEphemeral(lastContent[1].(map[string]any)) {
		t.Fatalf("expected merged user message with 2 blocks and ephemeral on last, got %+v", lastContent)
	}

	// Skip thinking and empty text blocks when placing tail cache_control.
	rawSkip, _, err := p.buildPayload(ChatRequest{
		Messages: []Message{
			TextMessage(RoleUser, "hello"),
			{Role: RoleAssistant, Content: []ContentBlock{
				{Type: "text", Text: "answer"},
				{Type: "thinking", Text: "thought", Signature: "sig"},
				{Type: "text", Text: ""},
			}},
		},
	})
	if err != nil {
		t.Fatalf("anthropic skip buildPayload failed: %v", err)
	}
	var skipBody map[string]any
	if err := json.Unmarshal(rawSkip, &skipBody); err != nil {
		t.Fatalf("anthropic skip unmarshal failed: %v", err)
	}
	sMsgs := skipBody["messages"].([]any)
	aContent := sMsgs[1].(map[string]any)["content"].([]any)
	if !hasEphemeral(aContent[0].(map[string]any)) {
		t.Fatalf("expected cache_control on non-empty text block, got %+v", aContent)
	}
	if hasEphemeral(aContent[1].(map[string]any)) || hasEphemeral(aContent[2].(map[string]any)) {
		t.Fatalf("expected thinking/empty text blocks skipped for cache_control, got %+v", aContent)
	}
}

func TestGeminiMergesAdjacentUserTurns(t *testing.T) {
	p := NewGeminiProvider("gemini", "https://generativelanguage.googleapis.com", "k", "gemini-2.5-pro", 1000000, 1024, 5*time.Second)
	raw, _, err := p.buildPayload(ChatRequest{
		Messages: []Message{
			TextMessage(RoleUser, "start"),
			{Role: RoleAssistant, Content: []ContentBlock{{Type: "tool_use", ToolCallID: "t1", ToolName: "read_file", Arguments: `{}`}}},
			{Role: RoleTool, Content: []ContentBlock{{Type: "tool_result", ToolCallID: "t1", ToolName: "read_file", Text: "ok"}}},
			TextMessage(RoleUser, "summarize"),
		},
	})
	if err != nil {
		t.Fatalf("gemini buildPayload failed: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("gemini unmarshal failed: %v", err)
	}
	contents := body["contents"].([]any)
	if len(contents) != 3 {
		t.Fatalf("expected 3 alternating contents after merging tool+user, got %d: %+v", len(contents), contents)
	}
	last := contents[2].(map[string]any)
	parts := last["parts"].([]any)
	if last["role"] != "user" || len(parts) != 2 {
		t.Fatalf("expected merged user content with 2 parts, got %+v", last)
	}
}
