package workorchrepo

import (
	"context"
	"encoding/json"
	"errors"
	orchestratormodel "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type orchestratorWorkspaceDeletionRepository struct{ dataRoot string }

func newOrchestratorWorkspaceDeletionRepository(dataRoot string) *orchestratorWorkspaceDeletionRepository {
	return &orchestratorWorkspaceDeletionRepository{dataRoot: dataRoot}
}

func (r *orchestratorWorkspaceDeletionRepository) Create(_ context.Context, item *orchestratormodel.WorkspaceDeletion) error {
	if r == nil || item == nil || item.Validate() != nil || item.Revision != 1 {
		return common.ErrInvalidArgument
	}
	path, err := workspaceDeletionFilePath(r.dataRoot, "orchestrator", item.WorkspaceID)
	if err != nil {
		return err
	}
	lock := workspaceDeletionFileLock(path)
	lock.Lock()
	defer lock.Unlock()
	if _, err := os.Stat(path); err == nil {
		return common.ErrConflict
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeWorkspaceDeletionFile(path, orchestratormodel.CloneWorkspaceDeletion(item))
}

func (r *orchestratorWorkspaceDeletionRepository) Get(_ context.Context, workspaceID common.WorkspaceID) (*orchestratormodel.WorkspaceDeletion, error) {
	path, err := workspaceDeletionFilePath(r.dataRoot, "orchestrator", workspaceID)
	if err != nil {
		return nil, err
	}
	lock := workspaceDeletionFileLock(path)
	lock.Lock()
	defer lock.Unlock()
	item, err := readWorkspaceDeletionFile[orchestratormodel.WorkspaceDeletion](path)
	if err != nil {
		return nil, err
	}
	if item.WorkspaceID != workspaceID || item.Validate() != nil {
		return nil, common.ErrConflict
	}
	return orchestratormodel.CloneWorkspaceDeletion(item), nil
}

func (r *orchestratorWorkspaceDeletionRepository) List(_ context.Context) ([]*orchestratormodel.WorkspaceDeletion, error) {
	if r == nil || strings.TrimSpace(r.dataRoot) == "" {
		return nil, common.ErrInvalidArgument
	}
	directory := filepath.Join(r.dataRoot, "meta", "workspace-deletions", "orchestrator")
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ret := make([]*orchestratormodel.WorkspaceDeletion, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			return nil, common.ErrConflict
		}
		workspaceID := common.WorkspaceID(strings.TrimSuffix(entry.Name(), ".json"))
		item, err := r.Get(context.Background(), workspaceID)
		if err != nil {
			return nil, err
		}
		ret = append(ret, item)
	}
	sort.Slice(ret, func(i, j int) bool { return ret[i].WorkspaceID < ret[j].WorkspaceID })
	return ret, nil
}

func (r *orchestratorWorkspaceDeletionRepository) CompareAndSwap(_ context.Context, item *orchestratormodel.WorkspaceDeletion, expected uint64) error {
	if r == nil || item == nil || item.Validate() != nil || expected == 0 || item.Revision != expected+1 {
		return common.ErrInvalidArgument
	}
	path, err := workspaceDeletionFilePath(r.dataRoot, "orchestrator", item.WorkspaceID)
	if err != nil {
		return err
	}
	lock := workspaceDeletionFileLock(path)
	lock.Lock()
	defer lock.Unlock()
	current, err := readWorkspaceDeletionFile[orchestratormodel.WorkspaceDeletion](path)
	if err != nil {
		return err
	}
	if current.Validate() != nil || current.Revision != expected || current.QuiescenceIntent() != item.QuiescenceIntent() {
		return common.ErrConflict
	}
	return writeWorkspaceDeletionFile(path, orchestratormodel.CloneWorkspaceDeletion(item))
}

func (r *orchestratorWorkspaceDeletionRepository) WithWorkspaceActiveFence(ctx context.Context, workspaceID common.WorkspaceID, operation func(context.Context) error) error {
	return withWorkspaceDeletionActiveFence(ctx, r.dataRoot, "orchestrator", workspaceID, operation)
}

func (r *orchestratorWorkspaceDeletionRepository) WithWorkspacePurgeFence(ctx context.Context, scope runtimecontract.WorkspaceDeletionScope, operation func(context.Context) error) error {
	return withWorkspaceDeletionPurgeFence(ctx, r.dataRoot, "orchestrator", scope, operation)
}

var workspaceDeletionFileLocks sync.Map

func workspaceDeletionFileLock(path string) *sync.Mutex {
	key, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		key = filepath.Clean(path)
	}
	value, _ := workspaceDeletionFileLocks.LoadOrStore(key, &sync.Mutex{})
	return value.(*sync.Mutex)
}

