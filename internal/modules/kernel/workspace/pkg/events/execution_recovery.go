package events

import (
	"encoding/hex"
	"strings"
	"unicode/utf8"

	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type AbortUnresolvedExecutionIntentTarget struct {
	PendingRequestID   string
	PendingPayloadHash string
	Reason             string
}

func (a AbortUnresolvedExecutionIntentTarget) Validate() error {
	validIdentity := func(v string) bool {
		return v != "" && len(v) <= 256 && strings.TrimSpace(v) == v && utf8.ValidString(v) && !strings.ContainsAny(v, "\x00\r\n")
	}
	decoded, err := hex.DecodeString(a.PendingPayloadHash)
	if !validIdentity(a.PendingRequestID) || !validIdentity(a.Reason) || err != nil || len(decoded) != 32 || hex.EncodeToString(decoded) != a.PendingPayloadHash {
		return common.ErrInvalidArgument
	}
	return nil
}

// RecoverWorkspaceExecutionIntentCommand is the application POST preflight
// (and explicit operator abort-unresolved settlement command when AbortUnresolved
// is set). It has no bootstrap and cannot reserve or forward.
type RecoverWorkspaceExecutionIntentCommand struct {
	WorkspaceID     common.WorkspaceID
	RequestID       string
	Kind            runtimecontract.RuntimeExecutionIntentKind
	AbortUnresolved *AbortUnresolvedExecutionIntentTarget
}

func (c RecoverWorkspaceExecutionIntentCommand) Validate() error {
	workspaceID := string(c.WorkspaceID)
	validIdentity := func(v string) bool {
		return v != "" && len(v) <= 256 && strings.TrimSpace(v) == v && utf8.ValidString(v) && !strings.ContainsAny(v, "\x00\r\n")
	}
	if !validIdentity(workspaceID) || workspaceID == "." || workspaceID == ".." || strings.ContainsAny(workspaceID, "/\\") || !validIdentity(c.RequestID) || c.Kind != runtimecontract.RuntimeExecutionIntentRestart {
		return common.ErrInvalidArgument
	}
	if c.AbortUnresolved != nil {
		if err := c.AbortUnresolved.Validate(); err != nil {
			return err
		}
		if c.RequestID != c.AbortUnresolved.PendingRequestID {
			return common.ErrInvalidArgument
		}
	}
	return nil
}

// Nil Admission means no original for this request and no unresolved pending
// request remains, including after settling another original from its Run
// receipt. This is not a forward permit: the full ingress must still reserve.
type RecoverWorkspaceExecutionIntentResult struct {
	WorkspaceID common.WorkspaceID
	RequestID   string
	Kind        runtimecontract.RuntimeExecutionIntentKind
	Admission   *WorkspaceExecutionIntentResult
}

func (r RecoverWorkspaceExecutionIntentResult) ValidateFor(c RecoverWorkspaceExecutionIntentCommand) error {
	if c.Validate() != nil || r.WorkspaceID != c.WorkspaceID || r.RequestID != c.RequestID || r.Kind != c.Kind {
		return common.ErrConflict
	}
	if r.Admission != nil && (r.Admission.Validate() != nil || r.Admission.WorkspaceID != c.WorkspaceID || r.Admission.RequestID != c.RequestID || r.Admission.Kind != c.Kind) {
		return common.ErrConflict
	}
	return nil
}
