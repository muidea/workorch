package workorchruntimecontract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/muidea/workorch/internal/pkg/common"
)

const RuntimeEvidenceApplicabilityObservationV1 = "evidence-applicability-observation/v1"
const RuntimeEvidenceApplicabilityObservationLimit = 65536

// Decision-only projection of an existing SM-2 current-read obligation. It is
// not an ordinary acquisition requirement and cannot enter Pending/Satisfied
// facts or the generic PrerequisiteObserved ingress.
const RuntimeEvidenceApplicabilityPrerequisiteV1 PrerequisiteKind = "evidence_applicability/v1"

// RuntimeOwnerRevisionSetPoolEntry stores one deduplicated, content-addressed
// immutable dependency snapshot in RuntimeFacts.EvidenceApplicabilityDependencyPool
// (append-only slice preserving streaming JSON byte-span reuse).
type RuntimeOwnerRevisionSetPoolEntry struct {
	Digest      string
	RevisionSet RuntimeOwnerRevisionSet
}

func writeRuntimeOwnerRevisionSetHash(h *runtimeHashWriter, deps *RuntimeOwnerRevisionSet) {
	if deps == nil {
		h.writeCount(0)
		return
	}
	h.writeCount(1)
	h.writeString(deps.DefinitionRevision)
	h.writeString(deps.SetHash)
	if deps.Entries == nil {
		h.writeCount(0)
		return
	}
	h.writeCount(1)
	h.writeCount(uint64(len(deps.Entries)))
	for j := range deps.Entries {
		entry := &deps.Entries[j]
		h.writeString(entry.OwnerKind)
		h.writeString(entry.OwnerInstanceID)
		h.writeString(entry.ResourceKind)
		h.writeString(entry.ResourceID)
		h.writeString(entry.SnapshotID)
		h.writeString(entry.Revision)
		h.writeCount(entry.Fence)
		h.writeString(entry.DependencyHash)
	}
}

// StableRuntimeOwnerRevisionSetPoolDigest computes the domain-separated SHA-256
// digest over all 8 RuntimeOwnerRevisionRef fields, DefinitionRevision, and SetHash.
func StableRuntimeOwnerRevisionSetPoolDigest(value RuntimeOwnerRevisionSet) string {
	h := newRuntimeHashWriter()
	h.writeString("runtime-owner-revision-set-pool-entry/v1")
	writeRuntimeOwnerRevisionSetHash(h, &value)
	return hex.EncodeToString(h.Sum(nil))
}

func CloneRuntimeOwnerRevisionSetPoolEntry(entry RuntimeOwnerRevisionSetPoolEntry) RuntimeOwnerRevisionSetPoolEntry {
	return entry.Clone()
}

func CloneRuntimeOwnerRevisionSetPool(values []RuntimeOwnerRevisionSetPoolEntry) []RuntimeOwnerRevisionSetPoolEntry {
	return cloneRuntimeStateRawSlice(values, RuntimeOwnerRevisionSetPoolEntry.Clone)
}

func validateRuntimeOwnerRevisionSetPoolEntry(entry RuntimeOwnerRevisionSetPoolEntry) error {
	if err := validateRuntimeOwnerRevisionSetRaw(&entry.RevisionSet); err != nil {
		return err
	}
	if len(entry.RevisionSet.Entries) == 0 {
		return fmt.Errorf("empty pool entry cannot prove current dependencies")
	}
	if entry.Digest == "" || entry.Digest != StableRuntimeOwnerRevisionSetPoolDigest(entry.RevisionSet) {
		return fmt.Errorf("evidence applicability dependency pool entry digest mismatch")
	}
	return nil
}

func ValidateRuntimeOwnerRevisionSetPool(pool []RuntimeOwnerRevisionSetPoolEntry) error {
	if len(pool) > RuntimeEvidenceApplicabilityObservationLimit {
		return fmt.Errorf("evidence applicability dependency pool exceeds bound")
	}
	seen := make(map[string]struct{}, len(pool))
	for _, entry := range pool {
		if err := validateRuntimeOwnerRevisionSetPoolEntry(entry); err != nil {
			return err
		}
		if _, dup := seen[entry.Digest]; dup {
			return fmt.Errorf("evidence applicability dependency pool has duplicate digest")
		}
		seen[entry.Digest] = struct{}{}
	}
	return nil
}

// InternRuntimeEvidenceApplicabilityDependencies interns a non-nil observed
// dependency set into the append-only pool, reusing exact matching entries.
func InternRuntimeEvidenceApplicabilityDependencies(
	pool *[]RuntimeOwnerRevisionSetPoolEntry,
	revSet *RuntimeOwnerRevisionSet,
) (*int, string, error) {
	if pool == nil {
		return nil, "", fmt.Errorf("evidence applicability dependency pool target is nil")
	}
	if revSet == nil {
		return nil, "", nil
	}
	if err := validateRuntimeOwnerRevisionSetRaw(revSet); err != nil {
		return nil, "", err
	}
	if len(revSet.Entries) == 0 {
		return nil, "", fmt.Errorf("empty observation cannot prove current dependencies")
	}
	digest := StableRuntimeOwnerRevisionSetPoolDigest(*revSet)
	for idx := range *pool {
		if (*pool)[idx].Digest == digest {
			if !equalRuntimeOwnerRevisionSet(&(*pool)[idx].RevisionSet, revSet) {
				return nil, "", fmt.Errorf("evidence applicability dependency pool digest collision/mismatch")
			}
			copied := idx
			return &copied, digest, nil
		}
	}
	if len(*pool) >= RuntimeEvidenceApplicabilityObservationLimit {
		return nil, "", fmt.Errorf("evidence applicability dependency pool exhausted")
	}
	idx := len(*pool)
	*pool = append(*pool, RuntimeOwnerRevisionSetPoolEntry{
		Digest:      digest,
		RevisionSet: *CloneRuntimeOwnerRevisionSet(revSet),
	})
	return &idx, digest, nil
}

