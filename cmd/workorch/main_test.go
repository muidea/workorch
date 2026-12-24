package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/muidea/workorch/internal/config"
)

func TestHeadlessPromptAndResume(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello from mock\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5,\"prompt_tokens_details\":{\"cached_tokens\":50}}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	ws := t.TempDir()
	sessDir := t.TempDir()
	cfg := config.Default()
	cfg.Provider.Name = "openai"
	cfg.Provider.BaseURL = srv.URL
	cfg.Provider.APIKey = "test-key"
	cfg.Provider.Model = "mock"
	cfg.SessionDir = sessDir
	cfg.PermissionMode = "read_only"

	var stdout, stderr bytes.Buffer
	if err := runHeadless(context.Background(), ws, cfg, "say hi", "", &stdout, &stderr, nil); err != nil {
		t.Fatalf("runHeadless failed: %v (stderr=%s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "hello from mock") {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}

	// Resume latest session.
	stdout.Reset()
	stderr.Reset()
	if err := runHeadless(context.Background(), ws, cfg, "follow up", "latest", &stdout, &stderr, nil); err != nil {
		t.Fatalf("runHeadless resume failed: %v (stderr=%s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "hello from mock") {
		t.Fatalf("unexpected resume stdout: %q", stdout.String())
	}
}

func TestACPSmokeViaRunACP(t *testing.T) {
	cfg := config.Default()
	cfg.SessionDir = t.TempDir()
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1}}` + "\n")
	var out bytes.Buffer
	if err := runACP(context.Background(), cfg, in, &out, io.Discard, nil); err != nil {
		t.Fatalf("runACP failed: %v", err)
	}
	var resp map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &resp); err != nil {
		t.Fatalf("invalid JSON-RPC stdout: %q (%v)", out.String(), err)
	}
	if resp["result"] == nil {
		t.Fatalf("expected initialize result, got %v", resp)
	}
}

func TestHeadlessFullAutoStillBlocksOutOfWorkspace(t *testing.T) {
	ws := t.TempDir()
	outside := filepath.Join(t.TempDir(), "escape.txt")
	var step atomic.Int32
	var toolResult string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		if step.Add(1) == 1 {
			argsJSON, _ := json.Marshal(fmt.Sprintf(`{"path":%q,"content":"nope"}`, outside))
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"function\":{\"name\":\"write_file\",\"arguments\":%s}}]},\"finish_reason\":\"tool_calls\"}]}\n\n", string(argsJSON))
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		toolResult = string(body)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"blocked as expected\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Provider.Name = "openai"
	cfg.Provider.BaseURL = srv.URL
	cfg.Provider.APIKey = "test-key"
	cfg.Provider.Model = "mock"
	cfg.SessionDir = t.TempDir()
	cfg.PermissionMode = "full_auto"

	var stdout, stderr bytes.Buffer
	if err := runHeadless(context.Background(), ws, cfg, "write outside", "", &stdout, &stderr, nil); err != nil {
		t.Fatalf("runHeadless failed: %v", err)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("expected out-of-workspace file NOT created under headless full_auto")
	}
	if !strings.Contains(toolResult, "permission denied") {
		t.Fatalf("expected permission denied fed back to model, got %s", toolResult)
	}
}
