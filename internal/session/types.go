package session

import (
	"encoding/json"
	"time"

	"github.com/muidea/workorch/internal/llm"
)

// RecordType tags each append-only JSONL line.
type RecordType string

const (
	RecordMeta       RecordType = "meta"
	RecordMessage    RecordType = "message"
	RecordTodo       RecordType = "todo"
	RecordCheckpoint RecordType = "checkpoint"
	RecordTrace      RecordType = "trace"
	RecordCompact    RecordType = "compact"
)

// Record is one append-only JSONL entry in ~/.workorch/sessions/<ws_hash>/<id>.jsonl.
type Record struct {
	Seq       int64           `json:"seq"`
	Timestamp time.Time       `json:"ts"`
	Type      RecordType      `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

// MetaPayload records session metadata written on creation.
type MetaPayload struct {
	SessionID string `json:"session_id"`
	CWD       string `json:"cwd"`
	Model     string `json:"model,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Title     string `json:"title,omitempty"`
}

// TodoItem represents one structured task item.
type TodoItem struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Status  string `json:"status"` // "pending" | "in_progress" | "completed"
}

// CheckpointPayload records a non-invasive git tree hash before the first write of a turn.
type CheckpointPayload struct {
	TreeHash  string `json:"tree_hash"`
	TurnIndex int    `json:"turn_index"`
	Summary   string `json:"summary,omitempty"`
}

// TracePayload records per-step model usage and timing for /trace.
type TracePayload struct {
	Step              int   `json:"step"`
	InputTokens       int   `json:"input_tokens"`
	CachedInputTokens int   `json:"cached_input_tokens"`
	OutputTokens      int   `json:"output_tokens"`
	ReasoningTokens   int   `json:"reasoning_tokens,omitempty"`
	DurationMs        int64 `json:"duration_ms"`
	ToolCalls         int   `json:"tool_calls"`
}

// CompactPayload marks a new context starting point with a structured summary.
type CompactPayload struct {
	Summary       string `json:"summary"`
	DroppedCount  int    `json:"dropped_count"`
	KeepTailCount int    `json:"keep_tail_count"`
}

// TraceSummary aggregates session token, cache hit rate, and step metrics.
type TraceSummary struct {
	Steps             int
	InputTokens       int
	CachedInputTokens int
	OutputTokens      int
	ReasoningTokens   int
	TotalDurationMs   int64
	ToolCalls         int
}

// CacheHitRate returns cached_input_tokens / input_tokens in [0, 1].
func (t TraceSummary) CacheHitRate() float64 {
	if t.InputTokens <= 0 {
		return 0
	}
	return float64(t.CachedInputTokens) / float64(t.InputTokens)
}

// SessionInfo summarizes a persisted session for list/resume APIs.
type SessionInfo struct {
	SessionID string
	CWD       string
	Title     string
	Path      string
	UpdatedAt time.Time
}

// ReplayedState is the reconstructed runtime state from an append-only JSONL log.
type ReplayedState struct {
	Meta           MetaPayload
	ActiveMessages []llm.Message // Starting from latest compact record (if any)
	AllMessages    []llm.Message // Full audit trail
	Todos          []TodoItem
	Checkpoints    []CheckpointPayload
	Trace          TraceSummary
}
