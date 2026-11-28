package llm

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	llmruntime "github.com/muidea/workorch/internal/modules/blocks/llm/biz/runtime"
	llmevents "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/events"
	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type retryAfterCandidateProviderFunc func(context.Context, llmmodels.RuntimeCandidateRequest) (llmmodels.RuntimeCandidateGenerationResult, error)

func (f retryAfterCandidateProviderFunc) GenerateCandidate(ctx context.Context, req llmmodels.RuntimeCandidateRequest) (llmmodels.RuntimeCandidateGenerationResult, error) {
	return f(ctx, req)
}

func TestParseProviderRetryAfterHeadersBodyAndClamping(t *testing.T) {
	now := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)

	tests := []struct {
		name   string
		header http.Header
		body   []byte
		want   time.Duration
	}{
		{
			name:   "rfc9110_integer_seconds",
			header: http.Header{"Retry-After": []string{"45"}},
			want:   45 * time.Second,
		},
		{
			name:   "rfc9110_fractional_seconds_ceiled",
			header: http.Header{"Retry-After": []string{"1.2"}},
			want:   2 * time.Second,
		},
		{
			name:   "rfc9110_zero_seconds_does_not_fallthrough_to_body",
			header: http.Header{"Retry-After": []string{"0"}, "Retry-After-Ms": []string{"9000"}},
			body:   []byte(`{"retry_after": 30}`),
			want:   0,
		},
		{
			name:   "rfc9110_http_date_future",
			header: http.Header{"Retry-After": []string{now.Add(90 * time.Second).Format(http.TimeFormat)}},
			want:   90 * time.Second,
		},
		{
			name:   "rfc9110_http_date_past",
			header: http.Header{"Retry-After": []string{now.Add(-30 * time.Second).Format(http.TimeFormat)}},
			want:   0,
		},
		{
			name:   "header_priority_over_body_and_ms",
			header: http.Header{"Retry-After": []string{"12"}, "Retry-After-Ms": []string{"8000"}},
			body:   []byte(`{"retry_after": 99}`),
			want:   12 * time.Second,
		},
		{
			name:   "retry_after_ms_header",
			header: http.Header{"Retry-After-Ms": []string{"1500"}},
			body:   []byte(`{"retry_after": 99}`),
			want:   1500 * time.Millisecond,
		},
		{
			name: "body_top_level_retry_after",
			body: []byte(`{"retry_after": 27}`),
			want: 27 * time.Second,
		},
		{
			name: "body_nested_error_retry_after_seconds",
			body: []byte(`{"error":{"type":"rate_limit","retry_after_seconds":"19"}}`),
			want: 19 * time.Second,
		},
		{
			name: "body_nested_error_resets_in_seconds",
			body: []byte(`{"error":{"resets_in_seconds": 33.4}}`),
			want: 34 * time.Second,
		},
		{
			name: "body_resets_at_rfc3339",
			body: []byte(fmt.Sprintf(`{"error":{"resets_at":%q}}`, now.Add(2*time.Minute).Format(time.RFC3339))),
			want: 2 * time.Minute,
		},
		{
			name: "body_resets_at_unix_seconds",
			body: []byte(fmt.Sprintf(`{"resets_at": %d}`, now.Add(75*time.Second).Unix())),
			want: 75 * time.Second,
		},
		{
			name:   "negative_or_nan_or_invalid_ignored",
			header: http.Header{"Retry-After": []string{"-5"}},
			body:   []byte(`{"retry_after":"not-a-num"}`),
			want:   0,
		},
		{
			name: "huge_seconds_clamped_without_overflow",
			body: []byte(fmt.Sprintf(`{"retry_after": %g}`, float64(1e20))),
			want: maxProviderRetryAfterClamp,
		},
		{
			name:   "inf_header_ignored",
			header: http.Header{"Retry-After": []string{"+Inf"}},
			want:   0,
		},
		{
			name: "body_exceeding_64kib_ignored",
			body: []byte(`{"retry_after":12,"pad":"` + strings.Repeat("x", maxProviderRetryAfterBodyBytes) + `"}`),
			want: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseProviderRetryAfter(tc.header, tc.body, now); got != tc.want {
				t.Fatalf("parseProviderRetryAfter() = %v, want %v", got, tc.want)
			}
		})
	}
	if got := clampPositiveRetryAfterSeconds(math.NaN()); got != 0 {
		t.Fatalf("NaN clamped to %v, want 0", got)
	}
	if err := (&ProviderHTTPStatusError{StatusCode: 429, RetryAfter: 1500 * time.Millisecond}); err.RuntimeProviderRetryAfterSeconds() != 2 {
		t.Fatalf("RuntimeProviderRetryAfterSeconds = %d, want 2", err.RuntimeProviderRetryAfterSeconds())
	}
}

