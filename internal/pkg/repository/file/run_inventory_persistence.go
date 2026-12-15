package file

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	run "github.com/muidea/workorch/internal/modules/blocks/run/pkg/models"
	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/workorchgovernancecontract"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// The existing file cache can retain the original physical Run image until an
// aggregate consumer actually requests it. This is one representation of the
// same file, not a persisted summary or an accepted-business-result cache.
// Inventory consumers never receive a Run assembled from these projections.
type runInventoryPhysicalMap map[common.RunID]runInventoryPhysicalImage

type runPhysicalDiskSpanCache struct {
	path            string
	bootstrapBytes  []byte
	bootstrapBlobs  []string
	stateFieldBytes [len(rc.RuntimeStateJSONSpans{}.Fields)][]byte
	stateFieldBlobs [len(rc.RuntimeStateJSONSpans{}.Fields)][]string
}

type runInventoryPhysicalImage struct {
	raw                  json.RawMessage
	bootstrapRaw         json.RawMessage
	stateRaw             json.RawMessage
	stateSpans           *rc.RuntimeStateJSONSpans
	diskCache            *runPhysicalDiskSpanCache
	alloc                []byte
	prevAlloc            []byte
	rawCanonical         bool
	metadata             run.Run
	stateRevision        uint64
	hasState             bool
	hasBootstrap         bool
	hasReplacementIntent bool
	replacementRequestID string
	hasTerminalDelivery  bool
	memorySelection      *workorchgovernancecontract.RecallSelectionEvidence
	providerSelection    *rc.ProviderInferenceSelection
	envelope             *run.RunPreparationEnvelope
	aggregate            *run.Run
}

func canReuseValidatedRunBootstraps(cached *run.Run, item *run.Run) bool {
	return cached != nil && item != nil &&
		rc.RuntimeRawEqual(cached.RuntimeBootstrap, item.RuntimeBootstrap) &&
		rc.RuntimeRawEqual(cached.ReplacementIntent, item.ReplacementIntent) &&
		rc.RuntimeRawEqual(cached.RetiredReplacementIntents, item.RetiredReplacementIntents) &&
		rc.RuntimeRawEqual(cached.ExecutionIntentReceipts, item.ExecutionIntentReceipts)
}

func hasCachedValidatedRunBootstraps(path string, item *run.Run) bool {
	if item == nil || item.ID == "" {
		return false
	}
	cache := mapCacheEntry(path)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if !cache.loaded {
		return false
	}
	items, ok := cache.items.(runInventoryPhysicalMap)
	if !ok {
		return false
	}
	image, found := items[item.ID]
	if !found || image.aggregate == nil {
		return false
	}
	return canReuseValidatedRunBootstraps(image.aggregate, item)
}

func cloneRunWithSharedRuntimeHistoryAndStoredBootstrap(item *run.Run, current *run.Run) *run.Run {
	if item != nil && current != nil && current.RuntimeBootstrap != nil && item.RuntimeBootstrap != nil &&
		rc.RuntimeRawEqual(*current.RuntimeBootstrap, *item.RuntimeBootstrap) {
		shallow := *item
		shallow.RuntimeBootstrap = nil
		stored := run.CloneRunWithSharedRuntimeHistory(&shallow)
		stored.RuntimeBootstrap = current.RuntimeBootstrap
		return stored
	}
	return run.CloneRunWithSharedRuntimeHistory(item)
}

func detachRunForCASRead(src *run.Run) run.Run {
	if src == nil {
		return run.Run{}
	}
	shallow := *src
	shallow.RuntimeBootstrap = nil
	detached := run.CloneRunWithSharedRuntimeHistory(&shallow)
	detached.RuntimeBootstrap = src.RuntimeBootstrap
	return *detached
}

type runInventoryPersistenceAlias run.Run
type runInventoryPersistenceWire struct {
	runInventoryPersistenceAlias
	RuntimeState              inventoryJSONView
	RuntimeBootstrap          inventoryJSONView
	ReplacementIntent         inventoryJSONView
	RetiredReplacementIntents inventoryJSONView
	ExecutionIntentReceipts   inventoryJSONView
	TerminalDelivery          inventoryJSONView
}

type runPreparationEnvelopeWire struct {
	runInventoryPersistenceAlias
	RuntimeState inventoryJSONView
}

// Projection views borrow the immutable decoder image instead of copying each
// opaque Runtime/receipt body. No view escapes through an owner result.
type inventoryJSONView []byte

func (v *inventoryJSONView) UnmarshalJSON(raw []byte) error { *v = raw; return nil }