func workspaceDeletionFilePath(dataRoot, owner string, workspaceID common.WorkspaceID) (string, error) {
	identity := strings.TrimSpace(string(workspaceID))
	if strings.TrimSpace(dataRoot) == "" || strings.TrimSpace(owner) == "" || identity == "" || filepath.Base(identity) != identity || strings.ContainsAny(identity, `/\\`) {
		return "", common.ErrInvalidArgument
	}
	return filepath.Join(dataRoot, "meta", "workspace-deletions", owner, identity+".json"), nil
}

func readWorkspaceDeletionFile[T any](path string) (*T, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	var item T
	if err := decodeCurrentJSON(data, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

func writeWorkspaceDeletionFile(path string, item any) error {
	data, err := json.Marshal(item)
	if err != nil {
		return err
	}
	return publishRepositoryFile(path, data, 0o644)
}

type workspaceDeletionMutationContextKey struct{}

type workspaceDeletionMutationContext struct {
	owner       string
	workspaceID common.WorkspaceID
}

func withWorkspaceDeletionPurgeFence(ctx context.Context, dataRoot, owner string, scope runtimecontract.WorkspaceDeletionScope, operation func(context.Context) error) error {
	scope = scope.Normalize()
	if scope.Validate() != nil || scope.Mode != runtimecontract.WorkspaceDeletionModePurge || operation == nil {
		return common.ErrInvalidArgument
	}
	path, err := workspaceDeletionFilePath(dataRoot, owner, scope.WorkspaceID)
	if err != nil {
		return err
	}
	lock := workspaceDeletionFileLock(path)
	lock.Lock()
	defer lock.Unlock()
	current, err := workspaceDeletionScope(path, owner)
	if err != nil {
		return err
	}
	if current != scope {
		return common.ErrConflict
	}
	guarded := context.WithValue(ctx, workspaceDeletionMutationContextKey{}, workspaceDeletionMutationContext{owner: owner, workspaceID: scope.WorkspaceID})
	return operation(guarded)
}

func workspaceDeletionScope(path, owner string) (runtimecontract.WorkspaceDeletionScope, error) {
	switch owner {
	case "orchestrator":
		item, err := readWorkspaceDeletionFile[orchestratormodel.WorkspaceDeletion](path)
		if err != nil || item.Validate() != nil {
			if err != nil {
				return runtimecontract.WorkspaceDeletionScope{}, err
			}
			return runtimecontract.WorkspaceDeletionScope{}, common.ErrConflict
		}
		if item.Phase != orchestratormodel.WorkspaceDeletionPhaseFenced && item.Phase != orchestratormodel.WorkspaceDeletionPhasePurged {
			return runtimecontract.WorkspaceDeletionScope{}, common.ErrConflict
		}
		return item.Scope(), nil
	default:
		return runtimecontract.WorkspaceDeletionScope{}, common.ErrInvalidArgument
	}
}

func workspaceDeletionMode(path, owner string) (string, bool, error) {
	switch owner {
	case "orchestrator":
		item, err := readWorkspaceDeletionFile[orchestratormodel.WorkspaceDeletion](path)
		if errors.Is(err, common.ErrNotFound) {
			return "", false, nil
		}
		if err != nil || item.Validate() != nil {
			if err != nil {
				return "", false, err
			}
			return "", false, common.ErrConflict
		}
		return string(item.Mode), true, nil
	default:
		return "", false, common.ErrInvalidArgument
	}
}

func withWorkspaceDeletionActiveFence(ctx context.Context, dataRoot, owner string, workspaceID common.WorkspaceID, operation func(context.Context) error) error {
	if operation == nil {
		return common.ErrInvalidArgument
	}
	if marker, ok := ctx.Value(workspaceDeletionMutationContextKey{}).(workspaceDeletionMutationContext); ok && marker.owner == owner && marker.workspaceID == workspaceID {
		return operation(ctx)
	}
	path, err := workspaceDeletionFilePath(dataRoot, owner, workspaceID)
	if err != nil {
		return err
	}
	lock := workspaceDeletionFileLock(path)
	lock.Lock()
	defer lock.Unlock()
	_, fenced, err := workspaceDeletionMode(path, owner)
	if err != nil {
		return err
	}
	if fenced {
		return common.ErrNotFound
	}
	guarded := context.WithValue(ctx, workspaceDeletionMutationContextKey{}, workspaceDeletionMutationContext{owner: owner, workspaceID: workspaceID})
	return operation(guarded)
}
