package governanceports

import (
	"context"
	"errors"
	"testing"

	governanceevents "github.com/muidea/workorch/internal/modules/kernel/governance/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
)

func clarificationOpenCommandForPortTest() governanceevents.OpenWorkspaceDefinitionClarificationRequestCommand {
	command := governanceevents.OpenWorkspaceDefinitionClarificationRequestCommand{
		SchemaVersion: governanceevents.DefinitionClarificationSchemaVersionCurrent,
		WorkspaceID:   "workspace-1", CandidateID: "workspace-definition", CandidateRevision: 1,
		CandidateHash: "candidate-hash-1", ViolationCode: "definition_one_of_unsupported", OffendingRefs: []string{"relation-1"},
		CanonicalSignatureVersion: "workspace-definition-clarification-v1", CanonicalSignature: "one-of:relation-1",
		RequiredActionKind: governanceevents.DefinitionClarificationActionRewriteAllOf,
	}
	command.CanonicalSignatureHash = governanceevents.CanonicalDefinitionClarificationSignatureHash("workspace-signature", command.CanonicalSignatureVersion, command.CanonicalSignature)
	command.TicketID = governanceevents.StableWorkspaceDefinitionClarificationTicketID(command)
	return command
}

func TestDefinitionClarificationPortRejectsMismatchedDecisionOwnerResult(t *testing.T) {
	testHub := newGovernanceMagicTestHub(t)
	command := clarificationOpenCommandForPortTest()
	testHub.subscribeDecision(governanceevents.TopicOpenWorkspaceDefinitionClarification, func(any) any {
		return governanceevents.OpenWorkspaceDefinitionClarificationRequestResult{
			TicketID: "unrelated-ticket", WorkspaceID: command.WorkspaceID, CandidateID: command.CandidateID, CandidateRevision: command.CandidateRevision,
			Disposition: governanceevents.DefinitionClarificationCreated, ClarificationRequestBindingHash: command.BindingHash(),
		}
	})
	if _, err := OpenWorkspaceDefinitionClarification(context.Background(), testHub.rawHub, command); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("mismatched Decision result err=%v, want conflict", err)
	}
}

func TestDefinitionClarificationResolutionPortRejectsMismatchedDecisionOwnerResult(t *testing.T) {
	testHub := newGovernanceMagicTestHub(t)
	open := clarificationOpenCommandForPortTest()
	command := governanceevents.ResolveWorkspaceDefinitionClarificationByAdmissionCommand{
		TicketID: open.TicketID, WorkspaceID: open.WorkspaceID,
		OldCandidateID: open.CandidateID, OldCandidateRevision: open.CandidateRevision, OldCandidateHash: open.CandidateHash,
		NewCandidateID: open.CandidateID, NewCandidateRevision: 2, NewCandidateHash: "candidate-hash-2",
		AdmissionResultHash: "admission-result-hash", DefinitionRevision: "definition-r2", StartupInputHash: "startup-r2",
	}
	seed := command.AdmissionResultHash + "\x00" + command.StartupInputHash
	resolutionID := governanceevents.StableDefinitionClarificationResolutionID(command.TicketID, seed)
	testHub.subscribeDecision(governanceevents.TopicResolveWorkspaceDefinitionClarificationByAdmission, func(any) any {
		return governanceevents.ResolveWorkspaceDefinitionClarificationByAdmissionResult{
			TicketID: command.TicketID, WorkspaceID: command.WorkspaceID, ResolutionID: resolutionID,
			ResolutionType: governanceevents.DefinitionClarificationResolutionCandidateAdjusted, Disposition: governanceevents.DefinitionClarificationResolved,
			ResolutionBindingHash: "forged-binding",
		}
	})
	if _, err := ResolveWorkspaceDefinitionClarificationByAdmission(context.Background(), testHub.rawHub, command); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("mismatched Decision resolution err=%v, want conflict", err)
	}
}

func TestDefinitionClarificationReconciliationPortRejectsMismatchedDecisionOwnerResult(t *testing.T) {
	testHub := newGovernanceMagicTestHub(t)
	oldRequest := clarificationOpenCommandForPortTest()
	newRequest := oldRequest
	newRequest.CandidateRevision = 2
	newRequest.CandidateHash = "candidate-hash-2"
	newRequest.CanonicalSignature = "one-of:relation-2"
	newRequest.CanonicalSignatureHash = governanceevents.CanonicalDefinitionClarificationSignatureHash("workspace-signature", newRequest.CanonicalSignatureVersion, newRequest.CanonicalSignature)
	newRequest.TicketID = governanceevents.StableWorkspaceDefinitionClarificationTicketID(newRequest)
	command := governanceevents.ReconcileWorkspaceDefinitionClarificationCandidateCommand{OldRequest: oldRequest, NewRequest: newRequest}
	resolutionID := governanceevents.StableDefinitionClarificationResolutionID(oldRequest.TicketID, newRequest.BindingHash())
	testHub.subscribeDecision(governanceevents.TopicReconcileWorkspaceDefinitionClarificationCandidate, func(any) any {
		return governanceevents.ReconcileWorkspaceDefinitionClarificationCandidateResult{
			WorkspaceID: oldRequest.WorkspaceID, OldTicketID: oldRequest.TicketID, OldResolutionID: resolutionID,
			NewTicketID: "unrelated-ticket", NewTicketDisposition: governanceevents.DefinitionClarificationCreated,
			NewRequestBindingHash: newRequest.BindingHash(), ReconciliationBindingHash: command.BindingHash(resolutionID),
		}
	})
	if _, err := ReconcileWorkspaceDefinitionClarificationCandidate(context.Background(), testHub.rawHub, command); !errors.Is(err, common.ErrConflict) {
		t.Fatalf("mismatched Decision reconciliation err=%v, want conflict", err)
	}
}