func TestHTTPProviderRetryAfterAcrossCompleteStreamAndEmbed(t *testing.T) {
	const rawSecretMarker = "sk-secret-raw-upstream-token-must-never-leak"

	for _, tc := range []struct {
		name       string
		statusCode int
		header     string
		body       string
		wantSecs   int64
	}{
		{
			name:       "429_header_seconds",
			statusCode: http.StatusTooManyRequests,
			header:     "45",
			body:       `{"error":"rate_limit ` + rawSecretMarker + `"}`,
			wantSecs:   45,
		},
		{
			name:       "503_json_body_resets_in",
			statusCode: http.StatusServiceUnavailable,
			body:       `{"error":{"resets_in_seconds":65,"secret":"` + rawSecretMarker + `"}}`,
			wantSecs:   65,
		},
		{
			name:       "400_ignores_retry_after",
			statusCode: http.StatusBadRequest,
			header:     "45",
			body:       `{"retry_after":45,"secret":"` + rawSecretMarker + `"}`,
			wantSecs:   0,
		},
		{
			name:       "401_ignores_retry_after",
			statusCode: http.StatusUnauthorized,
			header:     "45",
			body:       `{"retry_after":45,"secret":"` + rawSecretMarker + `"}`,
			wantSecs:   0,
		},
		{
			name:       "500_ignores_retry_after",
			statusCode: http.StatusInternalServerError,
			header:     "45",
			body:       `{"retry_after":45,"secret":"` + rawSecretMarker + `"}`,
			wantSecs:   0,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.header != "" {
					w.Header().Set("Retry-After", tc.header)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			cfg := testAIProxyProviderConfig(server.URL)
			cfg.Capabilities.Streaming = false
			provider := NewHTTPProvider(cfg)

			_, err := provider.Complete(context.Background(), llmProviderRequest())
			var statusErr *ProviderHTTPStatusError
			if !errors.As(err, &statusErr) || statusErr.StatusCode != tc.statusCode || statusErr.RuntimeProviderRetryAfterSeconds() != tc.wantSecs {
				t.Fatalf("Complete err=%+v secs=%d, want status=%d secs=%d", err, statusErr.RuntimeProviderRetryAfterSeconds(), tc.statusCode, tc.wantSecs)
			}
			if strings.Contains(err.Error(), rawSecretMarker) {
				t.Fatalf("Complete error leaked raw response body: %v", err)
			}

			cfg.Capabilities.Streaming = true
			streamProvider := NewHTTPProvider(cfg)
			_, err = streamProvider.StreamComplete(context.Background(), llmProviderRequest(), func(llmmodels.ProviderStreamEvent) error { return nil })
			if !errors.As(err, &statusErr) || statusErr.StatusCode != tc.statusCode || statusErr.RuntimeProviderRetryAfterSeconds() != tc.wantSecs {
				t.Fatalf("StreamComplete err=%+v secs=%d, want status=%d secs=%d", err, statusErr.RuntimeProviderRetryAfterSeconds(), tc.statusCode, tc.wantSecs)
			}
			if strings.Contains(err.Error(), rawSecretMarker) {
				t.Fatalf("StreamComplete error leaked raw response body: %v", err)
			}

			_, err = provider.Embed(context.Background(), llmmodels.ProviderEmbeddingRequest{Input: "hello", Model: "embed-model"})
			if !errors.As(err, &statusErr) || statusErr.StatusCode != tc.statusCode || statusErr.RuntimeProviderRetryAfterSeconds() != tc.wantSecs {
				t.Fatalf("Embed err=%+v secs=%d, want status=%d secs=%d", err, statusErr.RuntimeProviderRetryAfterSeconds(), tc.statusCode, tc.wantSecs)
			}
			if strings.Contains(err.Error(), rawSecretMarker) {
				t.Fatalf("Embed error leaked raw response body: %v", err)
			}
		})
	}
}

