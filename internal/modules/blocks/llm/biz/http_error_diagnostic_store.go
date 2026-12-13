package llm

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	llmmodels "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/llmaudit"
	"github.com/muidea/workorch/internal/pkg/workorchconfig"
)

const llmHTTPErrorDiagnosticSchemaCurrent = "workorch.llm_http_error_diagnostic/v1"

var llmHTTPErrorDiagnosticSequence atomic.Uint64

type llmHTTPErrorDiagnosticRecord struct {
	SchemaVersion        string                        `json:"schemaVersion"`
	RecordedAt           string                        `json:"recordedAt"`
	WorkspaceID          string                        `json:"workspaceId,omitempty"`
	RunID                string                        `json:"runId,omitempty"`
	StepID               string                        `json:"stepId,omitempty"`
	RequestID            string                        `json:"requestId,omitempty"`
	LogicalRequestID     string                        `json:"logicalRequestId,omitempty"`
	PhysicalCallID       string                        `json:"physicalCallId,omitempty"`
	ProviderID           string                        `json:"providerId,omitempty"`
	ModelID              string                        `json:"modelId,omitempty"`
	Operation            string                        `json:"operation,omitempty"`
	Kind                 string                        `json:"kind,omitempty"`
	PhysicalResponseMode llmaudit.PhysicalResponseMode `json:"physicalResponseMode,omitempty"`
	ProviderSubmitted    bool                          `json:"providerSubmitted,omitempty"`
	StatusCode           int                           `json:"statusCode"`
	ErrorClass           string                        `json:"errorClass,omitempty"`
	ErrorCode            string                        `json:"errorCode,omitempty"`
	ErrorMessage         string                        `json:"errorMessage,omitempty"`
	WireSchemaHash       string                        `json:"wireSchemaHash,omitempty"`
	RequestBytes         int                           `json:"requestBytes"`
	ResponseObserved     bool                          `json:"responseObserved"`
	ResponseBytes        uint64                        `json:"responseBytes"`
	ResponseSHA256       string                        `json:"responseSha256,omitempty"`
	ResponseComplete     bool                          `json:"responseComplete"`
	ResponseSaved        bool                          `json:"responseSaved"`
	ResponseReason       string                        `json:"responseReason,omitempty"`
	ResponseBodyUTF8     string                        `json:"responseBodyUtf8,omitempty"`
	ResponseBodyBase64   string                        `json:"responseBodyBase64,omitempty"`
}

func classifyProviderErrorDiagnostic(record llmHTTPErrorDiagnosticRecord, err error) (statusCode int, errorClass, errorCode, errorMessage string, submitted, shouldRecord bool) {
	if err == nil {
		return 0, "", "", "", false, false
	}
	var statusErr *ProviderHTTPStatusError
	if errors.As(err, &statusErr) && statusErr != nil {
		return statusErr.StatusCode,
			string(runtimeCandidateProviderFailureClass(err, true)),
			fmt.Sprintf("http_%d", statusErr.StatusCode),
			statusErr.Error(),
			true,
			true
	}
	if record.PhysicalResponseMode != llmaudit.PhysicalResponseModeStreaming || !record.ProviderSubmitted {
		return 0, "", "", "", false, false
	}
	var protocolErr *ProviderProtocolError
	if errors.As(err, &protocolErr) && protocolErr != nil {
		return 0,
			string(runtimeCandidateProviderFailureClass(err, true)),
			strings.TrimSpace(protocolErr.Code),
			protocolErr.Error(),
			true,
			true
	}
	var transportErr *ProviderTransportError
	if errors.As(err, &transportErr) && transportErr != nil {
		return 0,
			string(runtimeCandidateProviderFailureClass(err, true)),
			strings.TrimSpace(transportErr.Code),
			transportErr.Error(),
			true,
			true
	}
	var outputLimitErr *ProviderOutputLimitError
	if errors.As(err, &outputLimitErr) && outputLimitErr != nil {
		return 0,
			string(runtimeCandidateProviderFailureClass(err, true)),
			"output_limit",
			outputLimitErr.Error(),
			true,
			true
	}
	if safeErr, ok := providerRequestError(err).(*ProviderTransportError); ok && safeErr != nil {
		return 0,
			string(runtimeCandidateProviderFailureClass(err, true)),
			strings.TrimSpace(safeErr.Code),
			safeErr.Error(),
			true,
			true
	}
	return 0, "", "", "", false, false
}

