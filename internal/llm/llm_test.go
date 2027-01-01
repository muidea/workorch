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

	"github.com/muidea/workorch/internal/config"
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

func TestDeepSeekThinkingEffortUserIDAndBetaEndpoint(t *testing.T) {
	p := NewOpenAIChatProvider("deepseek", "https://api.deepseek.com/beta", "k", "deepseek-flash", 128000, 8192, 5*time.Second)
	if got := p.endpoint(); got != "https://api.deepseek.com/beta/chat/completions" {
		t.Fatalf("expected /beta/chat/completions, got %q", got)
	}
	p.SetChatOptions(OpenAIChatOptions{
		StrictTools: true,
		WebSearch:   true,
		ReadURL:     true,
		SafetyCheck: "high",
		AutoTitle:   true,
	})

	// Turn 1 with reasoning_effort=none disables thinking and requests title.
	origParams := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path":       map[string]any{"type": "string"},
			"start_line": map[string]any{"type": "integer"},
		},
		"required": []string{"path"},
	}
	raw, _, err := p.buildPayload(ChatRequest{
		Messages:        []Message{TextMessage(RoleUser, "hello")},
		Tools:           []ToolSpec{{Name: "read_file", Description: "read", Parameters: origParams}},
		ReasoningEffort: "none",
		PromptCacheKey:  "workorch:user/id!@#",
	})
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	thinking, _ := body["thinking"].(map[string]any)
	if thinking["type"] != "disabled" || body["reasoning_effort"] != "none" {
		t.Fatalf("expected thinking.type=disabled and reasoning_effort=none, got thinking=%v effort=%v", thinking, body["reasoning_effort"])
	}
	if _, hasPK := body["prompt_cache_key"]; hasPK {
		t.Fatalf("expected prompt_cache_key omitted for DeepSeek, got %v", body["prompt_cache_key"])
	}
	if uid, _ := body["user_id"].(string); uid != "workorch_user_id___" {
		t.Fatalf("expected sanitized user_id, got %q", uid)
	}
	if sc, _ := body["safety_check"].(map[string]any); sc["level"] != "high" {
		t.Fatalf("expected safety_check.level=high, got %v", sc)
	}
	if ti, _ := body["title"].(map[string]any); ti["enabled"] != true {
		t.Fatalf("expected title.enabled=true on first turn, got %v", ti)
	}
	toolsList, _ := body["tools"].([]any)
	if len(toolsList) != 3 {
		t.Fatalf("expected 3 tools (function + web_search + read_url), got %v", toolsList)
	}
	fn := toolsList[0].(map[string]any)["function"].(map[string]any)
	if fn["strict"] != true {
		t.Fatalf("expected strict=true on function tool, got %v", fn)
	}
	normParams := fn["parameters"].(map[string]any)
	if normParams["additionalProperties"] != false {
		t.Fatalf("expected additionalProperties=false on strict schema, got %v", normParams)
	}
	normReq := normParams["required"].([]any)
	if len(normReq) != 2 || normReq[0] != "path" || normReq[1] != "start_line" {
		t.Fatalf("expected sorted strict required=[path, start_line], got %v", normReq)
	}
	startLineType := normParams["properties"].(map[string]any)["start_line"].(map[string]any)["type"].([]any)
	if len(startLineType) != 2 || startLineType[0] != "integer" || startLineType[1] != "null" {
		t.Fatalf("expected optional start_line nullable type [integer, null], got %v", startLineType)
	}
	// Original caller schema map must not be mutated.
	if _, hasAP := origParams["additionalProperties"]; hasAP {
		t.Fatalf("normalizeStrictSchema mutated caller's original Parameters map")
	}
	if origType, ok := origParams["properties"].(map[string]any)["start_line"].(map[string]any)["type"].(string); !ok || origType != "integer" {
		t.Fatalf("normalizeStrictSchema mutated original start_line.type: %#v", origParams["properties"])
	}
	if toolsList[1].(map[string]any)["type"] != "deepseek_web_search" || toolsList[2].(map[string]any)["type"] != "deepseek_read_url" {
		t.Fatalf("expected deepseek_web_search and deepseek_read_url tools, got %v", toolsList)
	}

	// Non-DeepSeek OpenAI provider must NOT emit user_id even when UserID is set.
	oai := NewOpenAIChatProvider("openai", "https://api.openai.com/v1", "k", "gpt-4o", 128000, 8192, 5*time.Second)
	oai.SetChatOptions(OpenAIChatOptions{UserID: "tenant_42"})
	rawOAI, _, err := oai.buildPayload(ChatRequest{
		Messages:       []Message{TextMessage(RoleUser, "hi")},
		PromptCacheKey: "pk-1",
		UserID:         "req-user",
	})
	if err != nil {
		t.Fatal(err)
	}
	var oaiBody map[string]any
	if err := json.Unmarshal(rawOAI, &oaiBody); err != nil {
		t.Fatal(err)
	}
	if _, hasUID := oaiBody["user_id"]; hasUID {
		t.Fatalf("expected user_id omitted on non-DeepSeek OpenAI endpoint, got %v", oaiBody["user_id"])
	}
	if oaiBody["prompt_cache_key"] != "pk-1" {
		t.Fatalf("expected prompt_cache_key preserved on OpenAI endpoint, got %v", oaiBody["prompt_cache_key"])
	}

	// Turn 2 with reasoning_effort=max enables thinking and does not auto-request title.
	raw2, _, err := p.buildPayload(ChatRequest{
		Messages: []Message{
			TextMessage(RoleUser, "q1"),
			{Role: RoleAssistant, Content: []ContentBlock{{Type: "tool_use", ToolCallID: "c1", ToolName: "read_file", Arguments: `{}`}}},
		},
		ReasoningEffort: "max",
	})
	if err != nil {
		t.Fatal(err)
	}
	var body2 map[string]any
	if err := json.Unmarshal(raw2, &body2); err != nil {
		t.Fatal(err)
	}
	thinking2, _ := body2["thinking"].(map[string]any)
	if thinking2["type"] != "enabled" || body2["reasoning_effort"] != "max" {
		t.Fatalf("expected thinking.type=enabled and reasoning_effort=max, got thinking=%v effort=%v", thinking2, body2["reasoning_effort"])
	}
	if _, hasTitle := body2["title"]; hasTitle {
		t.Fatalf("expected title omitted on turn > 1")
	}
	asstMsg := body2["messages"].([]any)[1].(map[string]any)
	if contentVal, exists := asstMsg["content"]; !exists || contentVal != "" {
		t.Fatalf("expected assistant content=\"\" present even for tool-only message, got exists=%v val=%v", exists, contentVal)
	}
}