func decodeRunPreparationEnvelopeFromPersistenceWire(wire runInventoryPersistenceWire) (*run.RunPreparationEnvelope, error) {
	item := run.Run(wire.runInventoryPersistenceAlias)
	for _, field := range []struct {
		raw  inventoryJSONView
		dest any
	}{
		{wire.RuntimeBootstrap, &item.RuntimeBootstrap},
		{wire.ReplacementIntent, &item.ReplacementIntent},
		{wire.RetiredReplacementIntents, &item.RetiredReplacementIntents},
		{wire.ExecutionIntentReceipts, &item.ExecutionIntentReceipts},
		{wire.TerminalDelivery, &item.TerminalDelivery},
	} {
		trimmed := bytes.TrimSpace(field.raw)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			continue
		}
		if err := decodeCurrentJSON(trimmed, field.dest); err != nil {
			return nil, err
		}
	}
	env, err := run.PreparationEnvelopeFromRun(&item)
	if err != nil {
		return nil, err
	}
	return &env, nil
}

type terminalDecodeKey struct {
	path             string
	id               common.RunID
	revision         uint64
	runtimeStateHash string
}

type terminalDecodeLRUEntry struct {
	key terminalDecodeKey
	run *run.Run
}

type terminalDecodeInflightCall struct {
	done chan struct{}
	run  *run.Run
	err  error
}

const maxTerminalDecodeCacheEntries = 2

var (
	terminalDecodeMu       sync.Mutex
	terminalDecodeLRU      []terminalDecodeLRUEntry
	terminalDecodeInflight = map[terminalDecodeKey]*terminalDecodeInflightCall{}
)

func lookupTerminalDecodeCache(key terminalDecodeKey) *run.Run {
	terminalDecodeMu.Lock()
	defer terminalDecodeMu.Unlock()
	for idx := range terminalDecodeLRU {
		if terminalDecodeLRU[idx].key == key {
			entry := terminalDecodeLRU[idx]
			if idx != 0 {
				copy(terminalDecodeLRU[1:idx+1], terminalDecodeLRU[:idx])
				terminalDecodeLRU[0] = entry
			}
			return entry.run
		}
	}
	return nil
}

func storeTerminalDecodeCache(key terminalDecodeKey, item *run.Run) {
	if item == nil {
		return
	}
	terminalDecodeMu.Lock()
	defer terminalDecodeMu.Unlock()
	for idx := range terminalDecodeLRU {
		if terminalDecodeLRU[idx].key == key {
			terminalDecodeLRU[idx].run = item
			return
		}
	}
	if len(terminalDecodeLRU) >= maxTerminalDecodeCacheEntries {
		copy(terminalDecodeLRU[1:], terminalDecodeLRU[:len(terminalDecodeLRU)-1])
		terminalDecodeLRU[0] = terminalDecodeLRUEntry{key: key, run: item}
		return
	}
	terminalDecodeLRU = append([]terminalDecodeLRUEntry{{key: key, run: item}}, terminalDecodeLRU...)
}

func evictTerminalDecodeCache(path string, id common.RunID) {
	cleanPath := filepath.Clean(path)
	terminalDecodeMu.Lock()
	defer terminalDecodeMu.Unlock()
	kept := terminalDecodeLRU[:0]
	for _, entry := range terminalDecodeLRU {
		if entry.key.path == cleanPath && (id == "" || entry.key.id == id) {
			continue
		}
		kept = append(kept, entry)
	}
	terminalDecodeLRU = kept
}

func splitCompactRunNonStateJSON(path string, compactRaw []byte) ([]byte, json.RawMessage, error) {
	trimmed := bytes.TrimSpace(compactRaw)
	if len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		expanded, err := expandRunPhysicalBlobs(path, compactRaw)
		return expanded, nil, err
	}
	ranges, keys, err := scanJSONObjectFieldRanges(trimmed, 0, len(trimmed))
	if err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	out.Grow(len(trimmed))
	cursor := 0
	var compactState json.RawMessage
	for idx, r := range ranges {
		vStart, vEnd := r[1], r[2]
		out.Write(trimmed[cursor:vStart])
		if keys[idx] == "RuntimeState" {
			compactState = trimmed[vStart:vEnd]
			out.WriteString("null")
		} else {
			out.Write(trimmed[vStart:vEnd])
		}
		cursor = vEnd
	}
	out.Write(trimmed[cursor:])
	nonStateExpanded, err := expandRunPhysicalBlobs(path, out.Bytes())
	if err != nil {
		return nil, nil, err
	}
	return nonStateExpanded, compactState, nil
}