func TestCandidateBoundaryPropagatesRetryAfterOnlyOnTransientStatus(t *testing.T) {
	req, _ := frozenProviderFixture(t)
	req.RequestIdentity = runtimecontract.RuntimeCandidateRequestIdentity{
		LogicalRequestID: req.ExpectedDocument.LogicalRequestID,
		Sequence:         1,
		PhysicalCallID:   req.ExpectedDocument.LogicalRequestID + ":1",
	}

	for _, tc := range []struct {
		name         string
		statusCode   int
		wantCategory runtimecontract.RuntimeFeedbackCategory
		wantClass    runtimecontract.RuntimeCandidateFailureClass
		wantSecs     int64
	}{
		{
			name:         "http_429_transient_preserves_retry_after",
			statusCode:   http.StatusTooManyRequests,
			wantCategory: runtimecontract.RuntimeFeedbackCategoryProviderTransient,
			wantClass:    runtimecontract.RuntimeCandidateFailureClassProviderTransient,
			wantSecs:     45,
		},
		{
			name:         "http_400_nontransient_drops_retry_after",
			statusCode:   http.StatusBadRequest,
			wantCategory: runtimecontract.RuntimeFeedbackCategoryProviderConfiguration,
			wantClass:    runtimecontract.RuntimeCandidateFailureClassProviderConfiguration,
			wantSecs:     0,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "45")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(`{"error":"upstream"}`))
			}))
			defer server.Close()

			cfg := testAIProxyProviderConfig(server.URL)
			cfg.Capabilities.Streaming = false
			provider := NewHTTPProvider(cfg)
			audit := &llmmodels.ProviderRequestAudit{
				RequestID:        req.RequestIdentity.PhysicalCallID,
				LogicalRequestID: req.RequestIdentity.LogicalRequestID,
				PhysicalCallID:   req.RequestIdentity.PhysicalCallID,
				WorkspaceID:      string(req.SemanticContext.WorkspaceID),
				RunID:            string(req.SemanticContext.RunID),
				Status:           llmmodels.RuntimeCandidateStatusFailed,
			}

			adapter := retryAfterCandidateProviderFunc(func(ctx context.Context, r llmmodels.RuntimeCandidateRequest) (llmmodels.RuntimeCandidateGenerationResult, error) {
				p := llmProviderRequest()
				p.WorkspaceID = string(r.SemanticContext.WorkspaceID)
				p.RunID = string(r.SemanticContext.RunID)
				_, callErr := provider.Complete(ctx, p)
				auditCopy := *audit
				auditCopy.ProviderSubmitted = true
				auditCopy.FailureClass = string(tc.wantClass)
				return llmmodels.RuntimeCandidateGenerationResult{
					RequestID:    req.RequestIdentity.PhysicalCallID,
					Audit:        &auditCopy,
					Status:       llmmodels.RuntimeCandidateStatusFailed,
					FailureClass: string(tc.wantClass),
				}, callErr
			})

			_, boundaryErr := llmruntime.RequestCandidate(context.Background(), adapter, req)
			if boundaryErr == nil {
				t.Fatal("expected boundary error")
			}
			failure := llmruntime.CandidateFailureFromError(boundaryErr)
			if failure.Class != tc.wantClass || failure.RetryAfterSeconds != tc.wantSecs {
				t.Fatalf("CandidateFailureFromError = %+v, want class=%s retryAfter=%d", failure, tc.wantClass, tc.wantSecs)
			}
			cmd := llmevents.RequestRuntimeCandidateCommand{
				WorkspaceID:      req.SemanticContext.WorkspaceID,
				RunID:            req.SemanticContext.RunID,
				DocumentKind:     req.DocumentKind,
				RequestIdentity:  req.RequestIdentity,
				StablePrefixHash: req.StablePrefixHash,
				Transaction:      req.Transaction,
			}
			feedback, err := runtimeProviderRequestFeedback(cmd, failure)
			if err != nil {
				t.Fatalf("runtimeProviderRequestFeedback: %v", err)
			}
			if feedback.StableCategory != tc.wantCategory || feedback.OriginalDiagnostic == nil || feedback.OriginalDiagnostic.RetryAfterSeconds != tc.wantSecs {
				t.Fatalf("feedback = %+v, want category=%s retryAfter=%d", feedback, tc.wantCategory, tc.wantSecs)
			}
			if err := llmevents.ValidateRuntimeProviderRequestFeedback(feedback); err != nil {
				t.Fatalf("ValidateRuntimeProviderRequestFeedback: %v", err)
			}
		})
	}
}