func TestDeepSeekFinishReasonRetryAndRefusal(t *testing.T) {
	// 1. insufficient_system_resource before visible output retries cleanly and parses reasoning_tokens + server_tool_use.
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"think\"},\"finish_reason\":\"insufficient_system_resource\"}]}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"recovered\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":30,\"prompt_cache_hit_tokens\":80,\"completion_tokens_details\":{\"reasoning_tokens\":12},\"server_tool_use\":{\"tool_search\":2,\"tool_fetch\":1,\"tool_image_search\":3}}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	p := NewOpenAIChatProvider("deepseek", srv.URL, "k", "deepseek-flash", 128000, 1024, 5*time.Second)
	p.retry = RetryPolicy{Backoffs: []time.Duration{time.Millisecond}, Budget: time.Second}
	msg, usage, err := p.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "hi")}}, nil)
	if err != nil {
		t.Fatalf("expected retry success, got %v", err)
	}
	if attempts.Load() != 2 || msg.PlainText() != "recovered" {
		t.Fatalf("unexpected retry outcome: attempts=%d text=%q", attempts.Load(), msg.PlainText())
	}
	if usage.ReasoningTokens != 12 || usage.ServerToolSearch != 2 || usage.ServerToolFetch != 1 || usage.ServerToolImageSearch != 3 {
		t.Fatalf("unexpected DeepSeek usage details: %+v", usage)
	}

	// 2. aborted after visible output must return an error instead of silent end_turn.
	srvAbort := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"aborted\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srvAbort.Close()
	pAbort := NewOpenAIChatProvider("deepseek", srvAbort.URL, "k", "deepseek-flash", 128000, 1024, 5*time.Second)
	pAbort.retry = RetryPolicy{Backoffs: []time.Duration{time.Millisecond}, Budget: time.Second}
	if _, _, err := pAbort.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "hi")}}, func(StreamChunk) error { return nil }); err == nil {
		t.Fatalf("expected error on finish_reason=aborted after visible output")
	}

	// 3. content_filter / delta.refusal maps to stopReason="refusal".
	srvRefusal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"refusal\":\"image blocked by safety\"},\"finish_reason\":\"content_filter\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srvRefusal.Close()
	pRefusal := NewOpenAIChatProvider("deepseek", srvRefusal.URL, "k", "deepseek-flash", 128000, 1024, 5*time.Second)
	var stop string
	refMsg, _, err := pRefusal.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "hi")}}, func(c StreamChunk) error {
		if c.StopReason != "" {
			stop = c.StopReason
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected refusal error: %v", err)
	}
	if stop != "refusal" || refMsg.Refusal != "image blocked by safety" || refMsg.PlainText() != "image blocked by safety" {
		t.Fatalf("unexpected refusal result: stop=%q msg=%+v", stop, refMsg)
	}
}

