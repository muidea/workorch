package session

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/muidea/workorch/internal/config"
	"github.com/muidea/workorch/internal/llm"
)

// Store manages append-only JSONL session files under baseDir/<workspace_hash>/<session_id>.jsonl.
type Store struct {
	baseDir string
}

// NewStore creates a session store rooted at baseDir (defaults to ~/.workorch/sessions).
func NewStore(baseDir string) *Store {
	if strings.TrimSpace(baseDir) == "" {
		home := config.DefaultHomeDir()
		if home != "" {
			baseDir = filepath.Join(home, "sessions")
		} else {
			baseDir = ".workorch-sessions"
		}
	}
	return &Store{baseDir: baseDir}
}

// WorkspaceHash returns the 16-hex-char SHA-256 prefix of the normalized cwd.
func WorkspaceHash(cwd string) string {
	norm := filepath.Clean(cwd)
	if abs, err := filepath.Abs(norm); err == nil {
		norm = abs
	}
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:8])
}

func (s *Store) wsDir(cwd string) string {
	return filepath.Join(s.baseDir, WorkspaceHash(cwd))
}

func (s *Store) sessionPath(cwd, sessionID string) string {
	return filepath.Join(s.wsDir(cwd), sanitizeID(sessionID)+".jsonl")
}

func sanitizeID(id string) string {
	id = strings.TrimSpace(id)
	id = strings.ReplaceAll(id, "/", "_")
	id = strings.ReplaceAll(id, "\\", "_")
	id = strings.ReplaceAll(id, "..", "_")
	return id
}

// Session is an open handle to one append-only JSONL session file.
type Session struct {
	ID   string
	CWD  string
	Path string

	mu        sync.Mutex
	file      *os.File
	seq       int64
	pending   bool
	persisted bool
	closed    bool
	meta      MetaPayload
}

// NewLazy returns an in-memory Session handle whose JSONL file is created on disk
// only when the first record is appended. No directory or file is touched eagerly.
func (s *Store) NewLazy(meta MetaPayload) *Session {
	if strings.TrimSpace(meta.SessionID) == "" {
		meta.SessionID = uuid.NewString()
	}
	path := s.sessionPath(meta.CWD, meta.SessionID)
	return &Session{
		ID:      meta.SessionID,
		CWD:     meta.CWD,
		Path:    path,
		pending: true,
		meta:    meta,
	}
}

// Persisted reports whether the session's JSONL file has been created on disk.
func (s *Session) Persisted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.persisted
}

// UpdatePendingMeta mutates the deferred initial meta payload while the session
// has not yet been written to disk. ID and CWD remain pinned to the session handle.
func (s *Session) UpdatePendingMeta(fn func(*MetaPayload)) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.pending || s.closed {
		return
	}
	fn(&s.meta)
	s.meta.SessionID = s.ID
	s.meta.CWD = s.CWD
}

// SetTitle updates the session title in memory and appends a RecordMeta entry
// when the session has already been persisted to disk.
func (s *Session) SetTitle(title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil
	}
	s.mu.Lock()
	if s.closed || s.meta.Title == title {
		s.mu.Unlock()
		return nil
	}
	s.meta.Title = title
	metaCopy := s.meta
	persisted := s.persisted
	s.mu.Unlock()
	if persisted {
		return s.Append(RecordMeta, metaCopy)
	}
	return nil
}

// Create initializes a new session file (0600 under 0700 dir) and writes the initial meta record.
func (s *Store) Create(meta MetaPayload) (*Session, error) {
	if strings.TrimSpace(meta.SessionID) == "" {
		meta.SessionID = uuid.NewString()
	}
	dir := s.wsDir(meta.CWD)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create session dir: %w", err)
	}
	path := s.sessionPath(meta.CWD, meta.SessionID)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open session file: %w", err)
	}
	sess := &Session{ID: meta.SessionID, CWD: meta.CWD, Path: path, file: f, persisted: true, meta: meta}
	if err := sess.Append(RecordMeta, meta); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, err
	}
	return sess, nil
}

// Open opens an existing session by cwd + sessionID (or searches across workspace dirs if cwd is empty).
func (s *Store) Open(cwd, sessionID string) (*Session, *ReplayedState, error) {
	var path string
	if cwd != "" {
		cand := s.sessionPath(cwd, sessionID)
		if _, err := os.Stat(cand); err == nil {
			path = cand
		}
	}
	if path == "" {
		// Search all workspace buckets for sessionID.
		matches, _ := filepath.Glob(filepath.Join(s.baseDir, "*", sanitizeID(sessionID)+".jsonl"))
		if len(matches) == 0 {
			return nil, nil, fmt.Errorf("session %q not found", sessionID)
		}
		path = matches[0]
	}
	state, maxSeq, err := readAndReplay(path)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, err
	}
	resolvedCWD := cwd
	if resolvedCWD == "" {
		resolvedCWD = state.Meta.CWD
	}
	return &Session{
		ID:        state.Meta.SessionID,
		CWD:       resolvedCWD,
		Path:      path,
		file:      f,
		seq:       maxSeq,
		persisted: true,
		meta:      state.Meta,
	}, state, nil
}