func resolveRuntimeEvidenceApplicabilityPoolRefUnchecked(
	pool []RuntimeOwnerRevisionSetPoolEntry,
	obs RuntimeEvidenceApplicabilityObservation,
) (*RuntimeOwnerRevisionSet, int, error) {
	if obs.Missing {
		if obs.DependenciesPoolIndex != nil || obs.DependenciesDigest != "" {
			return nil, -1, fmt.Errorf("missing observation cannot carry dependency pool reference")
		}
		return nil, -1, nil
	}
	if obs.DependenciesPoolIndex == nil || obs.DependenciesDigest == "" {
		return nil, -1, fmt.Errorf("non-missing observation requires dependency pool reference")
	}
	idx := *obs.DependenciesPoolIndex
	if idx < 0 || idx >= len(pool) {
		return nil, -1, fmt.Errorf("evidence applicability dependency pool index %d out of range [0,%d)", idx, len(pool))
	}
	entry := &pool[idx]
	if entry.Digest != obs.DependenciesDigest {
		return nil, -1, fmt.Errorf("evidence applicability dependency pool digest mismatch")
	}
	return &entry.RevisionSet, idx, nil
}

// ResolveRuntimeEvidenceApplicabilityDependencies resolves and cryptographically
// verifies the immutable dependency snapshot bound to one persisted observation.
func ResolveRuntimeEvidenceApplicabilityDependencies(
	pool []RuntimeOwnerRevisionSetPoolEntry,
	obs RuntimeEvidenceApplicabilityObservation,
) (*RuntimeOwnerRevisionSet, error) {
	deps, _, err := resolveRuntimeEvidenceApplicabilityPoolRefUnchecked(pool, obs)
	if err != nil || deps == nil {
		return deps, err
	}
	if StableRuntimeOwnerRevisionSetPoolDigest(*deps) != obs.DependenciesDigest {
		return nil, fmt.Errorf("evidence applicability dependency pool digest mismatch")
	}
	return deps, nil
}

// AppendRuntimeEvidenceApplicabilityObservation interns eventObs.CurrentDependencies
// into facts.EvidenceApplicabilityDependencyPool and appends the persisted
// RuntimeEvidenceApplicabilityObservation to facts.EvidenceApplicabilityObservations.
func AppendRuntimeEvidenceApplicabilityObservation(
	facts *RuntimeFacts,
	eventObs RuntimeEvidenceApplicabilityEventObservation,
) (RuntimeEvidenceApplicabilityObservation, error) {
	if facts == nil {
		return RuntimeEvidenceApplicabilityObservation{}, fmt.Errorf("facts target is nil")
	}
	if err := eventObs.ValidateRaw(); err != nil {
		return RuntimeEvidenceApplicabilityObservation{}, err
	}
	if len(facts.EvidenceApplicabilityObservations) >= RuntimeEvidenceApplicabilityObservationLimit {
		return RuntimeEvidenceApplicabilityObservation{}, fmt.Errorf("applicability observation ledger exhausted")
	}
	poolIdx, digest, err := InternRuntimeEvidenceApplicabilityDependencies(&facts.EvidenceApplicabilityDependencyPool, eventObs.CurrentDependencies)
	if err != nil {
		return RuntimeEvidenceApplicabilityObservation{}, err
	}
	persisted := RuntimeEvidenceApplicabilityObservation{
		Request:                 eventObs.Request,
		RecordedAtStateRevision: eventObs.RecordedAtStateRevision,
		Missing:                 eventObs.Missing,
		DependenciesPoolIndex:   poolIdx,
		DependenciesDigest:      digest,
	}
	facts.EvidenceApplicabilityObservations = append(facts.EvidenceApplicabilityObservations, persisted)
	return persisted.CloneRaw(), nil
}