func readRunInventoryPhysicalImage(raw json.RawMessage) (runInventoryPhysicalImage, error) {
	image, state, err := decodeRunInventoryImageHeader(raw)
	if err != nil {
		return runInventoryPhysicalImage{}, err
	}
	image.raw = raw
	if err := validateInlineRuntimeStateImage(&image, state); err != nil {
		return runInventoryPhysicalImage{}, err
	}
	return image, nil
}

func decodeRunInventoryImageHeader(nonStateRaw []byte) (runInventoryPhysicalImage, []byte, error) {
	var wire runInventoryPersistenceWire
	if err := decodeCurrentJSON(nonStateRaw, &wire); err != nil {
		return runInventoryPhysicalImage{}, nil, err
	}
	image := runInventoryPhysicalImage{metadata: run.Run(wire.runInventoryPersistenceAlias)}
	bootstrap := bytes.TrimSpace(wire.RuntimeBootstrap)
	image.hasBootstrap = len(bootstrap) > 0 && !bytes.Equal(bootstrap, []byte("null"))
	if image.hasBootstrap {
		var selection struct {
			Activation struct {
				MemorySelection   *workorchgovernancecontract.RecallSelectionEvidence
				ProviderSelection rc.ProviderInferenceSelection
			}
		}
		if err := json.Unmarshal(bootstrap, &selection); err != nil {
			return runInventoryPhysicalImage{}, nil, err
		}
		image.memorySelection = selection.Activation.MemorySelection
		provider := selection.Activation.ProviderSelection.Normalized()
		if provider.Validate() == nil {
			image.providerSelection = &provider
		}
	}
	terminalDelivery := bytes.TrimSpace(wire.TerminalDelivery)
	image.hasTerminalDelivery = len(terminalDelivery) > 0 && !bytes.Equal(terminalDelivery, []byte("null"))
	replacement := bytes.TrimSpace(wire.ReplacementIntent)
	if len(replacement) > 0 && !bytes.Equal(replacement, []byte("null")) {
		var selected struct {
			RequestID string
			State     run.ReplacementIntentState
			Recovery  struct{ State run.ReplacementRecoveryState }
		}
		if err := json.Unmarshal(replacement, &selected); err != nil {
			return runInventoryPhysicalImage{}, nil, err
		}
		image.hasReplacementIntent = true
		image.replacementRequestID = selected.RequestID
		image.metadata.ReplacementIntent = &run.ReplacementIntent{
			RequestID: selected.RequestID,
			State:     selected.State,
			Recovery:  run.ReplacementRecoveryLease{State: selected.Recovery.State},
		}
	}
	if env, envErr := decodeRunPreparationEnvelopeFromPersistenceWire(wire); envErr == nil {
		image.envelope = env
	}
	return image, bytes.TrimSpace(wire.RuntimeState), nil
}

func validateInlineRuntimeStateImage(image *runInventoryPhysicalImage, state []byte) error {
	image.hasState = len(state) != 0 && !bytes.Equal(state, []byte("null"))
	if !image.hasState {
		if image.metadata.RuntimeStateHash != "" {
			return run.ErrRuntimeStateIntegrity
		}
		return nil
	}
	// Physical integrity is independent of business adjudication. The persisted
	// encoder emits canonical field order; whitespace framing is not part of its
	// JSON fingerprint. No historical Runtime object graph is constructed here.
	h := sha256.New()
	quoted, escaped := false, false
	start := 0
	for i, c := range state {
		if quoted {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
		} else if c == '"' {
			quoted = true
		} else if c == ' ' || c == '\n' || c == '\r' || c == '\t' {
			_, _ = h.Write(state[start:i])
			start = i + 1
		}
	}
	_, _ = h.Write(state[start:])
	if image.metadata.RuntimeStateHash == "" || image.metadata.RuntimeStateHash != "runtime-state-"+hex.EncodeToString(h.Sum(nil)) {
		return run.ErrRuntimeStateIntegrity
	}
	var coordinate struct{ StateRevision uint64 }
	if err := json.Unmarshal(state, &coordinate); err != nil {
		return err
	}
	image.stateRevision = coordinate.StateRevision
	return nil
}

