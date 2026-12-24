package permission

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Mode controls automatic vs interactive approval behavior.
type Mode string

const (
	ModeReadOnly Mode = "read_only"
	ModeAsk      Mode = "ask"
	ModeFullAuto Mode = "full_auto"
)

// Decision is the outcome returned by an Approver.
type Decision string

const (
	DecisionAllowOnce    Decision = "allow_once"
	DecisionAllowSession Decision = "allow_session"
	DecisionDeny         Decision = "deny"
)

// ApprovalRequest describes an operation requiring permission approval.
type ApprovalRequest struct {
	SessionID   string
	ToolCallID  string
	ToolName    string
	Summary     string // Human-readable summary (command or file path)
	DiffPreview string // Unified diff before write/edit
	RiskLevel   string // "low" | "medium" | "high"
	TargetPath  string
	OldText     *string // nil when creating a new file
	NewText     string
	HasFileDiff bool
}

// ApprovalResponse conveys the user/client decision and optional deny reason.
type ApprovalResponse struct {
	Decision Decision
	Reason   string // Optional explanation fed back to the model on deny
}

// Approver is implemented by TUI (TerminalApprover), ACP (ACPApprover), and tests.
type Approver interface {
	Approve(ctx context.Context, req ApprovalRequest) (ApprovalResponse, error)
}

// AutoApprover always approves with allow_once.
type AutoApprover struct{}

func (AutoApprover) Approve(context.Context, ApprovalRequest) (ApprovalResponse, error) {
	return ApprovalResponse{Decision: DecisionAllowOnce}, nil
}

// DenyApprover always denies with a clear reason.
type DenyApprover struct {
	Reason string
}

func (d DenyApprover) Approve(context.Context, ApprovalRequest) (ApprovalResponse, error) {
	reason := strings.TrimSpace(d.Reason)
	if reason == "" {
		reason = "approval denied: non-interactive mode"
	}
	return ApprovalResponse{Decision: DecisionDeny, Reason: reason}, nil
}

// Gate enforces Mode, workspace boundary checks, and session-scoped allow grants.
type Gate struct {
	mu           sync.Mutex
	mode         Mode
	approver     Approver
	allowSession map[string]struct{}
	allowDir     map[string]struct{}
}

// NewGate creates a thread-safe permission gate.
func NewGate(mode Mode, approver Approver) *Gate {
	if mode == "" {
		mode = ModeAsk
	}
	if approver == nil {
		approver = DenyApprover{}
	}
	return &Gate{
		mode:         mode,
		approver:     approver,
		allowSession: make(map[string]struct{}),
		allowDir:     make(map[string]struct{}),
	}
}

// Mode returns the current permission mode.
func (g *Gate) Mode() Mode {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.mode
}

// SetMode updates the current permission mode.
func (g *Gate) SetMode(mode Mode) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch mode {
	case ModeReadOnly, ModeAsk, ModeFullAuto:
		g.mode = mode
	}
}

// SetApprover replaces the active approver callback.
func (g *Gate) SetApprover(approver Approver) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if approver == nil {
		approver = DenyApprover{}
	}
	g.approver = approver
}

// ResetSessionGrants clears all allow_session caches.
func (g *Gate) ResetSessionGrants() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.allowSession = make(map[string]struct{})
	g.allowDir = make(map[string]struct{})
}

// SessionGrants returns sorted snapshots of granted session tool names and external directories.
func (g *Gate) SessionGrants() (tools []string, dirs []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.allowSession) > 0 {
		tools = make([]string, 0, len(g.allowSession))
		for k := range g.allowSession {
			tools = append(tools, k)
		}
		sort.Strings(tools)
	}
	if len(g.allowDir) > 0 {
		dirs = make([]string, 0, len(g.allowDir))
		for k := range g.allowDir {
			dirs = append(dirs, k)
		}
		sort.Strings(dirs)
	}
	return tools, dirs
}

// CheckAndApprove evaluates whether a tool invocation is allowed and, when required,
// invokes the configured Approver.
// targetPath is used for scoping allow_session grants on out-of-workspace accesses
// so approving one external directory does not silently authorize arbitrary paths.
func (g *Gate) CheckAndApprove(ctx context.Context, req ApprovalRequest, isReadOnly bool, outOfWorkspace bool, targetPath string) (ApprovalResponse, error) {
	g.mu.Lock()
	mode := g.mode
	approver := g.approver
	_, toolGranted := g.allowSession[req.ToolName]
	dirKey := ""
	if outOfWorkspace && targetPath != "" {
		dirKey = filepath.Dir(filepath.Clean(targetPath))
	}
	_, dirGranted := g.allowDir[dirKey]
	g.mu.Unlock()

	switch mode {
	case ModeReadOnly:
		if isReadOnly && !outOfWorkspace {
			return ApprovalResponse{Decision: DecisionAllowOnce}, nil
		}
		reason := "permission mode is read_only: write operations are disabled"
		if outOfWorkspace {
			reason = "permission mode is read_only: out-of-workspace access is denied"
		}
		return ApprovalResponse{Decision: DecisionDeny, Reason: reason}, nil

	case ModeFullAuto:
		if !outOfWorkspace {
			return ApprovalResponse{Decision: DecisionAllowOnce}, nil
		}
		// Out-of-workspace access still requires explicit approval even in full_auto.
		if dirKey != "" && dirGranted {
			return ApprovalResponse{Decision: DecisionAllowSession}, nil
		}

	case ModeAsk:
		if isReadOnly && !outOfWorkspace {
			return ApprovalResponse{Decision: DecisionAllowOnce}, nil
		}
		if !outOfWorkspace && toolGranted {
			return ApprovalResponse{Decision: DecisionAllowSession}, nil
		}
		if outOfWorkspace && dirKey != "" && dirGranted {
			return ApprovalResponse{Decision: DecisionAllowSession}, nil
		}
	}

	resp, err := approver.Approve(ctx, req)
	if err != nil {
		return ApprovalResponse{Decision: DecisionDeny, Reason: err.Error()}, err
	}
	if resp.Decision == DecisionAllowSession {
		g.mu.Lock()
		if outOfWorkspace {
			if dirKey != "" {
				g.allowDir[dirKey] = struct{}{}
			}
		} else if req.ToolName != "" {
			g.allowSession[req.ToolName] = struct{}{}
		}
		g.mu.Unlock()
	}
	if resp.Decision != DecisionAllowOnce && resp.Decision != DecisionAllowSession {
		if resp.Decision == "" {
			resp.Decision = DecisionDeny
		}
		if strings.TrimSpace(resp.Reason) == "" {
			resp.Reason = "denied by user"
		}
	}
	return resp, nil
}
