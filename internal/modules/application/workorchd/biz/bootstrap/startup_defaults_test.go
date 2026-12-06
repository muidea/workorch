package bootstrap

import (
	"context"
	"errors"
	"reflect"
	"testing"

	cd "github.com/muidea/magicCommon/def"
	magicevent "github.com/muidea/magicCommon/event"
	modulecommon "github.com/muidea/workorch/internal/modules/application/workorchd/pkg/common"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
)

type ensureFailureMode string

const (
	ensureFailureMissingSubscriber ensureFailureMode = "missing-subscriber"
	ensureFailureNilResult         ensureFailureMode = "nil-result"
	ensureFailureWrongResult       ensureFailureMode = "wrong-result"
	ensureFailureOwnerError        ensureFailureMode = "owner-error"
	ensureFailureNotEnsured        ensureFailureMode = "not-ensured"
)

type scriptedEnsureHub struct {
	magicevent.Hub
	targetTopic     string
	failureMode     ensureFailureMode
	ownerError      error
	calls           []string
	invalidContract bool
}

func (s *scriptedEnsureHub) Send(ev magicevent.Event) magicevent.Result {
	s.calls = append(s.calls, ev.ID())
	if !ensureCommandMatchesContract(ev) {
		s.invalidContract = true
	}
	if ev.ID() != s.targetTopic {
		return successfulEnsureResult(ev)
	}

	switch s.failureMode {
	case ensureFailureMissingSubscriber:
		return s.Hub.Send(ev)
	case ensureFailureNilResult:
		return nil
	case ensureFailureWrongResult:
		result := magicevent.NewResult(ev.ID(), ev.Source(), ev.Destination())
		result.Set(struct{}{}, nil)
		return result
	case ensureFailureOwnerError:
		result := magicevent.NewResult(ev.ID(), ev.Source(), ev.Destination())
		result.Set(nil, &cd.Error{Code: cd.Unexpected, Message: "owner ensure failed", Cause: s.ownerError})
		return result
	case ensureFailureNotEnsured:
		result := magicevent.NewResult(ev.ID(), ev.Source(), ev.Destination())
		switch ev.ID() {
		case catalogevents.TopicSoulCommandEnsureDefaults:
			result.Set(catalogevents.EnsureSoulDefaultsResult{}, nil)
		case workspaceevents.TopicWorkspaceTemplateCommandEnsureDefaults:
			result.Set(workspaceevents.EnsureWorkspaceTemplateDefaultsResult{}, nil)
		case catalogevents.TopicMCPCommandEnsureDefaults:
			result.Set(catalogevents.EnsureMCPDefaultsResult{}, nil)
		}
		return result
	default:
		return successfulEnsureResult(ev)
	}
}

func successfulEnsureResult(ev magicevent.Event) magicevent.Result {
	result := magicevent.NewResult(ev.ID(), ev.Source(), ev.Destination())
	switch ev.ID() {
	case catalogevents.TopicSoulCommandEnsureDefaults:
		result.Set(catalogevents.EnsureSoulDefaultsResult{Ensured: true}, nil)
	case workspaceevents.TopicWorkspaceTemplateCommandEnsureDefaults:
		result.Set(workspaceevents.EnsureWorkspaceTemplateDefaultsResult{Ensured: true}, nil)
	case catalogevents.TopicMCPCommandEnsureDefaults:
		result.Set(catalogevents.EnsureMCPDefaultsResult{Ensured: true}, nil)
	default:
		result.Set(nil, &cd.Error{Code: cd.IllegalParam, Message: "unexpected ensure topic"})
	}
	return result
}

func ensureCommandMatchesContract(ev magicevent.Event) bool {
	if ev.Source() != modulecommon.StartupDefaultsSource {
		return false
	}
	switch ev.ID() {
	case catalogevents.TopicSoulCommandEnsureDefaults:
		_, ok := ev.Data().(catalogevents.EnsureSoulDefaultsCommand)
		return ok && ev.Destination() == catalogevents.CommandDestination
	case workspaceevents.TopicWorkspaceTemplateCommandEnsureDefaults:
		_, ok := ev.Data().(workspaceevents.EnsureWorkspaceTemplateDefaultsCommand)
		return ok && ev.Destination() == workspaceevents.CommandDestination
	case catalogevents.TopicMCPCommandEnsureDefaults:
		_, ok := ev.Data().(catalogevents.EnsureMCPDefaultsCommand)
		return ok && ev.Destination() == catalogevents.CommandDestination
	default:
		return false
	}
}

func TestStartupDefaultsFailsClosedForEveryEnsureContract(t *testing.T) {
	if err := EnsureStartupDefaults(context.Background(), nil); !errors.Is(err, common.ErrInvalidArgument) {
		t.Fatalf("nil hub error = %v, want invalid argument", err)
	}

	orderedTopics := []string{
		catalogevents.TopicSoulCommandEnsureDefaults,
		workspaceevents.TopicWorkspaceTemplateCommandEnsureDefaults,
		catalogevents.TopicMCPCommandEnsureDefaults,
	}
	failureModes := []ensureFailureMode{
		ensureFailureMissingSubscriber,
		ensureFailureNilResult,
		ensureFailureWrongResult,
		ensureFailureOwnerError,
		ensureFailureNotEnsured,
	}

	for targetIndex, targetTopic := range orderedTopics {
		for _, failureMode := range failureModes {
			t.Run(targetTopic+"/"+string(failureMode), func(t *testing.T) {
				baseHub := magicevent.NewHub(16)
				t.Cleanup(func() { baseHub.Terminate(context.Background()) })
				ownerErr := errors.New("injected owner error")
				hub := &scriptedEnsureHub{Hub: baseHub, targetTopic: targetTopic, failureMode: failureMode, ownerError: ownerErr}

				err := EnsureStartupDefaults(context.Background(), hub)
				if err == nil {
					t.Fatal("EnsureStartupDefaults error = nil, want fail-closed error")
				}
				if failureMode == ensureFailureOwnerError && !errors.Is(err, ownerErr) {
					t.Fatalf("EnsureStartupDefaults error = %v, want owner cause %v", err, ownerErr)
				}
				if (failureMode == ensureFailureWrongResult || failureMode == ensureFailureNotEnsured) && !errors.Is(err, common.ErrInvalidArgument) {
					t.Fatalf("EnsureStartupDefaults error = %v, want invalid argument", err)
				}
				wantCalls := orderedTopics[:targetIndex+1]
				if !reflect.DeepEqual(hub.calls, wantCalls) {
					t.Fatalf("ensure calls = %v, want fail-fast prefix %v", hub.calls, wantCalls)
				}
				if hub.invalidContract {
					t.Fatal("EnsureStartupDefaults emitted a topic, destination, source, or command type outside owner contracts")
				}
			})
		}
	}
}
