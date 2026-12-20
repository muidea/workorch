package shell

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/muidea/workorch/internal/modules/blocks/shell/biz/toolchain"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	shellevents "github.com/muidea/workorch/internal/modules/blocks/shell/pkg/events"
	workspaceevents "github.com/muidea/workorch/internal/modules/kernel/workspace/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/eventcontract"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

type cachedShellCopiedInput struct {
	input   toolchain.CopiedInput
	missing bool
}

func (m *Biz) handleRuntimeValidationReadDependencies(event magicevent.Event, result magicevent.Result) {
	command, ok := shellRuntimeIngressCommand[shellevents.QueryRuntimeValidationReadDependenciesCommand](event, result)
	if !ok {
		return
	}
	if m == nil || m.runtimeAdapter == nil || command.Validate() != nil {
		setCapabilityError(result, common.ErrInvalidArgument)
		return
	}
	for _, item := range command.Items {
		receipt, found, err := m.queryRuntimeOperationReceiptWithSource(event.Context(), item.WorkspaceID, item.RunID, item.DispatchID, item.OperationID, item.Execution, &item.RuntimeOperationExecutionContext)
		if err != nil {
			setCapabilityError(result, err)
			return
		}
		if !found || runtimecontract.StableRuntimeOperationReceiptHash(receipt) != item.SourceReceiptHash ||
			(receipt.Outcome != runtimecontract.RuntimeOperationOutcomeAccepted && receipt.Outcome != runtimecontract.RuntimeOperationOutcomeRejected) ||
			!reflect.DeepEqual(receipt.Evidence.OwnerRevisionSet, &item.OriginalDependencies) || !reflect.DeepEqual(receipt.Evidence.ApplicabilityDependencies, item.ApplicabilitySource) ||
			!reflect.DeepEqual(receipt.TargetRefs, item.Operation.TargetRefs) {
			setCapabilityError(result, fmt.Errorf("%w: Shell copied-input source receipt mismatch", common.ErrConflict))
			return
		}
	}
	directory, err := m.runtimeValidationWorkspaceDirectory(event.Context(), command.WorkspaceID)
	if err != nil {
		setCapabilityError(result, err)
		return
	}
	if directory == "" || !filepath.IsAbs(directory) {
		setCapabilityError(result, common.ErrInvalidArgument)
		return
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		setCapabilityError(result, err)
		return
	}
	defer root.Close()

	fileCache := make(map[string]cachedShellCopiedInput)
	results := make([]shellevents.QueryRuntimeValidationReadDependenciesItemResult, 0, len(command.Items))
	for _, item := range command.Items {
		inputs, missing, err := observeShellValidationCopiedInputsWithRoot(event.Context(), root, item.OriginalDependencies, fileCache)
		if err != nil {
			setCapabilityError(result, err)
			return
		}
		itemResult := shellevents.QueryRuntimeValidationReadDependenciesItemResult{
			RequestID:             item.RequestID,
			IssuedAtStateRevision: item.IssuedAtStateRevision,
			SourceReceiptHash:     item.SourceReceiptHash,
			Missing:               missing,
		}
		if !missing {
			set, err := shellValidationOwnerDependencies(item.Transaction.DefinitionRevision, toolchain.CommandRequest{WorkspaceID: item.WorkspaceID, ManagedValidation: runtimecontract.RuntimeManagedValidation{RuntimeManaged: true}}, inputs)
			if err != nil {
				setCapabilityError(result, err)
				return
			}
			itemResult.CurrentDependencies = &set
		}
		results = append(results, itemResult)
	}
	output := shellevents.QueryRuntimeValidationReadDependenciesResult{Items: results}
	if _, err := output.ValidateFor(command); err != nil {
		setCapabilityError(result, err)
		return
	}
	result.Set(output, nil)
}

