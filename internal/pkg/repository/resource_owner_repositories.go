package repository

import "github.com/muidea/workorch/internal/pkg/common"

type ownerRepositoryFamily uint8

const (
	ownerRepositoryFamilyResult ownerRepositoryFamily = iota + 1
	ownerRepositoryFamilyDecision
	ownerRepositoryFamilyApproval
	ownerRepositoryFamilyMemory
	ownerRepositoryFamilyEventStream
	ownerRepositoryFamilyWorkspace
)

// OwnerRepositoryBinding is an opaque, process-local identity minted by a
// backend factory for one resource-owner repository set. It carries no
// repository capability and is used only to reject independently assembled or
// mixed-backend surfaces before an owner starts.
type OwnerRepositoryBinding struct {
	token  *ownerRepositoryBindingToken
	family ownerRepositoryFamily
}

// Keep the token non-zero-sized. Distinct zero-sized allocations are allowed
// to share an address and would defeat the same-set guard.
type ownerRepositoryBindingToken struct{ marker byte }

func newOwnerRepositoryBinding(family ownerRepositoryFamily) OwnerRepositoryBinding {
	return OwnerRepositoryBinding{token: &ownerRepositoryBindingToken{marker: 1}, family: family}
}

func NewResultOwnerRepositoryBinding() OwnerRepositoryBinding {
	return newOwnerRepositoryBinding(ownerRepositoryFamilyResult)
}

func NewDecisionOwnerRepositoryBinding() OwnerRepositoryBinding {
	return newOwnerRepositoryBinding(ownerRepositoryFamilyDecision)
}

func NewApprovalOwnerRepositoryBinding() OwnerRepositoryBinding {
	return newOwnerRepositoryBinding(ownerRepositoryFamilyApproval)
}

func NewMemoryOwnerRepositoryBinding() OwnerRepositoryBinding {
	return newOwnerRepositoryBinding(ownerRepositoryFamilyMemory)
}

func NewEventStreamOwnerRepositoryBinding() OwnerRepositoryBinding {
	return newOwnerRepositoryBinding(ownerRepositoryFamilyEventStream)
}

func NewWorkspaceOwnerRepositoryBinding() OwnerRepositoryBinding {
	return newOwnerRepositoryBinding(ownerRepositoryFamilyWorkspace)
}

func (b OwnerRepositoryBinding) validFor(family ownerRepositoryFamily) bool {
	return b.token != nil && b.family == family
}

func (b OwnerRepositoryBinding) Same(other OwnerRepositoryBinding) bool {
	return b.token != nil && b.family == other.family && b.token == other.token
}

// OwnerRepositoryBound exposes only the backend construction identity. Every
// surface admitted to an owner bundle must return the same binding.
type OwnerRepositoryBound interface {
	OwnerRepositoryBinding() OwnerRepositoryBinding
}

func validateOwnerRepositorySurfaces(family ownerRepositoryFamily, binding OwnerRepositoryBinding, surfaces ...any) error {
	if !binding.validFor(family) {
		return common.ErrInvalidArgument
	}
	for _, surface := range surfaces {
		bound, ok := surface.(OwnerRepositoryBound)
		if !ok || !binding.Same(bound.OwnerRepositoryBinding()) {
			return common.ErrConflict
		}
	}
	return nil
}

// WorkspaceOwnerBackend is implemented only by a backend factory that mints
// one binding for every repository surface used by the Workspace owner. The
// aggregate prevents independently assembled Workspace/Goal/DoD/Template and
// deletion-cleaner implementations from splitting one owner across backends.
type WorkspaceOwnerBackend interface {
	WorkspaceOwnerBinding() OwnerRepositoryBinding
	WorkspaceOwnerWorkspaces() WorkspaceRepository
	WorkspaceOwnerDeletionMaterialCleaner() WorkspaceDeletionMaterialCleaner
	WorkspaceOwnerGoals() GoalRepository
	WorkspaceOwnerDoDs() DoDRepository
	WorkspaceOwnerTemplates() WorkspaceTemplateRepository
}

