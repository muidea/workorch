package llm

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/muidea/workorch/internal/config"
)

const maxDiagnosticSummaryBytes = 256

var diagnosticSeq atomic.Uint64

type httpErrorDiagnosticRecord struct {
	RecordedAt         string `json:"recordedAt"`
	Provider           string `json:"provider"`
	Model              string `json:"model"`
	StatusCode         int    `json:"statusCode"`
	RequestBytes       int    `json:"requestBytes"`
	ResponseBytes      int    `json:"responseBytes"`
	ResponseSHA256     string `json:"responseSha256,omitempty"`
	ResponseBodyUTF8   string `json:"responseBodyUtf8,omitempty"`
	ResponseBodyBase64 string `json:"responseBodyBase64,omitempty"`
}

// DiagnosticDir returns the private directory for persisted HTTP error diagnostics.
var DiagnosticDir = func() string {
	home := config.DefaultHomeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, "diagnostics", "llm")
}

// persistHTTPErrorDiagnostic writes raw upstream error response bytes to a 0600 file
// under a 0700 directory so error messages stay concise while preserving raw facts.
func persistHTTPErrorDiagnostic(provider, model string, statusCode, requestBytes int, body []byte) string {
	dir := DiagnosticDir()
	if dir == "" {
		return ""
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	sum := sha256.Sum256(body)
	rec := httpErrorDiagnosticRecord{
		RecordedAt:     time.Now().UTC().Format(time.RFC3339Nano),
		Provider:       provider,
		Model:          model,
		StatusCode:     statusCode,
		RequestBytes:   requestBytes,
		ResponseBytes:  len(body),
		ResponseSHA256: hex.EncodeToString(sum[:]),
	}
	if len(body) > 0 {
		if utf8.Valid(body) {
			rec.ResponseBodyUTF8 = string(body)
		} else {
			rec.ResponseBodyBase64 = base64.StdEncoding.EncodeToString(body)
		}
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return ""
	}
	seq := diagnosticSeq.Add(1)
	name := fmt.Sprintf("http-%d-%d-%d.json", statusCode, time.Now().UnixMilli(), seq)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return ""
	}
	return path
}

func summarizeErrorBody(body []byte) string {
	s := strings.TrimSpace(string(body))
	if s == "" {
		return ""
	}
	// Try extracting standard {"error":{"message":"..."}} message without masking raw stored file.
	var envelope struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    any    `json:"code"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil {
		msg := strings.TrimSpace(envelope.Error.Message)
		if msg == "" {
			msg = strings.TrimSpace(envelope.Message)
		}
		if msg != "" {
			s = msg
		}
	}
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > maxDiagnosticSummaryBytes {
		s = s[:maxDiagnosticSummaryBytes] + "..."
	}
	return s
}

func newHTTPStatusError(provider, model string, statusCode int, retryAfter string, reqBytes int, body []byte) *HTTPStatusError {
	diagPath := persistHTTPErrorDiagnostic(provider, model, statusCode, reqBytes, body)
	return &HTTPStatusError{
		StatusCode:     statusCode,
		RetryAfter:     parseRetryAfter(retryAfter),
		Summary:        summarizeErrorBody(body),
		DiagnosticPath: diagPath,
	}
}
