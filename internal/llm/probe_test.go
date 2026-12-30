package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/muidea/workorch/internal/config"
)

func TestProbeProviderSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	dur, err := ProbeProvider(context.Background(), config.ProviderConfig{
		Name:    "test",
		Type:    "openai",
		BaseURL: srv.URL,
		APIKey:  "sk-test",
		Model:   "mock",
	})
	if err != nil {
		t.Fatalf("ProbeProvider failed: %v", err)
	}
	if dur < 0 {
		t.Fatalf("unexpected negative duration: %v", dur)
	}
}

func TestProbeProviderFailsWithoutRetry(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusInternalServerError} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				http.Error(w, "probe error", code)
			}))
			defer srv.Close()

			started := time.Now()
			_, err := ProbeProvider(context.Background(), config.ProviderConfig{
				Name:    "test",
				Type:    "openai",
				BaseURL: srv.URL,
				APIKey:  "sk-bad",
				Model:   "mock",
			})
			elapsed := time.Since(started)
			if err == nil {
				t.Fatalf("expected error for HTTP %d", code)
			}
			if got := hits.Load(); got != 1 {
				t.Fatalf("expected single attempt without retry for HTTP %d, got %d hits", code, got)
			}
			if elapsed > 2*time.Second {
				t.Fatalf("probe took too long (%v), expected immediate return", elapsed)
			}
		})
	}
}

func TestProbeProviderRespectsContextCancel(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := ProbeProvider(ctx, config.ProviderConfig{
		Name:    "test",
		Type:    "openai",
		BaseURL: srv.URL,
		Model:   "mock",
	})
	if err == nil {
		t.Fatal("expected context error")
	}
	if !strings.Contains(err.Error(), "deadline") && !strings.Contains(err.Error(), "cancel") {
		t.Fatalf("expected deadline/cancel error, got %v", err)
	}
}