// List returns persisted sessions for cwd (or all workspaces if cwd is empty), newest first.
func (s *Store) List(cwd string) ([]SessionInfo, error) {
	pattern := filepath.Join(s.baseDir, "*", "*.jsonl")
	if cwd != "" {
		pattern = filepath.Join(s.wsDir(cwd), "*.jsonl")
	}
	files, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	var out []SessionInfo
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		state, _, err := readAndReplay(f)
		if err != nil {
			continue
		}
		title := state.Meta.Title
		if title == "" {
			for _, m := range state.AllMessages {
				if m.Role == llm.RoleUser {
					t := strings.TrimSpace(m.PlainText())
					if len(t) > 64 {
						t = t[:64] + "..."
					}
					title = t
					break
				}
			}
		}
		out = append(out, SessionInfo{
			SessionID: state.Meta.SessionID,
			CWD:       state.Meta.CWD,
			Title:     title,
			Path:      f,
			UpdatedAt: info.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

// Latest returns the most recently updated session for cwd.
func (s *Store) Latest(cwd string) (SessionInfo, error) {
	list, err := s.List(cwd)
	if err != nil {
		return SessionInfo{}, err
	}
	if len(list) == 0 {
		return SessionInfo{}, fmt.Errorf("no sessions found for %s", cwd)
	}
	return list[0], nil
}

// Delete removes the JSONL session file identified by sessionID (strictly scoped to cwd when non-empty).
func (s *Store) Delete(cwd, sessionID string) error {
	id := sanitizeID(sessionID)
	if id == "" {
		return fmt.Errorf("session ID is required")
	}
	var path string
	if cwd != "" {
		cand := s.sessionPath(cwd, id)
		if _, err := os.Stat(cand); err != nil {
			return fmt.Errorf("session %q not found in workspace %s", sessionID, cwd)
		}
		path = cand
	} else {
		matches, _ := filepath.Glob(filepath.Join(s.baseDir, "*", id+".jsonl"))
		if len(matches) == 0 {
			return fmt.Errorf("session %q not found", sessionID)
		}
		path = matches[0]
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("delete session %q: %w", sessionID, err)
	}
	return nil
}

// Append writes a typed JSONL record with monotonic Seq.
// For lazy sessions, the first Append creates the 0600 file and writes RecordMeta first.
func (s *Session) Append(typ RecordType, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fmt.Errorf("session is closed")
	}
	if s.pending {
		dir := filepath.Dir(s.Path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create session dir: %w", err)
		}
		f, err := os.OpenFile(s.Path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
		if err != nil {
			return fmt.Errorf("open session file: %w", err)
		}
		s.file = f
		metaRaw, merr := json.Marshal(s.meta)
		if merr != nil {
			_ = f.Close()
			s.file = nil
			_ = os.Remove(s.Path)
			return merr
		}
		if werr := s.writeRecordLocked(RecordMeta, metaRaw); werr != nil {
			_ = f.Close()
			s.file = nil
			s.seq = 0
			_ = os.Remove(s.Path)
			return werr
		}
		s.pending = false
		s.persisted = true
	}
	if s.file == nil {
		return fmt.Errorf("session is closed")
	}
	return s.writeRecordLocked(typ, raw)
}

func (s *Session) writeRecordLocked(typ RecordType, raw []byte) error {
	s.seq++
	rec := Record{
		Seq:       s.seq,
		Timestamp: time.Now().UTC(),
		Type:      typ,
		Payload:   raw,
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	_, err = s.file.Write(line)
	return err
}

// Close closes the underlying session file handle idempotently.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	return err
}

func readAndReplay(path string) (*ReplayedState, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	state := &ReplayedState{}
	var maxSeq int64
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec Record
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			return nil, 0, fmt.Errorf("parse session record in %s: %w", path, err)
		}
		if rec.Seq > maxSeq {
			maxSeq = rec.Seq
		}
		switch rec.Type {
		case RecordMeta:
			_ = json.Unmarshal(rec.Payload, &state.Meta)
		case RecordMessage:
			var msg llm.Message
			if err := json.Unmarshal(rec.Payload, &msg); err == nil {
				state.AllMessages = append(state.AllMessages, msg)
				state.ActiveMessages = append(state.ActiveMessages, msg)
			}
		case RecordTodo:
			var items []TodoItem
			if err := json.Unmarshal(rec.Payload, &items); err == nil {
				state.Todos = items
			}
		case RecordCheckpoint:
			var cp CheckpointPayload
			if err := json.Unmarshal(rec.Payload, &cp); err == nil {
				state.Checkpoints = append(state.Checkpoints, cp)
			}
		case RecordTrace:
			var tr TracePayload
			if err := json.Unmarshal(rec.Payload, &tr); err == nil {
				state.Trace.Steps++
				state.Trace.InputTokens += tr.InputTokens
				state.Trace.CachedInputTokens += tr.CachedInputTokens
				state.Trace.OutputTokens += tr.OutputTokens
				state.Trace.ReasoningTokens += tr.ReasoningTokens
				state.Trace.TotalDurationMs += tr.DurationMs
				state.Trace.ToolCalls += tr.ToolCalls
			}
		case RecordCompact:
			var cp CompactPayload
			if err := json.Unmarshal(rec.Payload, &cp); err == nil {
				tail := []llm.Message(nil)
				if cp.KeepTailCount > 0 && cp.KeepTailCount < len(state.ActiveMessages) {
					tail = append(tail, state.ActiveMessages[len(state.ActiveMessages)-cp.KeepTailCount:]...)
				} else if cp.KeepTailCount > 0 {
					tail = append(tail, state.ActiveMessages...)
				}
				summaryMsg := llm.TextMessage(llm.RoleUser, "[Previous conversation summary]\n"+cp.Summary)
				state.ActiveMessages = append([]llm.Message{summaryMsg}, tail...)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, 0, err
	}
	return state, maxSeq, nil
}
