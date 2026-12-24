package mcpclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
)

type stdioClient struct {
	name   string
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader
	mu     sync.Mutex
	nextID atomic.Int64
	closed atomic.Bool
}

func dialStdio(ctx context.Context, cfg ServerConfig) (*stdioClient, error) {
	if strings.TrimSpace(cfg.Command) == "" {
		return nil, fmt.Errorf("mcp stdio server %q missing command", cfg.Name)
	}
	cmd := exec.Command(cfg.Command, cfg.Args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if len(cfg.Env) > 0 {
		env := os.Environ()
		for k, v := range cfg.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("start mcp stdio %q: %w", cfg.Name, err)
	}
	c := &stdioClient{
		name:   cfg.Name,
		cmd:    cmd,
		stdin:  stdin,
		reader: bufio.NewReaderSize(stdout, 64*1024),
	}
	initParams := map[string]any{
		"protocolVersion": mcpProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "workorch", "version": "1.0.0"},
	}
	if _, err := c.call(ctx, "initialize", initParams); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("mcp stdio %q initialize: %w", cfg.Name, err)
	}
	_ = c.notify("notifications/initialized", map[string]any{})
	return c, nil
}

func (c *stdioClient) notify(method string, params any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed.Load() {
		return fmt.Errorf("mcp client closed")
	}
	raw, err := json.Marshal(jsonRPCRequest{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	_, err = c.stdin.Write(raw)
	return err
}

func (c *stdioClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed.Load() {
		return nil, fmt.Errorf("mcp client closed")
	}
	id := int(c.nextID.Add(1))
	raw, err := json.Marshal(jsonRPCRequest{JSONRPC: "2.0", ID: &id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	raw = append(raw, '\n')
	if _, err := c.stdin.Write(raw); err != nil {
		return nil, err
	}

	type res struct {
		msg jsonRPCResponse
		err error
	}
	ch := make(chan res, 1)
	go func() {
		for {
			line, rerr := readBoundedLine(c.reader, maxResponseBytes)
			if rerr != nil {
				ch <- res{err: rerr}
				return
			}
			line = bytes.TrimSpace(line)
			if len(line) == 0 {
				continue
			}
			var msg jsonRPCResponse
			if err := json.Unmarshal(line, &msg); err != nil {
				ch <- res{err: fmt.Errorf("decode mcp json-rpc: %w", err)}
				return
			}
			if idMatches(msg.ID, id) {
				ch <- res{msg: msg}
				return
			}
		}
	}()

	select {
	case out := <-ch:
		if out.err != nil {
			return nil, out.err
		}
		if out.msg.Error != nil {
			return nil, fmt.Errorf("mcp error %d: %s", out.msg.Error.Code, out.msg.Error.Message)
		}
		return out.msg.Result, nil
	case <-ctx.Done():
		_ = c.CloseLocked()
		return nil, ctx.Err()
	}
}

func (c *stdioClient) ListTools(ctx context.Context) ([]ToolInfo, error) {
	raw, err := c.call(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	return decodeToolsList(c.name, raw)
}

func (c *stdioClient) CallTool(ctx context.Context, name string, args json.RawMessage) (CallResult, error) {
	var parsed any = map[string]any{}
	if len(bytes.TrimSpace(args)) > 0 {
		_ = json.Unmarshal(args, &parsed)
	}
	raw, err := c.call(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": parsed,
	})
	if err != nil {
		return CallResult{}, err
	}
	return decodeCallResult(raw)
}

func (c *stdioClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.CloseLocked()
}

func (c *stdioClient) CloseLocked() error {
	if !c.closed.CompareAndSwap(false, true) {
		return nil
	}
	_ = c.stdin.Close()
	if c.cmd != nil && c.cmd.Process != nil {
		_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
		_ = c.cmd.Wait()
	}
	return nil
}

func readBoundedLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var line []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(line)+len(frag) > maxBytes {
			return nil, fmt.Errorf("mcp response line exceeds %d bytes", maxBytes)
		}
		line = append(line, frag...)
		if err == bufio.ErrBufferFull {
			continue
		}
		return line, err
	}
}

func idMatches(raw json.RawMessage, expected int) bool {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n == expected
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return str == strconv.Itoa(expected)
	}
	return false
}