func readRunInventoryPhysicalImageFromCompact(path string, compactRaw json.RawMessage, keepExpandedRaw bool) (runInventoryPhysicalImage, error) {
	if !bytes.Contains(compactRaw, runPhysicalBlobMarker) && !bytes.Contains(compactRaw, runPhysicalBlobChunkMarker) {
		return readRunInventoryPhysicalImage(compactRaw)
	}
	nonStateExpanded, compactState, err := splitCompactRunNonStateJSON(path, compactRaw)
	if err != nil {
		return runInventoryPhysicalImage{}, err
	}
	image, _, err := decodeRunInventoryImageHeader(nonStateExpanded)
	if err != nil {
		return runInventoryPhysicalImage{}, err
	}
	state := bytes.TrimSpace(compactState)
	image.hasState = len(state) != 0 && !bytes.Equal(state, []byte("null"))
	if !image.hasState {
		if image.metadata.RuntimeStateHash != "" {
			return runInventoryPhysicalImage{}, run.ErrRuntimeStateIntegrity
		}
	} else {
		var coordinate struct{ StateRevision uint64 }
		if err := json.Unmarshal(state, &coordinate); err != nil {
			return runInventoryPhysicalImage{}, err
		}
		computedHash, err := streamCanonicalRuntimeStateHash(newRunPhysicalBlobExpandReader(path, state))
		if err != nil {
			return runInventoryPhysicalImage{}, err
		}
		if image.metadata.RuntimeStateHash == "" || image.metadata.RuntimeStateHash != computedHash {
			return runInventoryPhysicalImage{}, run.ErrRuntimeStateIntegrity
		}
		image.stateRevision = coordinate.StateRevision
	}
	if keepExpandedRaw {
		expandedFull, err := expandRunPhysicalBlobs(path, compactRaw)
		if err != nil {
			return runInventoryPhysicalImage{}, err
		}
		image.raw = expandedFull
	}
	return image, nil
}

func (image runInventoryPhysicalImage) inventory() run.RunInventoryItem {
	fact := run.InventoryFromRun(&image.metadata)
	fact.HasRuntimeState, fact.RuntimeStateRevision = image.hasState, image.stateRevision
	fact.HasRuntimeBootstrap = image.hasBootstrap
	fact.HasReplacementIntent = image.hasReplacementIntent
	fact.ReplacementRequestID = image.replacementRequestID
	fact.HasTerminalDelivery = image.hasTerminalDelivery
	fact.ActivationMemorySelection = workorchgovernancecontract.CloneRecallSelectionEvidence(image.memorySelection)
	if image.providerSelection != nil {
		s := *image.providerSelection
		fact.SealedLLMSelection = &s
	}
	return fact
}

func runtimeStateHasPendingTerminalDeliveryAcks(state *rc.RuntimeStateRecord) bool {
	if state == nil || state.TerminalMaterialSeal == nil {
		return false
	}
	deliveryID := state.TerminalMaterialSeal.Identity.TerminalDeliveryID
	if deliveryID == "" {
		return false
	}
	var gotResult, gotWorkspace, gotRun bool
	for _, ack := range state.DeliveryAcknowledgements {
		if ack.TerminalDeliveryID != deliveryID {
			continue
		}
		switch ack.Owner {
		case rc.RuntimeDeliveryOwnerResult:
			gotResult = true
		case rc.RuntimeDeliveryOwnerWorkspace:
			gotWorkspace = true
		case rc.RuntimeDeliveryOwnerRun:
			gotRun = true
		}
	}
	return !(gotResult && gotWorkspace && gotRun)
}

func shouldKeepTerminalRunCached(img runInventoryPhysicalImage) bool {
	if img.hasReplacementIntent && img.metadata.ReplacementIntent != nil {
		state := img.metadata.ReplacementIntent.State
		if state != run.ReplacementIntentCompleted && state != run.ReplacementIntentClarificationResolutionRejected {
			return true
		}
	}
	if img.aggregate != nil && runtimeStateHasPendingTerminalDeliveryAcks(img.aggregate.RuntimeState) {
		return true
	}
	return false
}

func compactTerminalRunPhysicalMap(images runInventoryPhysicalMap) {
	if len(images) == 0 {
		return
	}
	singleRun := len(images) == 1
	for id, img := range images {
		if !fileRunStateIsTerminal(img.metadata.State) || shouldKeepTerminalRunCached(img) {
			continue
		}
		img.aggregate = nil
		img.prevAlloc = nil
		if singleRun {
			// A completed single-Run file only needs lightweight inventory metadata in
			// memory; full aggregates are decoded from canonical disk bytes on demand.
			img.raw = nil
			img.bootstrapRaw = nil
			img.stateRaw = nil
			img.stateSpans = nil
			img.diskCache = nil
			img.alloc = nil
			img.rawCanonical = false
		}
		images[id] = img
	}
}

