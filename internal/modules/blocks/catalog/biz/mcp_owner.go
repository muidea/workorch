package catalog

import (
	magicevent "github.com/muidea/magicCommon/event"
	catalogevents "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/events"
	catalogmodel "github.com/muidea/workorch/internal/modules/blocks/catalog/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
)

// Ensure verify-boundary-contract keeps confirming aggregate CAS repository ownership.
var _ repository.MCPRegistryRepository = (repository.MCPRegistryRepository)(nil)

func (m *Biz) handleMCPCommand(ev magicevent.Event, result magicevent.Result) {
	// Every Registry topic is a synchronous command/query. Post must never
	// mutate strong owner state without a result channel.
	if result == nil {
		return
	}
	if m == nil || m.mcpSvc == nil {
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return
	}
	if ev == nil {
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
		return
	}
	if !mcpRegistryCommandSourceAllowed(ev.ID(), ev.Source()) {
		setMCPRegistryCommandInvalidResult(ev, result)
		return
	}
	ctx := ev.Context()
	switch ev.ID() {
	case catalogevents.TopicMCPCommandCreateServer:
		cmd, ok := ev.Data().(catalogevents.CreateServerCommand)
		if !ok {
			setMagicResult(result, catalogevents.CreateServerResult{}, common.ErrInvalidArgument)
			return
		}
		server, revision, err := m.mcpSvc.createServer(ctx, cmd)
		view, viewErr := catalogevents.MCPServerFromModel(server)
		setMagicResult(result, catalogevents.CreateServerResult{Server: view, RegistryRevision: revision}, firstError(err, viewErr))
	case catalogevents.TopicMCPCommandGetServer:
		cmd, ok := ev.Data().(catalogevents.GetServerCommand)
		if !ok {
			setMagicResult(result, catalogevents.GetServerResult{}, common.ErrInvalidArgument)
			return
		}
		server, revision, err := m.mcpSvc.getServer(ctx, cmd.ServerID)
		view, viewErr := catalogevents.MCPServerFromModel(server)
		setMagicResult(result, catalogevents.GetServerResult{Server: view, RegistryRevision: revision}, firstError(err, viewErr))
	case catalogevents.TopicMCPCommandUpdateServer:
		cmd, ok := ev.Data().(catalogevents.UpdateServerCommand)
		if !ok {
			setMagicResult(result, catalogevents.UpdateServerResult{}, common.ErrInvalidArgument)
			return
		}
		server, revision, err := m.mcpSvc.updateServer(ctx, cmd)
		view, viewErr := catalogevents.MCPServerFromModel(server)
		setMagicResult(result, catalogevents.UpdateServerResult{Server: view, RegistryRevision: revision}, firstError(err, viewErr))
	case catalogevents.TopicMCPCommandCreateCapability:
		cmd, ok := ev.Data().(catalogevents.CreateCapabilityCommand)
		if !ok {
			setMagicResult(result, catalogevents.CreateCapabilityResult{}, common.ErrInvalidArgument)
			return
		}
		item, revision, err := m.mcpSvc.createCapability(ctx, cmd)
		setMagicResult(result, catalogevents.CreateCapabilityResult{Capability: catalogmodel.CloneCapability(item), RegistryRevision: revision}, err)
	case catalogevents.TopicMCPCommandUpdateCapability:
		cmd, ok := ev.Data().(catalogevents.UpdateCapabilityCommand)
		if !ok {
			setMagicResult(result, catalogevents.UpdateCapabilityResult{}, common.ErrInvalidArgument)
			return
		}
		item, revision, err := m.mcpSvc.updateCapability(ctx, cmd)
		setMagicResult(result, catalogevents.UpdateCapabilityResult{Capability: catalogmodel.CloneCapability(item), RegistryRevision: revision}, err)
	case catalogevents.TopicMCPCommandReadRegistrySnapshot:
		if _, ok := ev.Data().(catalogevents.ReadRegistrySnapshotCommand); !ok {
			setMagicResult(result, catalogevents.RegistrySnapshotResult{}, common.ErrInvalidArgument)
			return
		}
		snapshot, revision, err := m.mcpSvc.registrySnapshot(ctx)
		if err == nil && ev.Source() == "application/workorchd" {
			servers, viewErr := catalogevents.MCPServersFromModels(snapshot.Servers)
			if viewErr != nil || (catalogevents.RegistrySnapshotResult{Servers: servers, Capabilities: snapshot.Capabilities, RegistryRevision: revision}).ValidatePreparation() != nil {
				setMagicResult(result, catalogevents.RegistrySnapshotResult{}, common.ErrConflict)
				return
			}
		}
		setRegistrySnapshotResult(result, snapshot, revision, err)
	case catalogevents.TopicMCPCommandEnsureDefaults:
		if _, ok := ev.Data().(catalogevents.EnsureMCPDefaultsCommand); !ok {
			setMagicResult(result, catalogevents.EnsureMCPDefaultsResult{}, common.ErrInvalidArgument)
			return
		}
		revision, err := m.mcpSvc.ensureBuiltinDefaults(ctx)
		setMagicResult(result, catalogevents.EnsureMCPDefaultsResult{Ensured: err == nil, RegistryRevision: revision}, err)
	default:
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
	}
}