func TestDeepSeekServerToolCallsVerbatimPassback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"server_tool_event\":{\"type\":\"search\",\"query\":\"golang\"}}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"answer\",\"title\":\"Go Search\",\"annotations\":[{\"url\":\"https://go.dev\"}],\"server_tool_calls\":[{\"id\":\"stc_1\",\"type\":\"deepseek_web_search\",\"raw_flag\":123}]},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	p := NewOpenAIChatProvider("deepseek", srv.URL, "k", "deepseek-flash", 128000, 1024, 5*time.Second)
	var sawEvent bool
	var sawTitle string
	msg, _, err := p.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "search")}}, func(c StreamChunk) error {
		if len(c.ServerToolEvent) > 0 {
			sawEvent = true
		}
		if c.Title != "" {
			sawTitle = c.Title
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !sawEvent || sawTitle != "Go Search" || msg.Title != "Go Search" || len(msg.Annotations) != 1 || len(msg.ServerToolCalls) != 1 {
		t.Fatalf("missing server tool fields: sawEvent=%v sawTitle=%q msg=%+v", sawEvent, sawTitle, msg)
	}

	rawNext, _, err := p.buildPayload(ChatRequest{
		Messages: []Message{
			TextMessage(RoleUser, "search"),
			*msg,
			TextMessage(RoleUser, "follow up"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawNext), `"server_tool_calls":[{"id":"stc_1","type":"deepseek_web_search","raw_flag":123}]`) {
		t.Fatalf("expected verbatim server_tool_calls passback, got %s", string(rawNext))
	}
}

func TestMultimodalImageSerializationAcrossProviders(t *testing.T) {
	imgMsg := Message{
		Role: RoleUser,
		Content: []ContentBlock{
			{Type: "text", Text: "inspect"},
			{Type: "image", MIMEType: "image/png", ImageData: "AAAA", ImageDetail: "low"},
			{Type: "file", FileID: "file-api-1", FileData: "data:image/png;base64,BBBB"}, // mutual exclusion: skipped
			{Type: "file", FileID: "file-api-2"},
		},
	}
	toolImgMsg := Message{
		Role: RoleTool,
		Content: []ContentBlock{
			{Type: "tool_result", ToolCallID: "t1", ToolName: "shot", Text: "captured", MIMEType: "image/jpeg", ImageData: "CCCC"},
		},
	}

	// OpenAI Chat
	cp := NewOpenAIChatProvider("deepseek", "https://api.deepseek.com/v1", "k", "deepseek-flash", 128000, 1024, 5*time.Second)
	rawChat, _, err := cp.buildPayload(ChatRequest{Messages: []Message{TextMessage(RoleUser, "plain"), imgMsg, toolImgMsg}})
	if err != nil {
		t.Fatal(err)
	}
	var chatBody map[string]any
	if err := json.Unmarshal(rawChat, &chatBody); err != nil {
		t.Fatal(err)
	}
	chatMsgs := chatBody["messages"].([]any)
	if _, isStr := chatMsgs[0].(map[string]any)["content"].(string); !isStr {
		t.Fatalf("expected text-only user message serialized as string, got %T", chatMsgs[0].(map[string]any)["content"])
	}
	parts := chatMsgs[1].(map[string]any)["content"].([]any)
	if len(parts) != 3 { // text + image_url + file-api-2 (conflicting file skipped)
		t.Fatalf("expected 3 content parts (mutual exclusion enforced), got %+v", parts)
	}
	toolParts := chatMsgs[2].(map[string]any)["content"].([]any)
	if len(toolParts) != 2 || toolParts[1].(map[string]any)["type"] != "image_url" {
		t.Fatalf("expected tool message multimodal content parts, got %+v", toolParts)
	}

	// OpenAI Responses
	rp := NewOpenAIResponsesProvider("openai-responses", "https://api.openai.com/v1", "k", "gpt-4o", 128000, 1024, 5*time.Second)
	rawResp, _, err := rp.buildPayload(ChatRequest{Messages: []Message{imgMsg}})
	if err != nil || !strings.Contains(string(rawResp), `"type":"input_image"`) || !strings.Contains(string(rawResp), `data:image/png;base64,AAAA`) {
		t.Fatalf("unexpected responses multimodal payload: err=%v body=%s", err, string(rawResp))
	}

	// Anthropic
	ap := NewAnthropicProvider("anthropic", "https://api.anthropic.com", "k", "claude-sonnet-4", 128000, 1024, 5*time.Second)
	rawAnth, _, err := ap.buildPayload(ChatRequest{Messages: []Message{imgMsg}})
	if err != nil || !strings.Contains(string(rawAnth), `"type":"base64"`) || !strings.Contains(string(rawAnth), `"media_type":"image/png"`) {
		t.Fatalf("unexpected anthropic multimodal payload: err=%v body=%s", err, string(rawAnth))
	}

	// Gemini
	gp := NewGeminiProvider("gemini", "https://generativelanguage.googleapis.com", "k", "gemini-2.5-pro", 128000, 1024, 5*time.Second)
	rawGem, _, err := gp.buildPayload(ChatRequest{Messages: []Message{imgMsg}})
	if err != nil || !strings.Contains(string(rawGem), `"inlineData"`) || !strings.Contains(string(rawGem), `"mimeType":"image/png"`) {
		t.Fatalf("unexpected gemini multimodal payload: err=%v body=%s", err, string(rawGem))
	}
}

func TestCustomAliasWithDeepSeekTypeUsesDeepSeekProtocol(t *testing.T) {
	t.Setenv("ALIAS_DS_KEY", "sk-alias-ds")
	p := NewProvider(config.ProviderConfig{
		Name:    "corp-gateway",
		Type:    "deepseek",
		BaseURL: "https://internal.proxy.local/beta",
		APIKey:  "${ALIAS_DS_KEY}",
		Model:   "deepseek-flash",
	})
	chat, ok := p.(*OpenAIChatProvider)
	if !ok {
		t.Fatalf("expected *OpenAIChatProvider, got %T", p)
	}
	if chat.Name() != "corp-gateway" || !chat.isDeepSeek() || chat.apiKey != "sk-alias-ds" {
		t.Fatalf("expected alias preserved, DeepSeek protocol enabled, and env key expanded: name=%s isDS=%v", chat.Name(), chat.isDeepSeek())
	}
	if got := chat.endpoint(); got != "https://internal.proxy.local/beta/chat/completions" {
		t.Fatalf("unexpected beta endpoint: %q", got)
	}
}

func TestOpenAIResponsesRoutesThroughProxyWithoutLocalDNS(t *testing.T) {
	var seenURI atomic.Value
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenURI.Store(r.RequestURI)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"proxied-ok\"}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n")
	}))
	defer proxySrv.Close()

	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	t.Setenv("HTTP_PROXY", proxySrv.URL)

	p := NewOpenAIResponsesProvider("openai-responses", "http://api.example.invalid/v1", "k", "mock", 128000, 1024, 5*time.Second)
	msg, _, err := p.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "hi")}}, nil)
	if err != nil {
		t.Fatalf("expected HTTP_PROXY routing without local DNS lookup, got %v", err)
	}
	if got, _ := seenURI.Load().(string); !strings.Contains(got, "http://api.example.invalid/v1/responses") || msg.PlainText() != "proxied-ok" {
		t.Fatalf("unexpected proxy result: uri=%q msg=%q", got, msg.PlainText())
	}

	// Verify ALL_PROXY fallback also routes the request without local DNS resolution.
	seenURI.Store("")
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("ALL_PROXY", proxySrv.URL)
	msg2, _, err := p.Stream(context.Background(), ChatRequest{Messages: []Message{TextMessage(RoleUser, "hi again")}}, nil)
	if err != nil {
		t.Fatalf("expected ALL_PROXY routing without local DNS lookup, got %v", err)
	}
	if got, _ := seenURI.Load().(string); !strings.Contains(got, "http://api.example.invalid/v1/responses") || msg2.PlainText() != "proxied-ok" {
		t.Fatalf("unexpected ALL_PROXY result: uri=%q msg=%q", got, msg2.PlainText())
	}
}