func decodeRunPhysicalImage(ctx context.Context, path string, id common.RunID, image runInventoryPhysicalImage) (*run.Run, error) {
	if image.aggregate != nil {
		return image.aggregate, nil
	}
	if len(image.raw) != 0 {
		var item run.Run
		if err := decodeCurrentJSON(image.raw, &item); err != nil {
			return nil, err
		}
		rc.InternImmutableRuntimeStateHistory(item.RuntimeState)
		if err := validateRunMapIntegrity(map[common.RunID]run.Run{id: item}); err != nil {
			return nil, err
		}
		return &item, nil
	}
	key := terminalDecodeKey{
		path:             filepath.Clean(path),
		id:               id,
		revision:         image.metadata.Revision,
		runtimeStateHash: image.metadata.RuntimeStateHash,
	}
	if key.revision != 0 || key.runtimeStateHash != "" {
		if cached := lookupTerminalDecodeCache(key); cached != nil {
			return cached, nil
		}
	}
	terminalDecodeMu.Lock()
	if existing := terminalDecodeInflight[key]; existing != nil {
		terminalDecodeMu.Unlock()
		if ctx != nil {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-existing.done:
				return existing.run, existing.err
			}
		}
		<-existing.done
		return existing.run, existing.err
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			terminalDecodeMu.Unlock()
			return nil, err
		}
	}
	call := &terminalDecodeInflightCall{done: make(chan struct{})}
	terminalDecodeInflight[key] = call
	terminalDecodeMu.Unlock()

	var decoded *run.Run
	var decodeErr error
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				decoded = nil
				decodeErr = fmt.Errorf("%w: run physical decode panic: %v", common.ErrConflict, recovered)
			}
			terminalDecodeMu.Lock()
			delete(terminalDecodeInflight, key)
			call.run, call.err = decoded, decodeErr
			close(call.done)
			terminalDecodeMu.Unlock()
		}()
		decoded, decodeErr = decodeRunPhysicalFromDiskStreaming(path, id)
	}()

	if decodeErr == nil && decoded != nil && (key.revision != 0 || key.runtimeStateHash != "") {
		storeTerminalDecodeCache(key, decoded)
	}
	return decoded, decodeErr
}

func decodeRunPhysicalFromDiskStreaming(path string, id common.RunID) (*run.Run, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	originals := map[common.RunID]json.RawMessage{}
	if err := json.Unmarshal(data, &originals); err != nil {
		return nil, err
	}
	compactRaw, found := originals[id]
	if !found {
		return nil, common.ErrNotFound
	}
	var item run.Run
	if err := decodeCurrentJSONReader(newRunPhysicalBlobExpandReader(path, compactRaw), &item); err != nil {
		return nil, err
	}
	rc.InternImmutableRuntimeStateHistory(item.RuntimeState)
	if err := validateRunMapIntegrity(map[common.RunID]run.Run{id: item}); err != nil {
		return nil, err
	}
	return &item, nil
}

func loadRunInventory(path string) ([]run.RunInventoryItem, error) {
	cache := mapCacheEntry(path)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if !cache.loaded {
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		originals := map[common.RunID]json.RawMessage{}
		if err == nil {
			if err := json.Unmarshal(data, &originals); err != nil {
				return nil, err
			}
		}
		keepExpandedRaw := len(originals) > 1
		physical := make(runInventoryPhysicalMap, len(originals))
		for id, compactRaw := range originals {
			image, err := readRunInventoryPhysicalImageFromCompact(path, compactRaw, keepExpandedRaw)
			if err != nil {
				return nil, fmt.Errorf("load Run %q inventory: %w", id, err)
			}
			if image.metadata.ID != id {
				image.envelope = nil
			}
			physical[id] = image
		}
		compactTerminalRunPhysicalMap(physical)
		cache.items, cache.loaded = physical, true
	}
	switch items := cache.items.(type) {
	case map[common.RunID]run.Run:
		facts := make([]run.RunInventoryItem, 0, len(items))
		for _, item := range items {
			facts = append(facts, run.InventoryFromRun(&item))
		}
		return facts, nil
	case runInventoryPhysicalMap:
		facts := make([]run.RunInventoryItem, 0, len(items))
		for _, item := range items {
			facts = append(facts, item.inventory())
		}
		return facts, nil
	default:
		return nil, fmt.Errorf("file repository cache type mismatch for %s", path)
	}
}

