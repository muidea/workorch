package tools

import (
	"fmt"
	"sync"
)

// LogBuffer captures streaming command output within a fixed byte budget,
// retaining the head and tail when total output exceeds maxBytes.
type LogBuffer struct {
	mu        sync.Mutex
	maxBytes  int
	headLimit int
	tailLimit int
	head      []byte
	tail      []byte
	total     int64
}

// NewLogBuffer constructs a bounded output buffer (defaults to MaxOutputBytes).
func NewLogBuffer(maxBytes int) *LogBuffer {
	if maxBytes <= 0 {
		maxBytes = MaxOutputBytes
	}
	head := maxBytes / 2
	tail := maxBytes - head
	return &LogBuffer{
		maxBytes:  maxBytes,
		headLimit: head,
		tailLimit: tail,
	}
}

// Write implements io.Writer safely across concurrent stdout/stderr pipes.
func (b *LogBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.total += int64(origLen)

	if len(b.head) < b.headLimit {
		need := b.headLimit - len(b.head)
		if len(p) <= need {
			b.head = append(b.head, p...)
			return origLen, nil
		}
		b.head = append(b.head, p[:need]...)
		p = p[need:]
	}
	if b.tailLimit <= 0 || len(p) == 0 {
		return origLen, nil
	}
	if len(p) >= b.tailLimit {
		b.tail = append(b.tail[:0], p[len(p)-b.tailLimit:]...)
	} else {
		overflow := len(b.tail) + len(p) - b.tailLimit
		if overflow > 0 {
			b.tail = append(b.tail[:0], b.tail[overflow:]...)
		}
		b.tail = append(b.tail, p...)
	}
	return origLen, nil
}

// String renders the retained log content with a truncation note if bytes were dropped.
func (b *LogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	kept := int64(len(b.head) + len(b.tail))
	if b.total <= kept {
		out := make([]byte, 0, len(b.head)+len(b.tail))
		out = append(out, b.head...)
		out = append(out, b.tail...)
		return string(out)
	}
	dropped := b.total - kept
	return fmt.Sprintf("%s\n... [truncated %d bytes] ...\n%s", string(b.head), dropped, string(b.tail))
}
