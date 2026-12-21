package shell

import (
	"context"
	"testing"
	"time"
)

func TestGitCommandOutputCancelsPromptlyOnExpiredContext(t *testing.T) {
	dir := t.TempDir()
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	start := time.Now()
	if out := gitCommandOutput(expired, dir, "status"); out != "" {
		t.Fatalf("expected empty output on expired ctx, got %q", out)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("expired gitCommandOutput took too long: %s", elapsed)
	}
}