// Materialization occurs only for a full aggregate read/write. It consumes the
// exact original bytes and the existing complete physical/shape gate. It never
// rebuilds Runtime semantic authority or modifies the persisted file.
func decodeRunPreparationEnvelopeImage(path string, id common.RunID, originals *map[common.RunID]json.RawMessage, image runInventoryPhysicalImage) (*run.RunPreparationEnvelope, error) {
	if image.envelope != nil {
		env := image.envelope.Clone()
		return &env, nil
	}
	if image.aggregate != nil {
		env, err := run.PreparationEnvelopeFromRun(image.aggregate)
		if err != nil {
			return nil, err
		}
		return &env, nil
	}
	raw := image.raw
	if len(raw) == 0 {
		if *originals == nil {
			data, err := os.ReadFile(path)
			if err != nil {
				if os.IsNotExist(err) {
					return nil, common.ErrNotFound
				}
				return nil, err
			}
			parsed := map[common.RunID]json.RawMessage{}
			if err := json.Unmarshal(data, &parsed); err != nil {
				return nil, err
			}
			*originals = parsed
		}
		compactRaw, found := (*originals)[id]
		if !found {
			return nil, common.ErrNotFound
		}
		nonStateExpanded, _, err := splitCompactRunNonStateJSON(path, compactRaw)
		if err != nil {
			return nil, err
		}
		raw = nonStateExpanded
	}
	var wire runPreparationEnvelopeWire
	if err := decodeCurrentJSON(raw, &wire); err != nil {
		return nil, err
	}
	item := run.Run(wire.runInventoryPersistenceAlias)
	if item.ID != id {
		return nil, fmt.Errorf("%w: persisted run key %q does not match id %q", common.ErrConflict, id, item.ID)
	}
	env, err := run.PreparationEnvelopeFromRun(&item)
	if err != nil {
		return nil, err
	}
	return &env, nil
}

func loadRunPreparationEnvelopesForPath(path string, workspaceID common.WorkspaceID, heads map[common.WorkspaceID]runWorkspacePersistenceHead, checkWatermarks bool) ([]run.RunPreparationEnvelope, error) {
	if _, err := loadRunInventory(path); err != nil {
		return nil, err
	}
	cache := mapCacheEntry(path)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	switch items := cache.items.(type) {
	case map[common.RunID]run.Run:
		if checkWatermarks {
			if err := validatePersistedRunGenerationWatermarks(items, heads); err != nil {
				return nil, err
			}
		}
		ret := make([]run.RunPreparationEnvelope, 0, len(items))
		for id := range items {
			item := items[id]
			env, err := run.PreparationEnvelopeFromRun(&item)
			if err != nil {
				return nil, err
			}
			if workspaceID == "" || env.WorkspaceID == workspaceID {
				ret = append(ret, env)
			}
		}
		return ret, nil
	case runInventoryPhysicalMap:
		if checkWatermarks {
			if err := validatePersistedRunGenerationWatermarksPhysical(items, heads); err != nil {
				return nil, err
			}
		}
		var originals map[common.RunID]json.RawMessage
		ret := make([]run.RunPreparationEnvelope, 0, len(items))
		for id, image := range items {
			env, err := decodeRunPreparationEnvelopeImage(path, id, &originals, image)
			if err != nil {
				return nil, err
			}
			if image.envelope == nil {
				cached := env.Clone()
				image.envelope = &cached
				items[id] = image
			}
			if workspaceID == "" || env.WorkspaceID == workspaceID {
				ret = append(ret, env.Clone())
			}
		}
		return ret, nil
	default:
		return nil, fmt.Errorf("file repository cache type mismatch for %s", path)
	}
}