type WorkspaceOwnerRepositories struct {
	workspaces              WorkspaceRepository
	deletionMaterialCleaner WorkspaceDeletionMaterialCleaner
	goals                   GoalRepository
	dods                    DoDRepository
	templates               WorkspaceTemplateRepository
	binding                 OwnerRepositoryBinding
}

func NewWorkspaceOwnerRepositories(backend WorkspaceOwnerBackend) (WorkspaceOwnerRepositories, error) {
	if backend == nil {
		return WorkspaceOwnerRepositories{}, common.ErrInvalidArgument
	}
	workspaces := backend.WorkspaceOwnerWorkspaces()
	cleaner := backend.WorkspaceOwnerDeletionMaterialCleaner()
	goals := backend.WorkspaceOwnerGoals()
	dods := backend.WorkspaceOwnerDoDs()
	templates := backend.WorkspaceOwnerTemplates()
	if workspaces == nil || cleaner == nil || goals == nil || dods == nil || templates == nil {
		return WorkspaceOwnerRepositories{}, common.ErrInvalidArgument
	}
	binding := backend.WorkspaceOwnerBinding()
	if err := validateOwnerRepositorySurfaces(ownerRepositoryFamilyWorkspace, binding, workspaces, cleaner, goals, dods, templates); err != nil {
		return WorkspaceOwnerRepositories{}, err
	}
	return WorkspaceOwnerRepositories{
		workspaces:              workspaces,
		deletionMaterialCleaner: cleaner,
		goals:                   goals,
		dods:                    dods,
		templates:               templates,
		binding:                 binding,
	}, nil
}

func (r WorkspaceOwnerRepositories) Validate() error {
	if r.workspaces == nil || r.deletionMaterialCleaner == nil || r.goals == nil || r.dods == nil || r.templates == nil {
		return common.ErrInvalidArgument
	}
	return validateOwnerRepositorySurfaces(
		ownerRepositoryFamilyWorkspace,
		r.binding,
		r.workspaces,
		r.deletionMaterialCleaner,
		r.goals,
		r.dods,
		r.templates,
	)
}

func (r WorkspaceOwnerRepositories) Present() bool {
	return r.workspaces != nil || r.deletionMaterialCleaner != nil || r.goals != nil || r.dods != nil || r.templates != nil || r.binding.token != nil
}

func (r WorkspaceOwnerRepositories) Workspaces() WorkspaceRepository { return r.workspaces }
func (r WorkspaceOwnerRepositories) DeletionMaterialCleaner() WorkspaceDeletionMaterialCleaner {
	return r.deletionMaterialCleaner
}
func (r WorkspaceOwnerRepositories) Goals() GoalRepository                  { return r.goals }
func (r WorkspaceOwnerRepositories) DoDs() DoDRepository                    { return r.dods }
func (r WorkspaceOwnerRepositories) Templates() WorkspaceTemplateRepository { return r.templates }

// ResultOwnerBackend is implemented only by the memory and file backend
// aggregates. The constructor below never accepts independently supplied
// Result/Artifact repositories.
type ResultOwnerBackend interface {
	ResultOwnerBinding() OwnerRepositoryBinding
	ResultOwnerResults() ResultRepository
	ResultOwnerArtifacts() ArtifactRepository
}

type ResultOwnerRepositories struct {
	results   ResultRepository
	artifacts ArtifactRepository
	binding   OwnerRepositoryBinding
}

