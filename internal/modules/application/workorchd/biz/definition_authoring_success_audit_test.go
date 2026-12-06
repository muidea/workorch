package biz

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"testing"

	magicevent "github.com/muidea/magicCommon/event"
	basebiz "github.com/muidea/workorch/internal/modules/base/biz"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	workspace "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchdefinitioncontract"
	"github.com/muidea/workorch/internal/pkg/workorchdeps"
	"github.com/muidea/workorch/internal/pkg/workorchprojectioncontract"
)

type stubSuccessAuditWorkspaceReadView struct {
	workorchprojectioncontract.WorkspaceReadView
	read func(context.Context, common.WorkspaceID, string) (workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView, error)
}

func (s stubSuccessAuditWorkspaceReadView) GetAuthoringSuccessAudit(ctx context.Context, workspaceID common.WorkspaceID, permitID string) (workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView, error) {
	return s.read(ctx, workspaceID, permitID)
}

func TestAuthoringSuccessAuditSenderRejectsInvalidRepliesAndClonesRaw(t *testing.T) {
	ctx := context.Background()
	hub := magicevent.NewHub(16)
	defer hub.Terminate(ctx)
	raw := []byte("原始成功文档\r\n\x00\xff")
	sum := sha256.Sum256(raw)
	observation := workspace.DefinitionProviderObservation{Content: raw, ObservedBytes: uint64(len(raw)), SHA256: hex.EncodeToString(sum[:]), Observed: true, Complete: true, Saved: true}
	stored := workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView{
		WorkspaceID:   "ws",
		PermitID:      "permit",
		CanonicalHash: "canonical",
		Document:      *authoringProviderObservationView(&observation),
		Wire:          *authoringProviderObservationView(&observation),
	}
	mode := "valid"
	calls := 0
	workorchdeps.RegisterWorkspaceReadView(hub, stubSuccessAuditWorkspaceReadView{
		read: func(_ context.Context, workspaceID common.WorkspaceID, permitID string) (workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView, error) {
			calls++
			if workspaceID != "ws" || permitID != "permit" {
				t.Fatal("发送端改变审计 scope")
			}
			reply := stored
			switch mode {
			case "missing":
				return workorchdefinitioncontract.DefinitionAuthoringSuccessAuditView{}, common.ErrNotFound
			case "workspace":
				reply.WorkspaceID = "other"
			case "permit":
				reply.PermitID = "other"
			case "canonical":
				reply.CanonicalHash = ""
			case "raw_hash":
				corrupted := append([]byte(nil), raw...)
				corrupted[0] ^= 1
				reply.Document.ContentBase64 = base64.StdEncoding.EncodeToString(corrupted)
			case "incomplete":
				reply.Document.Complete = false
			case "metadata_only":
				reply.Document.Saved = false
				reply.Document.ContentBase64 = ""
			}
			return reply, nil
		},
	})
	defer workorchdeps.UnregisterWorkspaceReadView(hub)
	b := &Biz{Base: basebiz.New(ModuleID, hub, nil)}
	command := workspaceevents.QueryAuthoringSuccessAuditCommand{WorkspaceID: "ws", PermitID: "permit"}
	for _, value := range []string{"missing", "workspace", "permit", "canonical", "raw_hash", "incomplete", "metadata_only"} {
		mode = value
		if _, err := b.QueryAuthoringSuccessAudit(ctx, command); err == nil {
			t.Fatalf("非法审计响应被接受：%s", mode)
		}
	}
	mode = "valid"
	result, err := b.QueryAuthoringSuccessAudit(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	result.Audit.Document.Content[0] ^= 1
	view, err := b.ReadDefinitionAuthoringSuccessAuditView(ctx, common.WorkspaceID("ws"), "permit")
	if err != nil || view.Document.ContentBase64 != base64.StdEncoding.EncodeToString(raw) || view.Wire.ContentBase64 != base64.StdEncoding.EncodeToString(raw) {
		t.Fatal("调用方改变了 owner 原文或读取编码")
	}
	before := calls
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := b.QueryAuthoringSuccessAudit(cancelled, command); err == nil {
		t.Fatal("已取消读取仍发送")
	}
	if _, err := b.QueryAuthoringSuccessAudit(ctx, workspaceevents.QueryAuthoringSuccessAuditCommand{}); err == nil || calls != before {
		t.Fatal("非法或已取消读取到达 owner")
	}
}