func (r *RunRepository) ReadPreparationEnvelopes(ctx context.Context) ([]run.RunPreparationEnvelope, error) {
	if ctx == nil {
		return nil, common.ErrInvalidArgument
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return loadRunPreparationEnvelopesForPath(r.path, "", nil, false)
}

func materializeRunInventoryImages(images runInventoryPhysicalMap) (map[common.RunID]run.Run, error) {
	items := make(map[common.RunID]run.Run, len(images))
	for id, image := range images {
		if image.aggregate != nil {
			items[id] = *image.aggregate
			continue
		}
		var item run.Run
		if err := decodeCurrentJSON(image.raw, &item); err != nil {
			return nil, err
		}
		items[id] = item
	}
	if err := validateRunMapIntegrity(items); err != nil {
		return nil, err
	}
	return items, nil
}

// Borrow only while holding the owning repository lock. Metadata consumers
// project their detached result before releasing that lock; no original escapes.
func loadRunOriginalByID(ctx context.Context, path string, workspaceID common.WorkspaceID, id common.RunID) (*run.Run, error) {
	if _, err := loadRunInventory(path); err != nil {
		return nil, err
	}
	cache := mapCacheEntry(path)
	cache.mu.Lock()
	switch items := cache.items.(type) {
	case map[common.RunID]run.Run:
		item, found := items[id]
		cache.mu.Unlock()
		if !found || workspaceID != "" && item.WorkspaceID != workspaceID {
			return nil, common.ErrNotFound
		}
		return &item, nil
	case runInventoryPhysicalMap:
		image, found := items[id]
		if !found || workspaceID != "" && image.metadata.WorkspaceID != workspaceID {
			cache.mu.Unlock()
			return nil, common.ErrNotFound
		}
		if image.aggregate != nil {
			agg := image.aggregate
			cache.mu.Unlock()
			return agg, nil
		}
		cache.mu.Unlock()

		decoded, err := decodeRunPhysicalImage(ctx, path, id, image)
		if err != nil {
			return nil, err
		}
		if !fileRunStateIsTerminal(decoded.State) {
			cache.mu.Lock()
			if curItems, ok := cache.items.(runInventoryPhysicalMap); ok {
				if curImg, stillFound := curItems[id]; stillFound && curImg.aggregate == nil &&
					curImg.metadata.Revision == image.metadata.Revision &&
					curImg.metadata.RuntimeStateHash == image.metadata.RuntimeStateHash {
					curImg.aggregate = decoded
					curItems[id] = curImg
				}
			}
			cache.mu.Unlock()
		}
		return decoded, nil
	default:
		cache.mu.Unlock()
		return nil, fmt.Errorf("file repository cache type mismatch for %s", path)
	}
}

func loadRunCASPreconditionByID(path string, workspaceID common.WorkspaceID, id common.RunID) (uint64, common.RunState, error) {
	if _, err := loadRunInventory(path); err != nil {
		return 0, "", err
	}
	cache := mapCacheEntry(path)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	switch items := cache.items.(type) {
	case map[common.RunID]run.Run:
		item, found := items[id]
		if !found || (workspaceID != "" && item.WorkspaceID != workspaceID) || item.WorkspaceID == "" || item.ID == "" {
			return 0, "", common.ErrNotFound
		}
		return item.Revision, item.State, nil
	case runInventoryPhysicalMap:
		image, found := items[id]
		if !found || (workspaceID != "" && image.metadata.WorkspaceID != workspaceID) || image.metadata.WorkspaceID == "" || image.metadata.ID == "" {
			return 0, "", common.ErrNotFound
		}
		return image.metadata.Revision, image.metadata.State, nil
	default:
		return 0, "", fmt.Errorf("file repository cache type mismatch for %s", path)
	}
}

func saveRunMapWithPhysicalCache(path string, items map[common.RunID]run.Run, written *run.Run) error {
	if written == nil || written.ID == "" {
		return common.ErrInvalidArgument
	}
	cache := mapCacheEntry(path)
	cache.mu.Lock()
	existingPhysical, hasPhysical := cache.items.(runInventoryPhysicalMap)
	var physical runInventoryPhysicalMap
	if hasPhysical {
		physical = make(runInventoryPhysicalMap, len(items))
		for id := range items {
			if img, ok := existingPhysical[id]; ok {
				if id == written.ID {
					cached := img
					cached.prevAlloc = nil
					existingPhysical[id] = cached
					physical[id] = img
				} else if len(img.raw) != 0 || img.aggregate != nil {
					physical[id] = img
				}
			}
		}
	}
	cache.mu.Unlock()
	if physical == nil {
		physical = make(runInventoryPhysicalMap, len(items))
	}
	for id, item := range items {
		if id == written.ID {
			if prev, ok := physical[id]; ok {
				physical[id] = prev
			} else {
				physical[id] = runInventoryPhysicalImage{
					metadata:  *written,
					aggregate: written,
				}
			}
			continue
		}
		if _, ok := physical[id]; ok {
			continue
		}
		otherCopy := item
		raw, err := marshalRunPhysicalSingle(&otherCopy, false)
		if err != nil {
			return err
		}
		img, err := readRunInventoryPhysicalImage(raw)
		if err != nil {
			return err
		}
		img.rawCanonical = true
		img.aggregate = cloneRun(&otherCopy)
		physical[id] = img
	}
	body, meta, err := marshalRunInventoryPhysicalWrite(physical, written)
	if err != nil {
		return err
	}
	compactTerminalRunPhysicalMap(physical)
	evictTerminalDecodeCache(path, written.ID)
	return publishRunInventoryPhysicalBytes(path, physical, body, meta, 0o644, commitFileAtomically)
}

func loadRunPhysicalImagesForCAS(ctx context.Context, path string, workspaceID common.WorkspaceID, id common.RunID, expectedRevision uint64) (runInventoryPhysicalMap, run.Run, error) {
	if _, err := loadRunInventory(path); err != nil {
		return nil, run.Run{}, err
	}
	cache := mapCacheEntry(path)
	cache.mu.Lock()
	switch items := cache.items.(type) {
	case runInventoryPhysicalMap:
		image, found := items[id]
		if !found {
			cache.mu.Unlock()
			return nil, run.Run{}, common.ErrNotFound
		}
		if image.metadata.WorkspaceID != workspaceID || image.metadata.Revision != expectedRevision {
			cache.mu.Unlock()
			return nil, run.Run{}, common.ErrConflict
		}
		decoded := image.aggregate
		if decoded == nil {
			expectedHash := image.metadata.RuntimeStateHash
			cache.mu.Unlock()
			var err error
			decoded, err = decodeRunPhysicalImage(ctx, path, id, image)
			if err != nil {
				return nil, run.Run{}, err
			}
			cache.mu.Lock()
			curItems, ok := cache.items.(runInventoryPhysicalMap)
			if !ok {
				cache.mu.Unlock()
				return nil, run.Run{}, fmt.Errorf("file repository cache type mismatch for %s", path)
			}
			curImg, stillFound := curItems[id]
			if !stillFound || curImg.metadata.WorkspaceID != workspaceID || curImg.metadata.Revision != expectedRevision || curImg.metadata.RuntimeStateHash != expectedHash {
				cache.mu.Unlock()
				return nil, run.Run{}, common.ErrConflict
			}
			if curImg.aggregate != nil {
				decoded = curImg.aggregate
			}
			items = curItems
			image = curImg
			image.aggregate = decoded
		}
		if !fileRunStateIsTerminal(decoded.State) || shouldKeepTerminalRunCached(image) {
			cached := image
			cached.prevAlloc = nil
			items[id] = cached
		}
		ret := cloneStoredMap(items)
		ret[id] = image
		cache.mu.Unlock()
		return ret, detachRunForCASRead(decoded), nil
	case map[common.RunID]run.Run:
		current, found := items[id]
		if !found {
			cache.mu.Unlock()
			return nil, run.Run{}, common.ErrNotFound
		}
		if current.WorkspaceID != workspaceID || current.Revision != expectedRevision {
			cache.mu.Unlock()
			return nil, run.Run{}, common.ErrConflict
		}
		physical := make(runInventoryPhysicalMap, len(items))
		for otherID, other := range items {
			if otherID == id {
				physical[otherID] = runInventoryPhysicalImage{
					metadata:  current,
					aggregate: cloneRun(&current),
				}
				continue
			}
			otherCopy := other
			raw, err := marshalRunPhysicalSingle(&otherCopy, false)
			if err != nil {
				cache.mu.Unlock()
				return nil, run.Run{}, err
			}
			img, err := readRunInventoryPhysicalImage(raw)
			if err != nil {
				cache.mu.Unlock()
				return nil, run.Run{}, err
			}
			img.rawCanonical = true
			img.aggregate = cloneRun(&otherCopy)
			physical[otherID] = img
		}
		cache.mu.Unlock()
		return physical, detachRunForCASRead(&current), nil
	default:
		cache.mu.Unlock()
		return nil, run.Run{}, fmt.Errorf("file repository cache type mismatch for %s", path)
	}
}

func validatePersistedRunGenerationWatermarksPhysical(images runInventoryPhysicalMap, heads map[common.WorkspaceID]runWorkspacePersistenceHead) error {
	seen := map[common.WorkspaceID]map[uint64]struct{}{}
	for _, image := range images {
		item := image.metadata
		if item.ID == "" || item.WorkspaceID == "" || item.WorkspaceRunGeneration == 0 || heads[item.WorkspaceID].Generation < item.WorkspaceRunGeneration {
			return fmt.Errorf("%w: Run workspace generation persistence is incomplete", common.ErrConflict)
		}
		workspaceSeen := seen[item.WorkspaceID]
		if workspaceSeen == nil {
			workspaceSeen = map[uint64]struct{}{}
			seen[item.WorkspaceID] = workspaceSeen
		}
		if _, duplicate := workspaceSeen[item.WorkspaceRunGeneration]; duplicate {
			return fmt.Errorf("%w: duplicate Run workspace generation", common.ErrConflict)
		}
		workspaceSeen[item.WorkspaceRunGeneration] = struct{}{}
	}
	return validateRunGenerationHeads(heads)
}