func NewResultOwnerRepositories(backend ResultOwnerBackend) (ResultOwnerRepositories, error) {
	if backend == nil {
		return ResultOwnerRepositories{}, common.ErrInvalidArgument
	}
	results, artifacts := backend.ResultOwnerResults(), backend.ResultOwnerArtifacts()
	if results == nil || artifacts == nil {
		return ResultOwnerRepositories{}, common.ErrInvalidArgument
	}
	binding := backend.ResultOwnerBinding()
	if err := validateOwnerRepositorySurfaces(ownerRepositoryFamilyResult, binding, results, artifacts); err != nil {
		return ResultOwnerRepositories{}, err
	}
	return ResultOwnerRepositories{results: results, artifacts: artifacts, binding: binding}, nil
}

func (r ResultOwnerRepositories) Validate() error {
	if r.results == nil || r.artifacts == nil {
		return common.ErrInvalidArgument
	}
	return validateOwnerRepositorySurfaces(ownerRepositoryFamilyResult, r.binding, r.results, r.artifacts)
}

func (r ResultOwnerRepositories) Present() bool {
	return r.results != nil || r.artifacts != nil || r.binding.token != nil
}

func (r ResultOwnerRepositories) Results() ResultRepository     { return r.results }
func (r ResultOwnerRepositories) Artifacts() ArtifactRepository { return r.artifacts }

type DecisionOwnerBackend interface {
	DecisionOwnerBinding() OwnerRepositoryBinding
	DecisionOwnerTickets() DecisionTicketRepository
	DecisionOwnerResolutions() DecisionResolutionRepository
}

type DecisionOwnerRepositories struct {
	tickets     DecisionTicketRepository
	resolutions DecisionResolutionRepository
	binding     OwnerRepositoryBinding
}

func NewDecisionOwnerRepositories(backend DecisionOwnerBackend) (DecisionOwnerRepositories, error) {
	if backend == nil {
		return DecisionOwnerRepositories{}, common.ErrInvalidArgument
	}
	tickets, resolutions := backend.DecisionOwnerTickets(), backend.DecisionOwnerResolutions()
	if tickets == nil || resolutions == nil {
		return DecisionOwnerRepositories{}, common.ErrInvalidArgument
	}
	binding := backend.DecisionOwnerBinding()
	if err := validateOwnerRepositorySurfaces(ownerRepositoryFamilyDecision, binding, tickets, resolutions); err != nil {
		return DecisionOwnerRepositories{}, err
	}
	return DecisionOwnerRepositories{tickets: tickets, resolutions: resolutions, binding: binding}, nil
}

func (r DecisionOwnerRepositories) Validate() error {
	if r.tickets == nil || r.resolutions == nil {
		return common.ErrInvalidArgument
	}
	return validateOwnerRepositorySurfaces(ownerRepositoryFamilyDecision, r.binding, r.tickets, r.resolutions)
}

func (r DecisionOwnerRepositories) Present() bool {
	return r.tickets != nil || r.resolutions != nil || r.binding.token != nil
}

func (r DecisionOwnerRepositories) Tickets() DecisionTicketRepository         { return r.tickets }
func (r DecisionOwnerRepositories) Resolutions() DecisionResolutionRepository { return r.resolutions }

type ApprovalOwnerBackend interface {
	ApprovalOwnerBinding() OwnerRepositoryBinding
	ApprovalOwnerApprovals() ApprovalRepository
}

type ApprovalOwnerRepositories struct {
	approvals ApprovalRepository
	binding   OwnerRepositoryBinding
}

func NewApprovalOwnerRepositories(backend ApprovalOwnerBackend) (ApprovalOwnerRepositories, error) {
	if backend == nil {
		return ApprovalOwnerRepositories{}, common.ErrInvalidArgument
	}
	approvals := backend.ApprovalOwnerApprovals()
	if approvals == nil {
		return ApprovalOwnerRepositories{}, common.ErrInvalidArgument
	}
	binding := backend.ApprovalOwnerBinding()
	if err := validateOwnerRepositorySurfaces(ownerRepositoryFamilyApproval, binding, approvals); err != nil {
		return ApprovalOwnerRepositories{}, err
	}
	return ApprovalOwnerRepositories{approvals: approvals, binding: binding}, nil
}