// recordProviderHTTPErrorDiagnostic best-effort persists raw upstream non-2xx
// response bytes and audit-safe submitted streaming protocol/transport failure
// facts in owner-private storage (`0700` dirs / `0600` files) without leaking
// upstream payloads, internal endpoints, or credentials into RuntimeAggregate
// or EventHub notifications. Storage errors never alter caller errors, retries,
// or Runtime authority.
func (m *Biz) recordProviderHTTPErrorDiagnostic(record llmHTTPErrorDiagnosticRecord, observation *llmmodels.ProviderObservedContent, fallbackResponseBytes int, err error) {
	if m == nil || err == nil {
		return
	}
	statusCode, errorClass, errorCode, errorMessage, submitted, shouldRecord := classifyProviderErrorDiagnostic(record, err)
	if !shouldRecord {
		return
	}
	dataDir := strings.TrimSpace(m.diagnosticDataDir)
	if dataDir == "" && m.diagnosticDataDirFromConfig {
		cfg, cfgErr := workorchconfig.Current()
		if cfgErr != nil {
			return
		}
		backend := strings.TrimSpace(cfg.Repository.Backend)
		if backend != "" && !strings.EqualFold(backend, "file") {
			return
		}
		dataDir = strings.TrimSpace(cfg.Repository.DataDir)
	}
	if dataDir == "" {
		return
	}
	dir, segments, errPath := llmHTTPErrorDiagnosticDir(dataDir, record.WorkspaceID)
	if errPath != nil {
		return
	}
	if err := ensureRestrictedLLMDiagnosticDir(dataDir, segments); err != nil {
		return
	}

	now := time.Now().UTC()
	record.SchemaVersion = llmHTTPErrorDiagnosticSchemaCurrent
	record.RecordedAt = now.Format(time.RFC3339Nano)
	record.ProviderSubmitted = submitted
	record.StatusCode = statusCode
	record.ErrorClass = errorClass
	record.ErrorCode = errorCode
	record.ErrorMessage = errorMessage
	if observation != nil {
		record.ResponseObserved = observation.Observed
		record.ResponseBytes = observation.ObservedBytes
		record.ResponseSHA256 = observation.SHA256
		record.ResponseComplete = observation.Complete
		record.ResponseSaved = observation.Saved
		record.ResponseReason = observation.Reason
		if observation.Saved {
			if utf8.Valid(observation.Content) {
				record.ResponseBodyUTF8 = string(observation.Content)
			} else {
				record.ResponseBodyBase64 = base64.StdEncoding.EncodeToString(observation.Content)
			}
		}
	} else if fallbackResponseBytes > 0 {
		record.ResponseBytes = uint64(fallbackResponseBytes)
	}

	encoded, errMarshal := json.Marshal(record)
	if errMarshal != nil {
		return
	}

	seq := llmHTTPErrorDiagnosticSequence.Add(1)
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%s|%d|%s|%d",
		record.RecordedAt, record.RequestID, record.LogicalRequestID, record.PhysicalCallID, record.StatusCode, record.ResponseSHA256, seq)))
	fileName := fmt.Sprintf("%s-%s.json", now.Format("20060102T150405.000000000Z"), hex.EncodeToString(sum[:8]))
	finalPath := filepath.Join(dir, fileName)
	tmpPath := filepath.Join(dir, fmt.Sprintf(".llm-http-error-%d.tmp", seq))

	file, errOpen := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errOpen != nil {
		return
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return
	}
	if _, err := file.Write(encoded); err != nil {
		_ = file.Close()
		return
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return
	}
	if err := file.Close(); err != nil {
		return
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return
	}
	cleanup = false
}

func llmHTTPErrorDiagnosticDir(dataDir, workspaceID string) (string, []string, error) {
	cleanRoot := filepath.Clean(strings.TrimSpace(dataDir))
	if cleanRoot == "" || cleanRoot == "." {
		return "", nil, common.ErrInvalidArgument
	}
	ws := strings.TrimSpace(workspaceID)
	if ws != "" {
		if ws != workspaceID || strings.ContainsAny(ws, `/\\`) || filepath.Base(ws) != ws || ws == "." || ws == ".." {
			return "", nil, common.ErrInvalidArgument
		}
		segments := []string{"internal", "workspaces", ws, "runtime", "llm-http-error-diagnostics"}
		return filepath.Join(append([]string{cleanRoot}, segments...)...), segments, nil
	}
	segments := []string{"internal", "llm-http-error-diagnostics"}
	return filepath.Join(append([]string{cleanRoot}, segments...)...), segments, nil
}

func ensureRestrictedLLMDiagnosticDir(dataDir string, segments []string) error {
	cleanRoot := filepath.Clean(strings.TrimSpace(dataDir))
	if info, err := os.Lstat(cleanRoot); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return common.ErrInvalidArgument
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else if err := os.MkdirAll(cleanRoot, 0o700); err != nil {
		return err
	}
	current := cleanRoot
	for _, seg := range segments {
		current = filepath.Join(current, seg)
		if info, err := os.Lstat(current); err == nil {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return common.ErrInvalidArgument
			}
			_ = os.Chmod(current, 0o700)
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Mkdir(current, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		if info, err := os.Lstat(current); err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return common.ErrInvalidArgument
		}
		_ = os.Chmod(current, 0o700)
	}
	return nil
}
