package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

// Handler handles inbound client requests and notifications.
type Handler interface {
	HandleRequest(ctx context.Context, method string, params json.RawMessage) (any, *RPCError)
	HandleNotification(ctx context.Context, method string, params json.RawMessage)
}

type postReplyResult struct {
	result     any
	afterReply func()
}

// Transport implements bidirectional newline-delimited JSON-RPC 2.0 over stdio.
// Writes to stdout are strictly serialized and contain only single-line JSON messages.
type Transport struct {
	reader  *bufio.Reader
	writer  io.Writer
	writeMu sync.Mutex

	nextID    atomic.Int64
	pendingMu sync.Mutex
	pending   map[string]chan RPCMessage
}

func NewTransport(r io.Reader, w io.Writer) *Transport {
	return &Transport{
		reader:  bufio.NewReaderSize(r, 128*1024),
		writer:  w,
		pending: make(map[string]chan RPCMessage),
	}
}

func (t *Transport) writeJSON(msg RPCMessage) error {
	msg.JSONRPC = "2.0"
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	_, err = t.writer.Write(raw)
	return err
}

// Notify sends a JSON-RPC notification (no ID) to the client.
func (t *Transport) Notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return t.writeJSON(RPCMessage{
		Method: method,
		Params: raw,
	})
}

// Call sends a reverse JSON-RPC request (Agent -> Client) and waits for the matching response.
func (t *Transport) Call(ctx context.Context, method string, params any, out any) error {
	id := fmt.Sprintf("agent-%d", t.nextID.Add(1))
	idRaw, _ := json.Marshal(id)
	paramsRaw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	ch := make(chan RPCMessage, 1)
	t.pendingMu.Lock()
	t.pending[id] = ch
	t.pendingMu.Unlock()
	defer func() {
		t.pendingMu.Lock()
		delete(t.pending, id)
		t.pendingMu.Unlock()
	}()

	if err := t.writeJSON(RPCMessage{ID: idRaw, Method: method, Params: paramsRaw}); err != nil {
		return err
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return fmt.Errorf("acp transport closed waiting for %s", method)
		}
		if resp.Error != nil {
			return resp.Error
		}
		if out != nil && len(resp.Result) > 0 {
			return json.Unmarshal(resp.Result, out)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Serve runs the read loop until EOF or ctx cancellation.
// Inbound requests are dispatched in goroutines so reverse calls (e.g. request_permission)
// and session/cancel notifications are never blocked by an active session/prompt.
func (t *Transport) Serve(ctx context.Context, h Handler) error {
	connCtx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		t.failPending()
		wg.Wait()
	}()
	for {
		if connCtx.Err() != nil {
			return connCtx.Err()
		}
		line, err := t.reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				var msg RPCMessage
				if uerr := json.Unmarshal(trimmed, &msg); uerr != nil {
					_ = t.writeJSON(RPCMessage{
						ID:    json.RawMessage("null"),
						Error: &RPCError{Code: ErrCodeParseError, Message: uerr.Error()},
					})
				} else if msg.Method == "" && len(msg.ID) > 0 {
					// Response to an Agent -> Client reverse call.
					t.deliverResponse(msg)
				} else if len(msg.ID) == 0 {
					// Inbound notification.
					h.HandleNotification(connCtx, msg.Method, msg.Params)
				} else {
					// Inbound request — run concurrently so cancel/permission callbacks never deadlock.
					req := msg
					wg.Add(1)
					go func() {
						defer wg.Done()
						res, rpcErr := h.HandleRequest(connCtx, req.Method, req.Params)
						var afterReply func()
						if pr, ok := res.(postReplyResult); ok {
							res = pr.result
							afterReply = pr.afterReply
						}
						reply := RPCMessage{ID: req.ID}
						if rpcErr != nil {
							reply.Error = rpcErr
						} else {
							raw, merr := json.Marshal(res)
							if merr != nil {
								reply.Error = &RPCError{Code: ErrCodeInternalError, Message: merr.Error()}
							} else {
								reply.Result = raw
							}
						}
						if werr := t.writeJSON(reply); werr == nil && rpcErr == nil && reply.Error == nil && afterReply != nil {
							afterReply()
						}
					}()
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func (t *Transport) deliverResponse(msg RPCMessage) {
	key := decodeIDKey(msg.ID)
	t.pendingMu.Lock()
	ch, ok := t.pending[key]
	t.pendingMu.Unlock()
	if ok {
		select {
		case ch <- msg:
		default:
		}
	}
}

func (t *Transport) failPending() {
	t.pendingMu.Lock()
	for k, ch := range t.pending {
		close(ch)
		delete(t.pending, k)
	}
	t.pendingMu.Unlock()
}

func decodeIDKey(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return string(bytes.TrimSpace(raw))
}