// Re-read only the exact originally copied selector. This is not a new tree
// inventory, an atomic cross-file snapshot, or tracing all child-process reads.
func observeShellValidationCopiedInputs(ctx context.Context, directory string, original runtimecontract.RuntimeOwnerRevisionSet) ([]toolchain.CopiedInput, bool, error) {
	if directory == "" || !filepath.IsAbs(directory) {
		return nil, false, common.ErrInvalidArgument
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	return observeShellValidationCopiedInputsWithRoot(ctx, root, original, make(map[string]cachedShellCopiedInput))
}

func observeShellValidationCopiedInputsWithRoot(ctx context.Context, root *os.Root, original runtimecontract.RuntimeOwnerRevisionSet, fileCache map[string]cachedShellCopiedInput) ([]toolchain.CopiedInput, bool, error) {
	if root == nil || len(original.Entries) == 0 || len(original.Entries) > maxObservedWorkspaceFiles {
		return nil, false, common.ErrInvalidArgument
	}
	inputs := make([]toolchain.CopiedInput, 0, len(original.Entries))
	var total int64
	for _, entry := range original.Entries {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		ref := entry.ResourceID
		if !filepath.IsLocal(ref) || filepath.ToSlash(filepath.Clean(ref)) != ref || managedValidationSandboxPathExcluded(ref) {
			return nil, false, common.ErrInvalidArgument
		}
		if cached, ok := fileCache[ref]; ok {
			if cached.missing {
				return nil, true, nil
			}
			if total+cached.input.Size > maxObservedWorkspaceBytes {
				return nil, false, fmt.Errorf("Shell copied-input observation exceeds bounded bytes")
			}
			total += cached.input.Size
			inputs = append(inputs, cached.input)
			continue
		}
		// Reject symlink/special selectors; Root also prevents concurrent links
		// from escaping the owner-supplied deliverable tree during open.
		parts := strings.Split(ref, "/")
		for index := range parts {
			info, err := root.Lstat(filepath.Join(parts[:index+1]...))
			if os.IsNotExist(err) {
				fileCache[ref] = cachedShellCopiedInput{missing: true}
				return nil, true, nil
			}
			if err != nil {
				return nil, false, err
			}
			if info.Mode()&os.ModeSymlink != 0 || (index < len(parts)-1 && !info.IsDir()) || (index == len(parts)-1 && !info.Mode().IsRegular()) {
				return nil, false, common.ErrInvalidArgument
			}
		}
		file, err := openShellDependencySelector(ctx, root, ref)
		if os.IsNotExist(err) {
			fileCache[ref] = cachedShellCopiedInput{missing: true}
			return nil, true, nil
		}
		if err != nil {
			return nil, false, err
		}
		input, readErr := observeShellValidationCopiedFile(ctx, file, ref, maxObservedWorkspaceBytes-total)
		closeErr := file.Close()
		if readErr != nil {
			return nil, false, readErr
		}
		if closeErr != nil {
			return nil, false, closeErr
		}
		fileCache[ref] = cachedShellCopiedInput{input: input}
		total += input.Size
		inputs = append(inputs, input)
	}
	return inputs, false, nil
}

func observeShellValidationCopiedFile(ctx context.Context, file *os.File, ref string, remaining int64) (toolchain.CopiedInput, error) {
	info, err := file.Stat()
	if err != nil {
		return toolchain.CopiedInput{}, err
	}
	if !info.Mode().IsRegular() {
		return toolchain.CopiedInput{}, common.ErrInvalidArgument
	}
	digest := sha256.New()
	reader := io.LimitReader(file, remaining+1)
	buffer := make([]byte, 32*1024)
	var size int64
	for {
		if err := ctx.Err(); err != nil {
			return toolchain.CopiedInput{}, err
		}
		n, err := reader.Read(buffer)
		if n > 0 {
			_, _ = digest.Write(buffer[:n])
			size += int64(n)
		}
		if size > remaining {
			return toolchain.CopiedInput{}, fmt.Errorf("Shell copied-input observation exceeds bounded bytes")
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return toolchain.CopiedInput{}, err
		}
	}
	return toolchain.CopiedInput{TargetRef: ref, ContentHash: hex.EncodeToString(digest.Sum(nil)), Size: size, Mode: uint32(info.Mode().Perm() & 0777)}, nil
}

// Caller directories cannot authorize dependency reads; the Workspace owner
// supplies the current directory at both original-selector read ingresses.
func (m *Biz) runtimeValidationWorkspaceDirectory(ctx context.Context, workspaceID common.WorkspaceID) (string, error) {
	workspaceCommand := workspaceevents.GetWorkspaceCommand{WorkspaceID: workspaceID}
	query := magicevent.NewEventWithContext(workspaceevents.TopicWorkspaceCommandGet, ModuleID, workspaceevents.CommandDestination, magicevent.NewHeader(), ctx, workspaceCommand)
	query.BindLaneKey(eventcontract.QueryLaneKey(workspaceevents.TopicWorkspaceCommandGet, eventcontract.LaneScope{WorkspaceID: string(workspaceID)}))
	response := m.SendEvent(query)
	if response == nil {
		return "", fmt.Errorf("Shell dependency workspace query returned no result")
	}
	data, queryErr := response.Get()
	if queryErr != nil {
		return "", queryErr
	}
	workspace, ok := data.(workspaceevents.WorkspaceResult)
	if !ok || workspace.ValidateFor(workspaceCommand) != nil {
		return "", common.ErrConflict
	}
	return workspace.Workspace.DeliverableDirectory, nil
}