// The set of distinct source-bound factual results is semantic authority.
// Query/CAS fences and repeated identical results are transaction metadata;
// they do not change equivalent authority or revive a stale original source.
func StableRuntimeEvidenceApplicabilitySemanticHash(
	pool []RuntimeOwnerRevisionSetPoolEntry,
	values []RuntimeEvidenceApplicabilityObservation,
) string {
	if len(values) == 0 {
		return ""
	}
	type result struct {
		EvidenceID          common.EvidenceRecordID
		EvidenceHash        string
		ReceiptHash         string
		Missing             bool
		CurrentDependencies *RuntimeOwnerRevisionSet
	}
	unique := make(map[string]struct{}, len(values))
	lastBySource := make(map[common.EvidenceRecordID]int, 32)
	buf := make([]byte, 0, 512)
	for i, observation := range values {
		if observation.Request.PurposeRef == RuntimeHistoricalEffectProofV1 {
			// Source validation independently checks this against the original
			// receipt. An audit of an old effect postimage is not current
			// resource authority and cannot invalidate an ordinary candidate.
			continue
		}
		if prevIdx, ok := lastBySource[observation.Request.SourceEvidenceID]; ok {
			prev := &values[prevIdx]
			if prev.Request.SourceEvidenceHash == observation.Request.SourceEvidenceHash &&
				prev.Request.SourceReceiptHash == observation.Request.SourceReceiptHash &&
				prev.Missing == observation.Missing &&
				prev.DependenciesDigest == observation.DependenciesDigest &&
				equalIntPtr(prev.DependenciesPoolIndex, observation.DependenciesPoolIndex) {
				continue
			}
		}
		lastBySource[observation.Request.SourceEvidenceID] = i
		deps, _, err := resolveRuntimeEvidenceApplicabilityPoolRefUnchecked(pool, observation)
		if err != nil {
			deps = nil
		}
		if encoded, ok := appendEvidenceApplicabilitySemanticResultJSON(buf[:0], observation, deps); ok {
			buf = encoded[:0]
			unique[string(encoded)] = struct{}{}
			continue
		}
		body, _ := json.Marshal(result{observation.Request.SourceEvidenceID, observation.Request.SourceEvidenceHash, observation.Request.SourceReceiptHash, observation.Missing, deps})
		unique[string(body)] = struct{}{}
	}
	if len(unique) == 0 {
		return ""
	}
	keys := make([]string, 0, len(unique))
	for key := range unique {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	h := sha256.New()
	writeHashString(h, "evidence-applicability-semantic/v1")
	for _, key := range keys {
		writeHashString(h, key)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// StableRuntimeEvidenceApplicabilityPrefixHash hashes the exact ordered raw SM-2
// observation prefix (and resolved pool entries) as a running hash chain so SM-3
// assessment authority can seal and verify prefix membership against append-only
// Facts.EvidenceApplicabilityObservations and Facts.EvidenceApplicabilityDependencyPool
// in a single linear pass across all dispatches.
func StableRuntimeEvidenceApplicabilityPrefixHash(
	pool []RuntimeOwnerRevisionSetPoolEntry,
	values []RuntimeEvidenceApplicabilityObservation,
) string {
	if len(values) == 0 {
		return ""
	}
	h := newRuntimeHashWriter()
	var prev string
	for i := range values {
		prev = extendRuntimeEvidenceApplicabilityPrefixHash(h, prev, pool, &values[i])
	}
	return prev
}

func extendRuntimeEvidenceApplicabilityPrefixHash(
	h *runtimeHashWriter,
	prev string,
	pool []RuntimeOwnerRevisionSetPoolEntry,
	obs *RuntimeEvidenceApplicabilityObservation,
) string {
	h.Reset()
	h.writeString("evidence-applicability-prefix-step/v1")
	h.writeString(prev)
	req := &obs.Request
	h.writeString(req.ProtocolRef)
	h.writeString(req.RequestID)
	h.writeCount(req.IssuedAtStateRevision)
	h.writeString(req.EvidenceRevision)
	h.writeString(string(req.SourceEvidenceID))
	h.writeString(req.SourceEvidenceHash)
	h.writeString(req.SourceReceiptHash)
	h.writeString(req.DispatchID)
	h.writeString(req.OperationID)
	h.writeString(req.ReconciliationRequestHash)
	h.writeString(req.PurposeRef)
	h.writeCount(obs.RecordedAtStateRevision)
	if obs.Missing {
		h.writeCount(1)
	} else {
		h.writeCount(0)
	}
	if obs.DependenciesPoolIndex == nil {
		h.writeCount(0)
		h.writeString(obs.DependenciesDigest)
	} else {
		h.writeCount(1)
		h.writeCount(uint64(*obs.DependenciesPoolIndex))
		h.writeString(obs.DependenciesDigest)
	}
	deps, _, err := resolveRuntimeEvidenceApplicabilityPoolRefUnchecked(pool, *obs)
	if err != nil {
		h.writeCount(2)
	} else {
		writeRuntimeOwnerRevisionSetHash(h, deps)
	}
	return hex.EncodeToString(h.Sum(nil))
}

type runtimeApplicabilityPrefixCheckpoints struct {
	prefixHashes    map[int]string
	semanticHashes  map[int]string
	maxEvidenceRevs map[int]string
	firstInvalidIdx int
	firstInvalidErr error
}

func computeRuntimeEvidenceApplicabilityPrefixCheckpoints(
	pool []RuntimeOwnerRevisionSetPoolEntry,
	values []RuntimeEvidenceApplicabilityObservation,
	neededCounts map[int]struct{},
) runtimeApplicabilityPrefixCheckpoints {
	checkpoints := runtimeApplicabilityPrefixCheckpoints{
		firstInvalidIdx: -1,
	}
	maxNeeded := 0
	for count := range neededCounts {
		if count > maxNeeded {
			maxNeeded = count
		}
	}
	if maxNeeded == 0 {
		return checkpoints
	}
	if maxNeeded > len(values) {
		maxNeeded = len(values)
	}
	checkpoints.prefixHashes = make(map[int]string, len(neededCounts))
	checkpoints.semanticHashes = make(map[int]string, len(neededCounts))
	checkpoints.maxEvidenceRevs = make(map[int]string, len(neededCounts))

	type result struct {
		EvidenceID          common.EvidenceRecordID
		EvidenceHash        string
		ReceiptHash         string
		Missing             bool
		CurrentDependencies *RuntimeOwnerRevisionSet
	}
	prefixWriter := newRuntimeHashWriter()
	var prevPrefix, maxRev, lastSemanticHash string
	unique := make(map[string]struct{}, maxNeeded)
	lastBySource := make(map[common.EvidenceRecordID]int, 32)
	validatedPool := make(map[int]bool, len(pool))
	buf := make([]byte, 0, 512)
	semanticDirty := false

	for i := 0; i < maxNeeded; i++ {
		observation := &values[i]
		if err := observation.ValidateRaw(); err != nil {
			checkpoints.firstInvalidIdx = i
			checkpoints.firstInvalidErr = err
			break
		}
		deps, poolIdx, err := resolveRuntimeEvidenceApplicabilityPoolRefUnchecked(pool, *observation)
		if err != nil {
			checkpoints.firstInvalidIdx = i
			checkpoints.firstInvalidErr = err
			break
		}
		if poolIdx >= 0 && !validatedPool[poolIdx] {
			if err := validateRuntimeOwnerRevisionSetPoolEntry(pool[poolIdx]); err != nil {
				checkpoints.firstInvalidIdx = i
				checkpoints.firstInvalidErr = err
				break
			}
			validatedPool[poolIdx] = true
		}
		if observation.Request.EvidenceRevision > maxRev {
			maxRev = observation.Request.EvidenceRevision
		}
		prevPrefix = extendRuntimeEvidenceApplicabilityPrefixHash(prefixWriter, prevPrefix, pool, observation)

		if observation.Request.PurposeRef != RuntimeHistoricalEffectProofV1 {
			skip := false
			if prevIdx, ok := lastBySource[observation.Request.SourceEvidenceID]; ok {
				prev := &values[prevIdx]
				if prev.Request.SourceEvidenceHash == observation.Request.SourceEvidenceHash &&
					prev.Request.SourceReceiptHash == observation.Request.SourceReceiptHash &&
					prev.Missing == observation.Missing &&
					prev.DependenciesDigest == observation.DependenciesDigest &&
					equalIntPtr(prev.DependenciesPoolIndex, observation.DependenciesPoolIndex) {
					skip = true
				}
			}
			if !skip {
				lastBySource[observation.Request.SourceEvidenceID] = i
				var key string
				if encoded, ok := appendEvidenceApplicabilitySemanticResultJSON(buf[:0], *observation, deps); ok {
					buf = encoded[:0]
					key = string(encoded)
				} else {
					body, _ := json.Marshal(result{
						observation.Request.SourceEvidenceID,
						observation.Request.SourceEvidenceHash,
						observation.Request.SourceReceiptHash,
						observation.Missing,
						deps,
					})
					key = string(body)
				}
				if _, exists := unique[key]; !exists {
					unique[key] = struct{}{}
					semanticDirty = true
				}
			}
		}

		count := i + 1
		if _, needed := neededCounts[count]; !needed {
			continue
		}
		checkpoints.prefixHashes[count] = prevPrefix
		checkpoints.maxEvidenceRevs[count] = maxRev
		if len(unique) == 0 {
			checkpoints.semanticHashes[count] = ""
			continue
		}
		if semanticDirty {
			keys := make([]string, 0, len(unique))
			for key := range unique {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			sh := sha256.New()
			writeHashString(sh, "evidence-applicability-semantic/v1")
			for _, key := range keys {
				writeHashString(sh, key)
			}
			lastSemanticHash = hex.EncodeToString(sh.Sum(nil))
			semanticDirty = false
		}
		checkpoints.semanticHashes[count] = lastSemanticHash
	}
	return checkpoints
}

func isSafeJSONASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c >= 0x7f || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' {
			return false
		}
	}
	return true
}

func appendSafeJSONString(buf []byte, s string) ([]byte, bool) {
	if !isSafeJSONASCII(s) {
		return nil, false
	}
	buf = append(buf, '"')
	buf = append(buf, s...)
	buf = append(buf, '"')
	return buf, true
}

func appendEvidenceApplicabilitySemanticResultJSON(
	buf []byte,
	observation RuntimeEvidenceApplicabilityObservation,
	deps *RuntimeOwnerRevisionSet,
) ([]byte, bool) {
	var ok bool
	buf = append(buf, `{"EvidenceID":`...)
	if buf, ok = appendSafeJSONString(buf, string(observation.Request.SourceEvidenceID)); !ok {
		return nil, false
	}
	buf = append(buf, `,"EvidenceHash":`...)
	if buf, ok = appendSafeJSONString(buf, observation.Request.SourceEvidenceHash); !ok {
		return nil, false
	}
	buf = append(buf, `,"ReceiptHash":`...)
	if buf, ok = appendSafeJSONString(buf, observation.Request.SourceReceiptHash); !ok {
		return nil, false
	}
	buf = append(buf, `,"Missing":`...)
	buf = strconv.AppendBool(buf, observation.Missing)
	buf = append(buf, `,"CurrentDependencies":`...)
	if deps == nil {
		buf = append(buf, `null}`...)
		return buf, true
	}
	buf = append(buf, `{"DefinitionRevision":`...)
	if buf, ok = appendSafeJSONString(buf, deps.DefinitionRevision); !ok {
		return nil, false
	}
	buf = append(buf, `,"Entries":`...)
	if deps.Entries == nil {
		buf = append(buf, `null`...)
	} else {
		buf = append(buf, '[')
		for i := range deps.Entries {
			if i > 0 {
				buf = append(buf, ',')
			}
			entry := &deps.Entries[i]
			buf = append(buf, `{"OwnerKind":`...)
			if buf, ok = appendSafeJSONString(buf, entry.OwnerKind); !ok {
				return nil, false
			}
			buf = append(buf, `,"OwnerInstanceID":`...)
			if buf, ok = appendSafeJSONString(buf, entry.OwnerInstanceID); !ok {
				return nil, false
			}
			buf = append(buf, `,"ResourceKind":`...)
			if buf, ok = appendSafeJSONString(buf, entry.ResourceKind); !ok {
				return nil, false
			}
			buf = append(buf, `,"ResourceID":`...)
			if buf, ok = appendSafeJSONString(buf, entry.ResourceID); !ok {
				return nil, false
			}
			buf = append(buf, `,"SnapshotID":`...)
			if buf, ok = appendSafeJSONString(buf, entry.SnapshotID); !ok {
				return nil, false
			}
			buf = append(buf, `,"Revision":`...)
			if buf, ok = appendSafeJSONString(buf, entry.Revision); !ok {
				return nil, false
			}
			buf = append(buf, `,"Fence":`...)
			buf = strconv.AppendUint(buf, entry.Fence, 10)
			buf = append(buf, `,"DependencyHash":`...)
			if buf, ok = appendSafeJSONString(buf, entry.DependencyHash); !ok {
				return nil, false
			}
			buf = append(buf, '}')
		}
		buf = append(buf, ']')
	}
	buf = append(buf, `,"SetHash":`...)
	if buf, ok = appendSafeJSONString(buf, deps.SetHash); !ok {
		return nil, false
	}
	buf = append(buf, `}}`...)
	return buf, true
}

// A read-only owner observation request is independently compiled from the
// original committed fact/receipt and the exact aggregate revision. It grants
// neither another effect nor evidence credit. Query replay before its CAS is safe.
type RuntimeEvidenceApplicabilityRequest struct {
	ProtocolRef           string
	RequestID             string
	IssuedAtStateRevision uint64
	EvidenceRevision      string
	SourceEvidenceID      common.EvidenceRecordID
	SourceEvidenceHash    string
	SourceReceiptHash     string
	DispatchID            string
	OperationID           string
	// A new Resume/reconciliation generation must reobserve even when no new
	// receipt advanced EvidenceRevision. This is a read fence, not semantics.
	ReconciliationRequestHash string `json:",omitempty"`
	// Exact original receipt purpose, never a caller-selected sampling mode.
	// Empty means this request concerns a current resource rather than a historical source.
	PurposeRef string `json:",omitempty"`
}

// RuntimeEvidenceApplicabilityEventObservation carries one owner-observed
// factual dependency snapshot into SM-2 via orchestrator private event before
// SM-2 interns CurrentDependencies into Facts.EvidenceApplicabilityDependencyPool.
type RuntimeEvidenceApplicabilityEventObservation struct {
	Request                 RuntimeEvidenceApplicabilityRequest
	RecordedAtStateRevision uint64
	Missing                 bool
	CurrentDependencies     *RuntimeOwnerRevisionSet `json:",omitempty"`
}

// Missing is an actual owner observation, not a failed query. A failed query
// never creates this record. DependenciesPoolIndex and DependenciesDigest bind
// one immutable snapshot inside RuntimeFacts.EvidenceApplicabilityDependencyPool;
// only the receiving SM-2 transaction may intern or judge dependency snapshots.
type RuntimeEvidenceApplicabilityObservation struct {
	Request                 RuntimeEvidenceApplicabilityRequest
	RecordedAtStateRevision uint64
	Missing                 bool
	DependenciesPoolIndex   *int   `json:",omitempty"`
	DependenciesDigest      string `json:",omitempty"`
}

func (r RuntimeEvidenceApplicabilityRequest) WithID() RuntimeEvidenceApplicabilityRequest {
	r.RequestID = ""
	body, _ := json.Marshal(r)
	digest := sha256.Sum256(append([]byte("runtime-evidence-applicability-request/v1\x00"), body...))
	r.RequestID = "evidence-current-" + hex.EncodeToString(digest[:])
	return r
}

func (r RuntimeEvidenceApplicabilityRequest) ValidateRaw() error {
	if r.ProtocolRef != RuntimeEvidenceApplicabilityObservationV1 || r.IssuedAtStateRevision == 0 || r.RequestID != r.WithID().RequestID {
		return fmt.Errorf("invalid evidence applicability request protocol/revision/identity")
	}
	for _, value := range []string{r.EvidenceRevision, string(r.SourceEvidenceID), r.SourceEvidenceHash, r.SourceReceiptHash, r.DispatchID, r.OperationID} {
		if value == "" || value != strings.TrimSpace(value) {
			return fmt.Errorf("evidence applicability request requires exact original source")
		}
	}
	if r.ReconciliationRequestHash != strings.TrimSpace(r.ReconciliationRequestHash) {
		return fmt.Errorf("evidence applicability reconciliation fence must be raw canonical")
	}
	if r.PurposeRef != "" && r.PurposeRef != RuntimeHistoricalEffectProofV1 {
		return fmt.Errorf("evidence applicability request has unsupported original purpose")
	}
	return nil
}

func (o RuntimeEvidenceApplicabilityEventObservation) CloneRaw() RuntimeEvidenceApplicabilityEventObservation {
	o.CurrentDependencies = CloneRuntimeOwnerRevisionSet(o.CurrentDependencies)
	return o
}

func (o RuntimeEvidenceApplicabilityEventObservation) ValidateRaw() error {
	if err := o.Request.ValidateRaw(); err != nil {
		return err
	}
	if o.RecordedAtStateRevision != o.Request.IssuedAtStateRevision+1 || (o.Missing == (o.CurrentDependencies != nil)) {
		return fmt.Errorf("evidence applicability observation has invalid CAS or missing/observed pair")
	}
	if err := validateRuntimeOwnerRevisionSetRaw(o.CurrentDependencies); err != nil {
		return err
	}
	if o.CurrentDependencies != nil && len(o.CurrentDependencies.Entries) == 0 {
		return fmt.Errorf("empty observation cannot prove current dependencies")
	}
	return nil
}

func (o RuntimeEvidenceApplicabilityObservation) CloneRaw() RuntimeEvidenceApplicabilityObservation {
	if o.DependenciesPoolIndex != nil {
		idx := *o.DependenciesPoolIndex
		o.DependenciesPoolIndex = &idx
	}
	return o
}

func CloneRuntimeEvidenceApplicabilityObservations(values []RuntimeEvidenceApplicabilityObservation) []RuntimeEvidenceApplicabilityObservation {
	return cloneRuntimeStateRawSlice(values, RuntimeEvidenceApplicabilityObservation.Clone)
}

func (o RuntimeEvidenceApplicabilityObservation) ValidateRaw() error {
	if err := o.Request.ValidateRaw(); err != nil {
		return err
	}
	if o.RecordedAtStateRevision != o.Request.IssuedAtStateRevision+1 ||
		(o.Missing == (o.DependenciesPoolIndex != nil)) ||
		((o.DependenciesPoolIndex == nil) != (o.DependenciesDigest == "")) {
		return fmt.Errorf("evidence applicability observation has invalid CAS or missing/observed pool reference")
	}
	if o.DependenciesPoolIndex != nil && *o.DependenciesPoolIndex < 0 {
		return fmt.Errorf("evidence applicability observation has negative pool index")
	}
	if o.DependenciesDigest != "" && o.DependenciesDigest != strings.TrimSpace(o.DependenciesDigest) {
		return fmt.Errorf("evidence applicability observation has non-canonical digest")
	}
	return nil
}

// ValidateRuntimeEvidenceApplicabilityObservationSource independently binds a
// stored observation (and its referenced dependency pool snapshot) to the original
// evidence/receipt. Self-consistent request hashes never replace this source
// comparison. The enclosing aggregate gates independently validate receipt
// execution, owner, dispatch and fact lineage.
func ValidateRuntimeEvidenceApplicabilityObservationSource(o RuntimeEvidenceApplicabilityObservation, facts RuntimeFacts, receipts []RuntimeOperationReceipt) error {
	if err := o.ValidateRaw(); err != nil {
		return err
	}
	deps, err := ResolveRuntimeEvidenceApplicabilityDependencies(facts.EvidenceApplicabilityDependencyPool, o)
	if err != nil {
		return err
	}
	if err := validateRuntimeOwnerRevisionSetRaw(deps); err != nil {
		return err
	}
	if deps != nil && len(deps.Entries) == 0 {
		return fmt.Errorf("empty observation cannot prove current dependencies")
	}
	var fact EvidenceFact
	matches := 0
	for _, value := range facts.Evidence.Accepted {
		if value.ID == o.Request.SourceEvidenceID {
			fact = value
			matches++
		}
	}
	if matches != 1 || fact.ApplicabilityDependencies == nil || fact.Revision > o.Request.EvidenceRevision ||
		fact.DispatchID != o.Request.DispatchID || fact.OperationID != o.Request.OperationID || StableRuntimeEvidenceFactHash(fact) != o.Request.SourceEvidenceHash {
		return fmt.Errorf("evidence applicability observation has no exact original accepted fact")
	}
	if o.Request.PurposeRef != fact.ApplicabilityDependencies.PurposeRef {
		return fmt.Errorf("evidence applicability request differs from original receipt purpose")
	}
	if err := ValidateRuntimeEvidenceDependencyPair(fact.OwnerRevisionSet, fact.ApplicabilityDependencies, facts.DefinitionRevision); err != nil {
		return err
	}
	matches = 0
	for _, receipt := range receipts {
		if receipt.OperationID == fact.OperationID &&
			fact.SourceRef == "runtime-receipt/"+receipt.ExecutionKey && fact.ID == common.EvidenceRecordID("runtime-receipt|"+o.Request.SourceReceiptHash) &&
			(receipt.Outcome == RuntimeOperationOutcomeAccepted || receipt.Outcome == RuntimeOperationOutcomeNoOp) &&
			RuntimeRawEqual(receipt.Evidence.OwnerRevisionSet, fact.OwnerRevisionSet) && RuntimeRawEqual(receipt.Evidence.ApplicabilityDependencies, fact.ApplicabilityDependencies) &&
			StableRuntimeOperationReceiptHash(receipt) == o.Request.SourceReceiptHash {
			matches++
		}
	}
	if matches != 1 {
		return fmt.Errorf("evidence applicability observation has no exact original receipt")
	}
	if deps != nil {
		original := fact.ApplicabilityDependencies.OwnerRevisionSet
		observed := *deps
		if original.DefinitionRevision != observed.DefinitionRevision || len(original.Entries) != len(observed.Entries) {
			return fmt.Errorf("evidence applicability observation changed dependency identity")
		}
		for index, entry := range original.Entries {
			if ownerRevisionResourceKey(entry) != ownerRevisionResourceKey(observed.Entries[index]) {
				return fmt.Errorf("evidence applicability observation changed resource identity")
			}
		}
	}
	return nil
}

// runtimeEvidenceApplicability is a call-local query result, never a retained
// owner admission or credit. One pass joins the original fact to all applicable
// observations. A later current observation cannot erase an earlier stale one.
type runtimeEvidenceApplicability struct {
	stale, observed, sinceRevision, fresh bool
}

func queryRuntimeEvidenceApplicability(
	fact EvidenceFact,
	pool []RuntimeOwnerRevisionSetPoolEntry,
	observations []RuntimeEvidenceApplicabilityObservation,
	minRevision, cutoff, reconciliationRequestHash string,
) runtimeEvidenceApplicability {
	var result runtimeEvidenceApplicability
	var factHash string
	dependenciesValidated := false
	validatedPool := make(map[int]bool, len(pool))
	for _, observation := range observations {
		if observation.Request.SourceEvidenceID != fact.ID || (cutoff != "" && EvidenceRevisionAfter(observation.Request.EvidenceRevision, cutoff)) {
			continue
		}
		// Hash the complete original fact once, only if an observation can
		// consume it. No digest substitutes for owner source admission.
		if factHash == "" {
			factHash = StableRuntimeEvidenceFactHash(fact)
		}
		if observation.Request.SourceEvidenceHash != factHash {
			continue
		}
		deps, poolIdx, err := resolveRuntimeEvidenceApplicabilityPoolRefUnchecked(pool, observation)
		if err != nil || observation.Missing || deps == nil {
			result.stale = true
			return result
		}
		if poolIdx >= 0 && !validatedPool[poolIdx] {
			if validateRuntimeOwnerRevisionSetPoolEntry(pool[poolIdx]) != nil {
				result.stale = true
				return result
			}
			validatedPool[poolIdx] = true
		}
		var matches bool
		if dependenciesValidated && equalRuntimeOwnerRevisionSet(&fact.ApplicabilityDependencies.OwnerRevisionSet, deps) {
			matches = true
		} else {
			matches, err = RuntimeOwnerRevisionSetMatchesCurrent(fact.ApplicabilityDependencies.OwnerRevisionSet, *deps)
			if err == nil {
				dependenciesValidated = true
			}
		}
		if err != nil || !matches {
			result.stale = true
			return result
		}
		result.observed = true
		if observation.Request.EvidenceRevision != "" &&
			!EvidenceRevisionAfter(minRevision, observation.Request.EvidenceRevision) &&
			(cutoff == "" || !EvidenceRevisionAfter(observation.Request.EvidenceRevision, cutoff)) {
			result.sinceRevision = true
			if observation.Request.ReconciliationRequestHash == reconciliationRequestHash {
				result.fresh = true
			}
		}
	}
	return result
}

// RuntimeEvidenceHasStaleApplicability is a pure audit predicate. Missing
// observations do not prove currentness. Once an exact source was observed
// stale, a later byte restoration cannot silently revive its old credit.
func RuntimeEvidenceHasStaleApplicability(
	fact EvidenceFact,
	pool []RuntimeOwnerRevisionSetPoolEntry,
	observations []RuntimeEvidenceApplicabilityObservation,
	cutoff string,
) bool {
	if fact.ApplicabilityDependencies == nil {
		return false
	}
	return queryRuntimeEvidenceApplicability(fact, pool, observations, "", cutoff, "").stale
}

// Evidence with resource dependencies requires an actual matching SM-2 owner
// observation. Dependency-free evidence has no resource to reobserve; nil
// never fabricates an observation for dependent evidence.
func RuntimeEvidenceHasObservedCurrentApplicability(
	fact EvidenceFact,
	pool []RuntimeOwnerRevisionSetPoolEntry,
	observations []RuntimeEvidenceApplicabilityObservation,
	cutoff string,
) bool {
	if fact.ApplicabilityDependencies == nil {
		return true
	}
	result := queryRuntimeEvidenceApplicability(fact, pool, observations, "", cutoff, "")
	return !result.stale && result.observed
}

// RuntimeEvidenceHasFreshApplicability is the consumption fence, not the
// historical audit predicate above. A matching observation remains fresh across
// read-only evidence revisions as long as it was recorded at or after minRevision
// (ResourceMutationEvidenceRevision), at or before cutoff, and matches the active
// Resume/reconciliation generation. Historical assessment consumers pass their
// immutable pre-seal mutation floor, cutoff revision, and generation.
func RuntimeEvidenceHasFreshApplicability(
	fact EvidenceFact,
	pool []RuntimeOwnerRevisionSetPoolEntry,
	observations []RuntimeEvidenceApplicabilityObservation,
	minRevision, cutoff, reconciliationRequestHash string,
) bool {
	if fact.ApplicabilityDependencies == nil {
		return true
	}
	if cutoff == "" || EvidenceRevisionAfter(minRevision, cutoff) {
		return false
	}
	required := false
	for _, observation := range observations {
		if observation.Request.SourceEvidenceID == fact.ID &&
			observation.Request.EvidenceRevision != "" &&
			!EvidenceRevisionAfter(minRevision, observation.Request.EvidenceRevision) &&
			!EvidenceRevisionAfter(observation.Request.EvidenceRevision, cutoff) &&
			observation.Request.ReconciliationRequestHash == reconciliationRequestHash {
			required = true
			break
		}
	}
	if !required {
		return false
	}
	result := queryRuntimeEvidenceApplicability(fact, pool, observations, minRevision, cutoff, reconciliationRequestHash)
	return !result.stale && result.fresh
}

// Facts-only proof predicates have no reconciliation ledger authority. Require
// an observation within [minRevision, cutoff] here; aggregate admission checks
// the exact reconciliation generation with RuntimeEvidenceHasFreshApplicability.
func RuntimeEvidenceHasObservedApplicabilitySince(
	fact EvidenceFact,
	pool []RuntimeOwnerRevisionSetPoolEntry,
	observations []RuntimeEvidenceApplicabilityObservation,
	minRevision, cutoff string,
) bool {
	if fact.ApplicabilityDependencies == nil {
		return true
	}
	if cutoff == "" || EvidenceRevisionAfter(minRevision, cutoff) {
		return false
	}
	// No in-window candidate means this query cannot succeed. Preserve
	// the original cheap negative path before hashing any earlier evidence.
	required := false
	for _, observation := range observations {
		if observation.Request.SourceEvidenceID == fact.ID &&
			observation.Request.EvidenceRevision != "" &&
			!EvidenceRevisionAfter(minRevision, observation.Request.EvidenceRevision) &&
			!EvidenceRevisionAfter(observation.Request.EvidenceRevision, cutoff) {
			required = true
			break
		}
	}
	if !required {
		return false
	}
	result := queryRuntimeEvidenceApplicability(fact, pool, observations, minRevision, cutoff, "")
	return !result.stale && result.sinceRevision
}

func ValidateRuntimeEvidenceApplicabilityObservations(facts RuntimeFacts, receipts []RuntimeOperationReceipt, stateRevision uint64, ledger RuntimeCWIReconciliationLedger) error {
	return validateRuntimeEvidenceApplicabilityObservationTransition(facts, receipts, stateRevision, ledger, nil)
}

// A formal preimage already owns the source judgment of its exact observations.
// The enclosing committed-history gate protects original evidence and receipts;
// collection, pool integrity, current revision and reconciliation-reference gates
// still run. New or changed observations/pool entries must prove their complete
// source independently.
type applicabilityTransitionValidationCtx struct {
	facts                RuntimeFacts
	receipts             []RuntimeOperationReceipt
	factIdxByID          map[common.EvidenceRecordID]int
	factHashes           map[int]string
	depPairErr           map[int]error
	receiptIdxByOpID     map[string][]int
	receiptHashes        map[int]string
	poolRawChecked       []bool
	reconciliationHashes map[string]struct{}
}

func newApplicabilityTransitionValidationCtx(facts RuntimeFacts, receipts []RuntimeOperationReceipt, ledger RuntimeCWIReconciliationLedger) *applicabilityTransitionValidationCtx {
	factIdxByID := make(map[common.EvidenceRecordID]int, len(facts.Evidence.Accepted))
	for i := range facts.Evidence.Accepted {
		id := facts.Evidence.Accepted[i].ID
		if _, exists := factIdxByID[id]; exists {
			factIdxByID[id] = -1
		} else {
			factIdxByID[id] = i
		}
	}
	receiptIdxByOpID := make(map[string][]int, len(receipts))
	for i := range receipts {
		opID := receipts[i].OperationID
		receiptIdxByOpID[opID] = append(receiptIdxByOpID[opID], i)
	}
	recHashes := make(map[string]struct{}, len(ledger.History)+1)
	if ledger.Request != nil && ledger.RequestHash != "" {
		recHashes[ledger.RequestHash] = struct{}{}
	}
	for i := range ledger.History {
		if h := ledger.History[i].RequestHash; h != "" {
			recHashes[h] = struct{}{}
		}
	}
	return &applicabilityTransitionValidationCtx{
		facts:                facts,
		receipts:             receipts,
		factIdxByID:          factIdxByID,
		factHashes:           make(map[int]string),
		depPairErr:           make(map[int]error),
		receiptIdxByOpID:     receiptIdxByOpID,
		receiptHashes:        make(map[int]string),
		poolRawChecked:       make([]bool, len(facts.EvidenceApplicabilityDependencyPool)),
		reconciliationHashes: recHashes,
	}
}

func (c *applicabilityTransitionValidationCtx) validateSource(o RuntimeEvidenceApplicabilityObservation, poolIdx int) error {
	if err := o.ValidateRaw(); err != nil {
		return err
	}
	var deps *RuntimeOwnerRevisionSet
	if poolIdx >= 0 {
		entry := &c.facts.EvidenceApplicabilityDependencyPool[poolIdx]
		deps = &entry.RevisionSet
		if !c.poolRawChecked[poolIdx] {
			if err := validateRuntimeOwnerRevisionSetRaw(deps); err != nil {
				return err
			}
			c.poolRawChecked[poolIdx] = true
		}
		if len(deps.Entries) == 0 {
			return fmt.Errorf("empty observation cannot prove current dependencies")
		}
	}
	factIdx, exists := c.factIdxByID[o.Request.SourceEvidenceID]
	if !exists || factIdx < 0 {
		return fmt.Errorf("evidence applicability observation has no exact original accepted fact")
	}
	fact := c.facts.Evidence.Accepted[factIdx]
	factHash, hashed := c.factHashes[factIdx]
	if !hashed {
		factHash = StableRuntimeEvidenceFactHash(fact)
		c.factHashes[factIdx] = factHash
	}
	if fact.ApplicabilityDependencies == nil || fact.Revision > o.Request.EvidenceRevision ||
		fact.DispatchID != o.Request.DispatchID || fact.OperationID != o.Request.OperationID || factHash != o.Request.SourceEvidenceHash {
		return fmt.Errorf("evidence applicability observation has no exact original accepted fact")
	}
	if o.Request.PurposeRef != fact.ApplicabilityDependencies.PurposeRef {
		return fmt.Errorf("evidence applicability request differs from original receipt purpose")
	}
	depErr, checked := c.depPairErr[factIdx]
	if !checked {
		depErr = ValidateRuntimeEvidenceDependencyPair(fact.OwnerRevisionSet, fact.ApplicabilityDependencies, c.facts.DefinitionRevision)
		c.depPairErr[factIdx] = depErr
	}
	if depErr != nil {
		return depErr
	}
	expectedEvidenceID := common.EvidenceRecordID("runtime-receipt|" + o.Request.SourceReceiptHash)
	matches := 0
	if fact.ID == expectedEvidenceID {
		for _, rIdx := range c.receiptIdxByOpID[fact.OperationID] {
			receipt := c.receipts[rIdx]
			if fact.SourceRef == "runtime-receipt/"+receipt.ExecutionKey &&
				(receipt.Outcome == RuntimeOperationOutcomeAccepted || receipt.Outcome == RuntimeOperationOutcomeNoOp) &&
				RuntimeRawEqual(receipt.Evidence.OwnerRevisionSet, fact.OwnerRevisionSet) &&
				RuntimeRawEqual(receipt.Evidence.ApplicabilityDependencies, fact.ApplicabilityDependencies) {
				rHash, rHashed := c.receiptHashes[rIdx]
				if !rHashed {
					rHash = StableRuntimeOperationReceiptHash(receipt)
					c.receiptHashes[rIdx] = rHash
				}
				if rHash == o.Request.SourceReceiptHash {
					matches++
				}
			}
		}
	}
	if matches != 1 {
		return fmt.Errorf("evidence applicability observation has no exact original receipt")
	}
	if deps != nil {
		original := fact.ApplicabilityDependencies.OwnerRevisionSet
		observed := *deps
		if original.DefinitionRevision != observed.DefinitionRevision || len(original.Entries) != len(observed.Entries) {
			return fmt.Errorf("evidence applicability observation changed dependency identity")
		}
		for index, entry := range original.Entries {
			if ownerRevisionResourceKey(entry) != ownerRevisionResourceKey(observed.Entries[index]) {
				return fmt.Errorf("evidence applicability observation changed resource identity")
			}
		}
	}
	return nil
}

func validateRuntimeEvidenceApplicabilityObservationTransition(facts RuntimeFacts, receipts []RuntimeOperationReceipt, stateRevision uint64, ledger RuntimeCWIReconciliationLedger, previous *RuntimeStateRecord) error {
	if len(facts.EvidenceApplicabilityObservations) > RuntimeEvidenceApplicabilityObservationLimit {
		return fmt.Errorf("evidence applicability observation ledger exceeds bound")
	}
	if len(facts.EvidenceApplicabilityDependencyPool) > RuntimeEvidenceApplicabilityObservationLimit {
		return fmt.Errorf("evidence applicability dependency pool exceeds bound")
	}
	poolDigests := make(map[string]struct{}, len(facts.EvidenceApplicabilityDependencyPool))
	for idx, entry := range facts.EvidenceApplicabilityDependencyPool {
		committedPool := previous != nil && idx < len(previous.Facts.EvidenceApplicabilityDependencyPool) &&
			equalRuntimeOwnerRevisionSetPoolEntry(&entry, &previous.Facts.EvidenceApplicabilityDependencyPool[idx])
		if !committedPool {
			if err := validateRuntimeOwnerRevisionSetPoolEntry(entry); err != nil {
				return err
			}
		}
		if _, dup := poolDigests[entry.Digest]; dup {
			return fmt.Errorf("evidence applicability dependency pool has duplicate digest")
		}
		poolDigests[entry.Digest] = struct{}{}
	}
	referencedPool := make([]bool, len(facts.EvidenceApplicabilityDependencyPool))
	seen := make(map[string]bool, len(facts.EvidenceApplicabilityObservations))
	type revisionSourceKey struct {
		revision uint64
		sourceID common.EvidenceRecordID
	}
	seenAtRevision := make(map[revisionSourceKey]bool, len(facts.EvidenceApplicabilityObservations))
	var prior uint64
	var validationCtx *applicabilityTransitionValidationCtx
	for index, observation := range facts.EvidenceApplicabilityObservations {
		sourceKey := revisionSourceKey{revision: observation.RecordedAtStateRevision, sourceID: observation.Request.SourceEvidenceID}
		if observation.RecordedAtStateRevision < prior || observation.RecordedAtStateRevision > stateRevision || EvidenceRevisionAfter(observation.Request.EvidenceRevision, facts.EvidenceRevision) || seen[observation.Request.RequestID] || seenAtRevision[sourceKey] {
			return fmt.Errorf("evidence applicability observation ledger has stale/duplicate/reordered fence")
		}
		if err := observation.ValidateRaw(); err != nil {
			return err
		}
		_, poolIdx, err := resolveRuntimeEvidenceApplicabilityPoolRefUnchecked(facts.EvidenceApplicabilityDependencyPool, observation)
		if err != nil {
			return err
		}
		if poolIdx >= 0 {
			referencedPool[poolIdx] = true
		}
		poolEntryCommitted := poolIdx < 0 || (previous != nil && poolIdx < len(previous.Facts.EvidenceApplicabilityDependencyPool) &&
			equalRuntimeOwnerRevisionSetPoolEntry(&facts.EvidenceApplicabilityDependencyPool[poolIdx], &previous.Facts.EvidenceApplicabilityDependencyPool[poolIdx]))
		committed := previous != nil && index < len(previous.Facts.EvidenceApplicabilityObservations) &&
			equalRuntimeEvidenceApplicabilityObservation(&observation, &previous.Facts.EvidenceApplicabilityObservations[index]) &&
			poolEntryCommitted
		if !committed {
			if validationCtx == nil {
				validationCtx = newApplicabilityTransitionValidationCtx(facts, receipts, ledger)
			}
			if err := validationCtx.validateSource(observation, poolIdx); err != nil {
				return err
			}
		}
		if observation.Request.ReconciliationRequestHash != "" {
			found := false
			if validationCtx != nil {
				_, found = validationCtx.reconciliationHashes[observation.Request.ReconciliationRequestHash]
			} else {
				if ledger.Request != nil && ledger.RequestHash == observation.Request.ReconciliationRequestHash {
					found = true
				}
				for _, historical := range ledger.History {
					if historical.RequestHash == observation.Request.ReconciliationRequestHash {
						found = true
						break
					}
				}
			}
			if !found {
				return fmt.Errorf("evidence applicability observation has no original reconciliation read fence")
			}
		}
		seen[observation.Request.RequestID] = true
		seenAtRevision[sourceKey] = true
		prior = observation.RecordedAtStateRevision
	}
	for _, used := range referencedPool {
		if !used {
			return fmt.Errorf("evidence applicability dependency pool has unreferenced entry")
		}
	}
	return nil
}