func (r ApprovalOwnerRepositories) Validate() error {
	if r.approvals == nil {
		return common.ErrInvalidArgument
	}
	return validateOwnerRepositorySurfaces(ownerRepositoryFamilyApproval, r.binding, r.approvals)
}

func (r ApprovalOwnerRepositories) Present() bool {
	return r.approvals != nil || r.binding.token != nil
}

func (r ApprovalOwnerRepositories) Approvals() ApprovalRepository { return r.approvals }

type MemoryOwnerBackend interface {
	MemoryOwnerBinding() OwnerRepositoryBinding
	MemoryOwnerItems() MemoryItemRepository
	MemoryOwnerRecallTraces() MemoryRecallTraceRepository
}

type MemoryOwnerRepositories struct {
	items        MemoryItemRepository
	recallTraces MemoryRecallTraceRepository
	binding      OwnerRepositoryBinding
}

func NewMemoryOwnerRepositories(backend MemoryOwnerBackend) (MemoryOwnerRepositories, error) {
	if backend == nil {
		return MemoryOwnerRepositories{}, common.ErrInvalidArgument
	}
	items, traces := backend.MemoryOwnerItems(), backend.MemoryOwnerRecallTraces()
	if items == nil || traces == nil {
		return MemoryOwnerRepositories{}, common.ErrInvalidArgument
	}
	binding := backend.MemoryOwnerBinding()
	if err := validateOwnerRepositorySurfaces(ownerRepositoryFamilyMemory, binding, items, traces); err != nil {
		return MemoryOwnerRepositories{}, err
	}
	return MemoryOwnerRepositories{items: items, recallTraces: traces, binding: binding}, nil
}

func (r MemoryOwnerRepositories) Validate() error {
	if r.items == nil || r.recallTraces == nil {
		return common.ErrInvalidArgument
	}
	return validateOwnerRepositorySurfaces(ownerRepositoryFamilyMemory, r.binding, r.items, r.recallTraces)
}

func (r MemoryOwnerRepositories) Present() bool {
	return r.items != nil || r.recallTraces != nil || r.binding.token != nil
}

func (r MemoryOwnerRepositories) Items() MemoryItemRepository               { return r.items }
func (r MemoryOwnerRepositories) RecallTraces() MemoryRecallTraceRepository { return r.recallTraces }

type EventStreamOwnerBackend interface {
	EventStreamOwnerBinding() OwnerRepositoryBinding
	EventStreamOwnerEventRecords() EventRecordRepository
}

type EventStreamOwnerRepositories struct {
	eventRecords EventRecordRepository
	binding      OwnerRepositoryBinding
}

func NewEventStreamOwnerRepositories(backend EventStreamOwnerBackend) (EventStreamOwnerRepositories, error) {
	if backend == nil {
		return EventStreamOwnerRepositories{}, common.ErrInvalidArgument
	}
	records := backend.EventStreamOwnerEventRecords()
	if records == nil {
		return EventStreamOwnerRepositories{}, common.ErrInvalidArgument
	}
	binding := backend.EventStreamOwnerBinding()
	if err := validateOwnerRepositorySurfaces(ownerRepositoryFamilyEventStream, binding, records); err != nil {
		return EventStreamOwnerRepositories{}, err
	}
	return EventStreamOwnerRepositories{eventRecords: records, binding: binding}, nil
}

func (r EventStreamOwnerRepositories) Validate() error {
	if r.eventRecords == nil {
		return common.ErrInvalidArgument
	}
	return validateOwnerRepositorySurfaces(ownerRepositoryFamilyEventStream, r.binding, r.eventRecords)
}

func (r EventStreamOwnerRepositories) Present() bool {
	return r.eventRecords != nil || r.binding.token != nil
}

func (r EventStreamOwnerRepositories) EventRecords() EventRecordRepository { return r.eventRecords }