func mcpRegistryCommandSourceAllowed(topic, source string) bool {
	switch topic {
	case catalogevents.TopicMCPCommandCreateServer,
		catalogevents.TopicMCPCommandUpdateServer,
		catalogevents.TopicMCPCommandCreateCapability,
		catalogevents.TopicMCPCommandUpdateCapability:
		return source == applicationContextRegistrySource
	case catalogevents.TopicMCPCommandGetServer:
		return source == applicationContextRegistrySource || source == applicationOwnerReadSource || source == mcpExecutionSource
	case catalogevents.TopicMCPCommandReadRegistrySnapshot:
		return source == mcpExecutionSource || source == "application/workorchd"
	case catalogevents.TopicMCPCommandEnsureDefaults:
		return source == systemCommandSource
	default:
		return false
	}
}

func setMCPRegistryCommandInvalidResult(ev magicevent.Event, result magicevent.Result) {
	topic := ""
	if ev != nil {
		topic = ev.ID()
	}
	switch topic {
	case catalogevents.TopicMCPCommandCreateServer:
		setMagicResult(result, catalogevents.CreateServerResult{}, common.ErrInvalidArgument)
	case catalogevents.TopicMCPCommandGetServer:
		setMagicResult(result, catalogevents.GetServerResult{}, common.ErrInvalidArgument)
	case catalogevents.TopicMCPCommandUpdateServer:
		setMagicResult(result, catalogevents.UpdateServerResult{}, common.ErrInvalidArgument)
	case catalogevents.TopicMCPCommandCreateCapability:
		setMagicResult(result, catalogevents.CreateCapabilityResult{}, common.ErrInvalidArgument)
	case catalogevents.TopicMCPCommandUpdateCapability:
		setMagicResult(result, catalogevents.UpdateCapabilityResult{}, common.ErrInvalidArgument)
	case catalogevents.TopicMCPCommandReadRegistrySnapshot:
		setMagicResult(result, catalogevents.RegistrySnapshotResult{}, common.ErrInvalidArgument)
	case catalogevents.TopicMCPCommandEnsureDefaults:
		setMagicResult(result, catalogevents.EnsureMCPDefaultsResult{}, common.ErrInvalidArgument)
	default:
		setMagicResult(result, struct{}{}, common.ErrInvalidArgument)
	}
}

func setRegistrySnapshotResult(result magicevent.Result, snapshot *catalogmodel.RegistrySnapshot, revision string, err error) {
	if err != nil {
		setMagicResult(result, catalogevents.RegistrySnapshotResult{}, err)
		return
	}
	servers, viewErr := catalogevents.MCPServersFromModels(snapshot.Servers)
	setMagicResult(result, catalogevents.RegistrySnapshotResult{Servers: servers, Capabilities: catalogmodel.CloneCapabilities(snapshot.Capabilities), RegistryRevision: revision}, viewErr)
}
