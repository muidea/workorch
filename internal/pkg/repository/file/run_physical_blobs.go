package file

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/muidea/workorch/internal/pkg/common"
	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

const (
	runPhysicalBlobThresholdBytes        = 2048
	runPhysicalNestedExternalizeMinBytes = 16384
	maxRunPhysicalBlobNestedWriteDepth   = 4
	runPhysicalBlobKey                   = "$workorch_blob"
	runPhysicalBlobChunkKey              = "$workorch_blob_chunk"
	runPhysicalBlobArrayChunkSize        = 64
	runPhysicalBlobsDirName              = "blobs"
	runPhysicalBlobWriteBufPoolMaxCap    = 128 << 20
)

var (
	runPhysicalBlobMarker          = []byte(`"` + runPhysicalBlobKey + `"`)
	runPhysicalBlobChunkMarker     = []byte(`"` + runPhysicalBlobChunkKey + `"`)
	runPhysicalBlobWriteBufPool    = sync.Pool{New: func() any { return new(bytes.Buffer) }}
	runPhysicalImmutableObjectKeys = map[string]struct{}{
		"RuntimeBootstrap":       {},
		"DefinitionSeed":         {},
		"Definition":             {},
		"Manifest":               {},
		"ReconciliationContract": {},
		"CoverageOrderDocument":  {},
		"MergedDocument":         {},
		"Activation":             {},
	}
	// Note: top-level "RuntimeState" must NEVER be added here so cold inventory
	// reads can inspect StateRevision directly without expanding RuntimeState.
	runPhysicalNestedHeavyKeys = map[string]struct{}{
		"OperationAdmissibilities":              {},
		"MutationInputCatalogs":                 {},
		"ValidationSurfaces":                    {},
		"GenerationContext":                     {},
		"ProofRequirementBindings":              {},
		"ImplementationWorkCommitment":          {},
		"AdmissionImplementationWorkCommitment": {},
		"WorkingBinding":                        {},
		"ScopeObservation":                      {},
		"CandidateManifest":                     {},
		"AssessmentAuthorityInput":              {},
		"ProofObligations":                      {},
		"Manifest":                              {},
		"Snapshot":                              {},
	}
)

type runPhysicalBlobRef struct {
	Digest string
	Bytes  int
}

type runPhysicalBlobStat struct {
	size            int64
	modTimeUnixNano int64
}

const maxVerifiedWriteBlobsEntries = 16384

var (
	verifiedWriteBlobsMu sync.RWMutex
	verifiedWriteBlobs   = map[string]runPhysicalBlobStat{}
)

func recordVerifiedWriteBlob(blobPath string, stat runPhysicalBlobStat) {
	verifiedWriteBlobsMu.Lock()
	if _, exists := verifiedWriteBlobs[blobPath]; !exists && len(verifiedWriteBlobs) >= maxVerifiedWriteBlobsEntries {
		verifiedWriteBlobs = make(map[string]runPhysicalBlobStat, maxVerifiedWriteBlobsEntries/4)
	}
	verifiedWriteBlobs[blobPath] = stat
	verifiedWriteBlobsMu.Unlock()
}

func evictRunPhysicalBlobCache(runFilePath string) {
	runFilePath = strings.TrimSpace(runFilePath)
	if runFilePath == "" {
		return
	}
	blobsDir := filepath.Clean(filepath.Join(filepath.Dir(runFilePath), runPhysicalBlobsDirName))
	prefix := blobsDir + string(os.PathSeparator)
	verifiedWriteBlobsMu.Lock()
	for key := range verifiedWriteBlobs {
		if key == blobsDir || strings.HasPrefix(key, prefix) {
			delete(verifiedWriteBlobs, key)
		}
	}
	verifiedWriteBlobsMu.Unlock()
}

func isJSONWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func scanJSONStringEnd(data []byte, start int) (int, bool) {
	if start < 0 || start >= len(data) || data[start] != '"' {
		return 0, false
	}
	for pos := start + 1; pos < len(data); {
		rel := bytes.IndexByte(data[pos:], '"')
		if rel < 0 {
			return 0, false
		}
		quote := pos + rel
		backslashes := 0
		for j := quote - 1; j > start && data[j] == '\\'; j-- {
			backslashes++
		}
		if backslashes%2 == 0 {
			return quote + 1, true
		}
		pos = quote + 1
	}
	return 0, false
}

func isJSONObjectKey(data []byte, afterString int) bool {
	for i := afterString; i < len(data); i++ {
		if !isJSONWhitespace(data[i]) {
			return data[i] == ':'
		}
	}
	return false
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func verifyRunPhysicalBlobsDirExisting(blobsDir string) error {
	info, err := os.Lstat(blobsDir)
	if err != nil {
		return fmt.Errorf("%w: inspect run blobs dir: %v", common.ErrConflict, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%w: run blobs path is not a regular directory", common.ErrConflict)
	}
	return nil
}

func ensureRunPhysicalBlobsDir(blobsDir string) error {
	info, err := os.Lstat(blobsDir)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("%w: inspect run blobs dir: %v", common.ErrConflict, err)
		}
		if mkErr := os.MkdirAll(blobsDir, 0o700); mkErr != nil {
			return mkErr
		}
		info, err = os.Lstat(blobsDir)
		if err != nil {
			return err
		}
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%w: run blobs path is not a regular directory", common.ErrConflict)
	}
	return nil
}

func ensureRunPhysicalBlobWritten(blobsDir, digestHex string, expectedSum [sha256.Size]byte, rawLiteral []byte) error {
	blobPath := filepath.Clean(filepath.Join(blobsDir, digestHex+".blob"))
	info, err := os.Lstat(blobPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		if _, commitErr := commitFileAtomically(blobPath, rawLiteral, 0o600); commitErr != nil {
			return commitErr
		}
		committedInfo, statErr := os.Lstat(blobPath)
		if statErr != nil {
			return statErr
		}
		if committedInfo.Mode()&os.ModeSymlink != 0 || !committedInfo.Mode().IsRegular() || committedInfo.Size() != int64(len(rawLiteral)) {
			return fmt.Errorf("%w: committed run blob metadata invalid", common.ErrConflict)
		}
		recordVerifiedWriteBlob(blobPath, runPhysicalBlobStat{size: committedInfo.Size(), modTimeUnixNano: committedInfo.ModTime().UnixNano()})
		return nil
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() != int64(len(rawLiteral)) {
		return fmt.Errorf("%w: existing run blob metadata mismatch for %s", common.ErrConflict, digestHex)
	}
	stat := runPhysicalBlobStat{size: info.Size(), modTimeUnixNano: info.ModTime().UnixNano()}
	verifiedWriteBlobsMu.RLock()
	cached, ok := verifiedWriteBlobs[blobPath]
	verifiedWriteBlobsMu.RUnlock()
	if ok && cached == stat {
		return nil
	}
	existing, readErr := os.ReadFile(blobPath)
	if readErr != nil {
		return fmt.Errorf("%w: read existing run blob %s: %v", common.ErrConflict, digestHex, readErr)
	}
	if len(existing) != len(rawLiteral) || sha256.Sum256(existing) != expectedSum || !bytes.Equal(existing, rawLiteral) {
		return fmt.Errorf("%w: existing run blob %s content mismatch", common.ErrConflict, digestHex)
	}
	recordVerifiedWriteBlob(blobPath, stat)
	return nil
}

func isRunPhysicalImmutableObjectKey(key string) bool {
	_, ok := runPhysicalImmutableObjectKeys[key]
	return ok
}

func isRunPhysicalNestedHeavyKey(key string) bool {
	_, ok := runPhysicalNestedHeavyKeys[key]
	return ok
}

type runPhysicalBlobWriterState struct {
	blobsDir          string
	dirVerified       bool
	writtenThisPass   map[string]struct{}
	referencedDigests *[]string
	nestedDepth       int
}

func (st *runPhysicalBlobWriterState) ensureDir() error {
	if st.dirVerified {
		return nil
	}
	if err := ensureRunPhysicalBlobsDir(st.blobsDir); err != nil {
		return err
	}
	st.dirVerified = true
	return nil
}

func (st *runPhysicalBlobWriterState) writeBlobRef(out *bytes.Buffer, markerKey string, raw []byte) error {
	if err := st.ensureDir(); err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	digestHex := hex.EncodeToString(sum[:])
	if _, seen := st.writtenThisPass[digestHex]; !seen {
		if err := ensureRunPhysicalBlobWritten(st.blobsDir, digestHex, sum, raw); err != nil {
			return err
		}
		st.writtenThisPass[digestHex] = struct{}{}
	}
	if st.referencedDigests != nil {
		*st.referencedDigests = append(*st.referencedDigests, digestHex)
	}
	out.WriteString(`{"`)
	out.WriteString(markerKey)
	out.WriteString(`":"`)
	out.WriteString(digestHex)
	out.WriteString(`","bytes":`)
	out.WriteString(strconv.Itoa(len(raw)))
	out.WriteByte('}')
	return nil
}

func skipJSONWhitespace(data []byte, pos, end int) int {
	for pos < end && isJSONWhitespace(data[pos]) {
		pos++
	}
	return pos
}

func trimJSONWhitespace(data []byte, start, end int) (int, int) {
	start = skipJSONWhitespace(data, start, end)
	for end > start && isJSONWhitespace(data[end-1]) {
		end--
	}
	return start, end
}

func unquoteJSONObjectKey(raw []byte) (string, error) {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return "", fmt.Errorf("%w: invalid json object key", common.ErrInvalidArgument)
	}
	inner := raw[1 : len(raw)-1]
	if bytes.IndexByte(inner, '\\') < 0 {
		return string(inner), nil
	}
	var key string
	if err := json.Unmarshal(raw, &key); err != nil {
		return "", fmt.Errorf("%w: unmarshal json object key: %v", common.ErrInvalidArgument, err)
	}
	return key, nil
}

func canChunkArrayWindow(data []byte, window [][2]int) bool {
	if len(window) != runPhysicalBlobArrayChunkSize {
		return false
	}
	totalRawLen := window[len(window)-1][1] - window[0][0]
	if totalRawLen < runPhysicalBlobThresholdBytes {
		return false
	}
	for _, span := range window {
		elemLen := span[1] - span[0]
		if elemLen <= 0 || elemLen >= runPhysicalBlobThresholdBytes {
			return false
		}
		if data[span[0]] == '{' && (isUnquotedBlobRefObjectStart(data, span[0]) || isUnquotedBlobChunkObjectStart(data, span[0])) {
			return false
		}
	}
	return true
}

func externalizeRunPhysicalValue(
	data []byte,
	start, end int,
	inArray bool,
	objectKey string,
	out *bytes.Buffer,
	st *runPhysicalBlobWriterState,
) (bool, error) {
	valStart, valEnd := trimJSONWhitespace(data, start, end)
	if valStart >= valEnd {
		return false, fmt.Errorf("%w: empty json value", common.ErrInvalidArgument)
	}
	out.Write(data[start:valStart])
	replaced := false
	raw := data[valStart:valEnd]
	switch data[valStart] {
	case '"':
		if len(raw) >= runPhysicalBlobThresholdBytes {
			if err := st.writeBlobRef(out, runPhysicalBlobKey, raw); err != nil {
				return false, err
			}
			replaced = true
		} else {
			out.Write(raw)
		}
	case '{':
		if isUnquotedBlobRefObjectStart(data, valStart) || isUnquotedBlobChunkObjectStart(data, valStart) {
			out.Write(raw)
		} else if len(raw) >= runPhysicalBlobThresholdBytes &&
			(inArray || isRunPhysicalImmutableObjectKey(objectKey) || (st.nestedDepth > 0 && isRunPhysicalNestedHeavyKey(objectKey))) {
			var err error
			replaced, err = externalizeNestedOrFlatBlob('{', data, valStart, valEnd, raw, out, st)
			if err != nil {
				return false, err
			}
		} else {
			var err error
			replaced, err = externalizeRunPhysicalContainer('{', data, valStart, valEnd, out, st)
			if err != nil {
				return false, err
			}
		}
	case '[':
		if len(raw) >= runPhysicalBlobThresholdBytes &&
			(inArray || (st.nestedDepth > 0 && isRunPhysicalNestedHeavyKey(objectKey))) {
			var err error
			replaced, err = externalizeNestedOrFlatBlob('[', data, valStart, valEnd, raw, out, st)
			if err != nil {
				return false, err
			}
		} else {
			var err error
			replaced, err = externalizeRunPhysicalContainer('[', data, valStart, valEnd, out, st)
			if err != nil {
				return false, err
			}
		}
	default:
		out.Write(raw)
	}
	out.Write(data[valEnd:end])
	return replaced, nil
}

func externalizeNestedOrFlatBlob(
	kind byte,
	data []byte,
	valStart, valEnd int,
	raw []byte,
	out *bytes.Buffer,
	st *runPhysicalBlobWriterState,
) (bool, error) {
	if len(raw) >= runPhysicalNestedExternalizeMinBytes && st.nestedDepth < maxRunPhysicalBlobNestedWriteDepth {
		var nestedBuf bytes.Buffer
		nestedBuf.Grow(len(raw))
		st.nestedDepth++
		nestedReplaced, err := externalizeRunPhysicalContainer(kind, data, valStart, valEnd, &nestedBuf, st)
		st.nestedDepth--
		if err != nil {
			return false, err
		}
		nestedBytes := nestedBuf.Bytes()
		if len(nestedBytes) >= runPhysicalBlobThresholdBytes &&
			!isUnquotedBlobRefObjectStart(nestedBytes, 0) &&
			!isUnquotedBlobChunkObjectStart(nestedBytes, 0) {
			if err := st.writeBlobRef(out, runPhysicalBlobKey, nestedBytes); err != nil {
				return false, err
			}
			return true, nil
		}
		out.Write(nestedBytes)
		return nestedReplaced, nil
	}
	if err := st.writeBlobRef(out, runPhysicalBlobKey, raw); err != nil {
		return false, err
	}
	return true, nil
}

func externalizeRunPhysicalContainer(
	kind byte,
	data []byte,
	valStart, valEnd int,
	out *bytes.Buffer,
	st *runPhysicalBlobWriterState,
) (bool, error) {
	replaced := false
	switch kind {
	case '{':
		out.WriteByte('{')
		cursor := valStart + 1
		pos := skipJSONWhitespace(data, valStart+1, valEnd-1)
		if pos < valEnd-1 {
			for {
				keyEnd, ok := scanJSONStringEnd(data[:valEnd-1], pos)
				if !ok {
					return false, fmt.Errorf("%w: invalid json object key", common.ErrInvalidArgument)
				}
				keyName, err := unquoteJSONObjectKey(data[pos:keyEnd])
				if err != nil {
					return false, err
				}
				colonPos := skipJSONWhitespace(data, keyEnd, valEnd-1)
				if colonPos >= valEnd-1 || data[colonPos] != ':' {
					return false, fmt.Errorf("%w: expected colon in json object", common.ErrInvalidArgument)
				}
				childPos := skipJSONWhitespace(data, colonPos+1, valEnd-1)
				childEnd, ok := scanJSONValueEnd(data[:valEnd-1], childPos)
				if !ok {
					return false, fmt.Errorf("%w: invalid json object value", common.ErrInvalidArgument)
				}
				cStart, cEnd := trimJSONWhitespace(data, childPos, childEnd)
				out.Write(data[cursor:cStart])
				childReplaced, err := externalizeRunPhysicalValue(data, cStart, cEnd, false, keyName, out, st)
				if err != nil {
					return false, err
				}
				if childReplaced {
					replaced = true
				}
				cursor = cEnd
				pos = skipJSONWhitespace(data, childEnd, valEnd-1)
				if pos >= valEnd-1 {
					break
				}
				if data[pos] != ',' {
					return false, fmt.Errorf("%w: expected comma in json object", common.ErrInvalidArgument)
				}
				pos = skipJSONWhitespace(data, pos+1, valEnd-1)
				if pos >= valEnd-1 {
					return false, fmt.Errorf("%w: trailing comma in json object", common.ErrInvalidArgument)
				}
			}
		}
		out.Write(data[cursor:valEnd])
	case '[':
		var elems [][2]int
		pos := skipJSONWhitespace(data, valStart+1, valEnd-1)
		if pos < valEnd-1 {
			for {
				elemEnd, ok := scanJSONValueEnd(data[:valEnd-1], pos)
				if !ok {
					return false, fmt.Errorf("%w: invalid json array element", common.ErrInvalidArgument)
				}
				eStart, eEnd := trimJSONWhitespace(data, pos, elemEnd)
				elems = append(elems, [2]int{eStart, eEnd})
				pos = skipJSONWhitespace(data, elemEnd, valEnd-1)
				if pos >= valEnd-1 {
					break
				}
				if data[pos] != ',' {
					return false, fmt.Errorf("%w: expected comma in json array", common.ErrInvalidArgument)
				}
				pos = skipJSONWhitespace(data, pos+1, valEnd-1)
				if pos >= valEnd-1 {
					return false, fmt.Errorf("%w: trailing comma in json array", common.ErrInvalidArgument)
				}
			}
		}
		out.WriteByte('[')
		cursor := valStart + 1
		for idx := 0; idx < len(elems); {
			out.Write(data[cursor:elems[idx][0]])
			if idx+runPhysicalBlobArrayChunkSize <= len(elems) && canChunkArrayWindow(data, elems[idx:idx+runPhysicalBlobArrayChunkSize]) {
				chunkRaw := data[elems[idx][0]:elems[idx+runPhysicalBlobArrayChunkSize-1][1]]
				if err := st.writeBlobRef(out, runPhysicalBlobChunkKey, chunkRaw); err != nil {
					return false, err
				}
				replaced = true
				cursor = elems[idx+runPhysicalBlobArrayChunkSize-1][1]
				idx += runPhysicalBlobArrayChunkSize
				continue
			}
			elemReplaced, err := externalizeRunPhysicalValue(data, elems[idx][0], elems[idx][1], true, "", out, st)
			if err != nil {
				return false, err
			}
			if elemReplaced {
				replaced = true
			}
			cursor = elems[idx][1]
			idx++
		}
		out.Write(data[cursor:valEnd])
	}
	return replaced, nil
}

// externalizeRunPhysicalBlobs replaces large JSON string/array-element/immutable
// snapshot values and 64-element sub-threshold array chunks in canonicalJSON with
// content-addressed SHA-256 blob references stored atomically under
// `<dir>/blobs/<sha256>.blob` prior to run.json publication. Object keys and
// sub-threshold values are never externalized.
func externalizeRunPhysicalBlobs(runFilePath string, canonicalJSON []byte) ([]byte, error) {
	var out bytes.Buffer
	return externalizeRunPhysicalBlobsInto(runFilePath, canonicalJSON, &out)
}

func externalizeRunPhysicalBlobsInto(runFilePath string, canonicalJSON []byte, out *bytes.Buffer) ([]byte, error) {
	if strings.TrimSpace(runFilePath) == "" {
		return nil, fmt.Errorf("%w: run file path is empty", common.ErrInvalidArgument)
	}
	if out == nil {
		out = new(bytes.Buffer)
	}
	rootStart := skipJSONWhitespace(canonicalJSON, 0, len(canonicalJSON))
	rootEnd, ok := scanJSONValueEnd(canonicalJSON, rootStart)
	if !ok {
		return nil, fmt.Errorf("%w: invalid json payload", common.ErrInvalidArgument)
	}
	if skipJSONWhitespace(canonicalJSON, rootEnd, len(canonicalJSON)) != len(canonicalJSON) {
		return nil, fmt.Errorf("%w: trailing tokens in json payload", common.ErrInvalidArgument)
	}
	st := runPhysicalBlobWriterState{
		blobsDir:        filepath.Clean(filepath.Join(filepath.Dir(runFilePath), runPhysicalBlobsDirName)),
		writtenThisPass: make(map[string]struct{}),
	}
	growHint := len(canonicalJSON)
	if growHint > 4<<20 {
		growHint = 4 << 20
	}
	out.Grow(growHint)
	replaced, err := externalizeRunPhysicalValue(canonicalJSON, 0, len(canonicalJSON), false, "", out, &st)
	if err != nil {
		return nil, err
	}
	if !replaced {
		out.Reset()
		return canonicalJSON, nil
	}
	return out.Bytes(), nil
}

func verifyCachedRunPhysicalBlobsExist(blobsDir string, dirVerified *bool, digests []string) (bool, error) {
	if len(digests) == 0 {
		return true, nil
	}
	if !*dirVerified {
		if err := verifyRunPhysicalBlobsDirExisting(blobsDir); err != nil {
			return false, err
		}
		*dirVerified = true
	}
	verifiedWriteBlobsMu.RLock()
	defer verifiedWriteBlobsMu.RUnlock()
	for _, digestHex := range digests {
		blobPath := filepath.Clean(filepath.Join(blobsDir, digestHex+".blob"))
		info, err := os.Lstat(blobPath)
		if err != nil {
			return false, fmt.Errorf("%w: missing cached run physical blob %s: %v", common.ErrConflict, digestHex, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return false, fmt.Errorf("%w: invalid cached run physical blob %s", common.ErrConflict, digestHex)
		}
		cached, ok := verifiedWriteBlobs[blobPath]
		if !ok {
			return false, nil
		}
		if cached.size != info.Size() || cached.modTimeUnixNano != info.ModTime().UnixNano() {
			return false, fmt.Errorf("%w: modified cached run physical blob %s", common.ErrConflict, digestHex)
		}
	}
	return true, nil
}

func extractJSONObjectFieldKeyBeforeColon(data []byte, minPos, valueStart int) (string, bool) {
	j := valueStart - 1
	for j >= minPos && isJSONWhitespace(data[j]) {
		j--
	}
	if j < minPos || data[j] != ':' {
		return "", false
	}
	j--
	for j >= minPos && isJSONWhitespace(data[j]) {
		j--
	}
	if j < minPos || data[j] != '"' {
		return "", false
	}
	quoteEnd := j + 1
	k := j - 1
	for k >= minPos {
		if data[k] == '"' {
			backslashes := 0
			for b := k - 1; b >= minPos && data[b] == '\\'; b-- {
				backslashes++
			}
			if backslashes%2 == 0 {
				key, err := unquoteJSONObjectKey(data[k:quoteEnd])
				if err != nil {
					return "", false
				}
				return key, true
			}
		}
		k--
	}
	return "", false
}

func scanJSONObjectFieldRanges(data []byte, objStart, objEnd int) ([][3]int, []string, error) {
	pos := skipJSONWhitespace(data, objStart+1, objEnd-1)
	if pos >= objEnd-1 {
		return nil, nil, nil
	}
	var ranges [][3]int
	var keys []string
	for {
		keyEnd, ok := scanJSONStringEnd(data[:objEnd-1], pos)
		if !ok {
			return nil, nil, fmt.Errorf("%w: invalid json object key", common.ErrInvalidArgument)
		}
		keyName, err := unquoteJSONObjectKey(data[pos:keyEnd])
		if err != nil {
			return nil, nil, err
		}
		colonPos := skipJSONWhitespace(data, keyEnd, objEnd-1)
		if colonPos >= objEnd-1 || data[colonPos] != ':' {
			return nil, nil, fmt.Errorf("%w: expected colon in json object", common.ErrInvalidArgument)
		}
		valPos := skipJSONWhitespace(data, colonPos+1, objEnd-1)
		valEnd, ok := scanJSONValueEnd(data[:objEnd-1], valPos)
		if !ok {
			return nil, nil, fmt.Errorf("%w: invalid json object value", common.ErrInvalidArgument)
		}
		vStart, vEnd := trimJSONWhitespace(data, valPos, valEnd)
		ranges = append(ranges, [3]int{pos, vStart, vEnd})
		keys = append(keys, keyName)
		pos = skipJSONWhitespace(data, valEnd, objEnd-1)
		if pos >= objEnd-1 {
			break
		}
		if data[pos] != ',' {
			return nil, nil, fmt.Errorf("%w: expected comma in json object", common.ErrInvalidArgument)
		}
		pos = skipJSONWhitespace(data, pos+1, objEnd-1)
		if pos >= objEnd-1 {
			return nil, nil, fmt.Errorf("%w: trailing comma in json object", common.ErrInvalidArgument)
		}
	}
	return ranges, keys, nil
}

func externalizeRunStateWithSpans(
	canonicalBytes []byte,
	stateStart, stateEnd int,
	stateSpans *rc.RuntimeStateJSONSpans,
	prevDiskCache *runPhysicalDiskSpanCache,
	path, blobsDir string,
	buf *bytes.Buffer,
	st *runPhysicalBlobWriterState,
	nextCache *runPhysicalDiskSpanCache,
) (bool, error) {
	if stateSpans == nil || stateEnd <= stateStart || canonicalBytes[stateStart] != '{' || canonicalBytes[stateEnd-1] != '}' {
		return externalizeRunPhysicalValue(canonicalBytes, stateStart, stateEnd, false, "RuntimeState", buf, st)
	}
	active := make([]int, 0, len(stateSpans.Fields))
	for i := range stateSpans.Fields {
		if stateSpans.Fields[i].Present {
			active = append(active, i)
		}
	}
	if len(active) == 0 {
		return externalizeRunPhysicalValue(canonicalBytes, stateStart, stateEnd, false, "RuntimeState", buf, st)
	}
	sort.Slice(active, func(a, b int) bool {
		return stateSpans.Fields[active[a]].Start < stateSpans.Fields[active[b]].Start
	})
	cursor := stateStart
	for _, i := range active {
		span := stateSpans.Fields[i]
		absStart := stateStart + span.Start
		absEnd := stateStart + span.End
		if absStart <= cursor || absEnd <= absStart || absEnd >= stateEnd {
			return false, fmt.Errorf("%w: runtime state span out of range", common.ErrConflict)
		}
		cursor = absEnd
	}

	replaced := false
	cursor = stateStart
	for _, i := range active {
		span := stateSpans.Fields[i]
		absStart := stateStart + span.Start
		absEnd := stateStart + span.End
		fieldKey, ok := extractJSONObjectFieldKeyBeforeColon(canonicalBytes, cursor, absStart)
		if !ok {
			return false, fmt.Errorf("%w: runtime state field key missing before span", common.ErrConflict)
		}
		buf.Write(canonicalBytes[cursor:absStart])
		if span.ReusedFromPreimage && prevDiskCache != nil && prevDiskCache.path == path && len(prevDiskCache.stateFieldBytes[i]) > 0 {
			valid, err := verifyCachedRunPhysicalBlobsExist(blobsDir, &st.dirVerified, prevDiskCache.stateFieldBlobs[i])
			if err != nil {
				return false, err
			}
			if valid {
				buf.Write(prevDiskCache.stateFieldBytes[i])
				nextCache.stateFieldBytes[i] = prevDiskCache.stateFieldBytes[i]
				nextCache.stateFieldBlobs[i] = prevDiskCache.stateFieldBlobs[i]
				if len(prevDiskCache.stateFieldBlobs[i]) > 0 {
					replaced = true
				}
				cursor = absEnd
				continue
			}
		}
		var fieldBlobs []string
		st.referencedDigests = &fieldBlobs
		capStart := buf.Len()
		fieldReplaced, err := externalizeRunPhysicalValue(canonicalBytes, absStart, absEnd, false, fieldKey, buf, st)
		st.referencedDigests = nil
		if err != nil {
			return false, err
		}
		if fieldReplaced {
			replaced = true
		}
		if (absEnd-absStart) >= 256 || len(fieldBlobs) > 0 {
			nextCache.stateFieldBytes[i] = slices.Clone(buf.Bytes()[capStart:])
			nextCache.stateFieldBlobs[i] = fieldBlobs
		}
		cursor = absEnd
	}
	buf.Write(canonicalBytes[cursor:stateEnd])
	return replaced, nil
}

func externalizeRunMapWithMetaInto(
	path string,
	canonicalBytes []byte,
	meta runPhysicalWriteMeta,
	buf *bytes.Buffer,
) ([]byte, *runPhysicalDiskSpanCache, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil, fmt.Errorf("%w: run file path is empty", common.ErrInvalidArgument)
	}
	if meta.writtenEnd <= meta.writtenStart || meta.writtenStart < 0 || meta.writtenEnd > len(canonicalBytes) ||
		canonicalBytes[0] != '{' || canonicalBytes[len(canonicalBytes)-1] != '}' {
		diskBytes, err := externalizeRunPhysicalBlobsInto(path, canonicalBytes, buf)
		return diskBytes, nil, err
	}
	blobsDir := filepath.Clean(filepath.Join(filepath.Dir(path), runPhysicalBlobsDirName))
	st := runPhysicalBlobWriterState{
		blobsDir:        blobsDir,
		writtenThisPass: make(map[string]struct{}),
	}
	topRanges, _, err := scanJSONObjectFieldRanges(canonicalBytes, 0, len(canonicalBytes))
	if err != nil {
		return nil, nil, err
	}
	nextCache := &runPhysicalDiskSpanCache{path: path}
	growHint := len(canonicalBytes)
	if growHint > 4<<20 {
		growHint = 4 << 20
	}
	buf.Grow(growHint)
	cursor := 0
	replaced := false
	for _, r := range topRanges {
		vStart, vEnd := r[1], r[2]
		buf.Write(canonicalBytes[cursor:vStart])
		if vStart == meta.writtenStart && vEnd == meta.writtenEnd && canonicalBytes[vStart] == '{' && canonicalBytes[vEnd-1] == '}' {
			runRanges, runKeys, err := scanJSONObjectFieldRanges(canonicalBytes, vStart, vEnd)
			if err != nil {
				return nil, nil, err
			}
			runCursor := vStart
			for idx, fr := range runRanges {
				fStart, fEnd := fr[1], fr[2]
				fieldKey := runKeys[idx]
				buf.Write(canonicalBytes[runCursor:fStart])
				switch {
				case meta.bootstrapEnd > meta.bootstrapStart && fStart == meta.bootstrapStart && fEnd == meta.bootstrapEnd:
					if meta.bootstrapReused && meta.prevDiskCache != nil && meta.prevDiskCache.path == path && len(meta.prevDiskCache.bootstrapBytes) > 0 {
						valid, err := verifyCachedRunPhysicalBlobsExist(blobsDir, &st.dirVerified, meta.prevDiskCache.bootstrapBlobs)
						if err != nil {
							return nil, nil, err
						}
						if valid {
							buf.Write(meta.prevDiskCache.bootstrapBytes)
							nextCache.bootstrapBytes = meta.prevDiskCache.bootstrapBytes
							nextCache.bootstrapBlobs = meta.prevDiskCache.bootstrapBlobs
							if len(meta.prevDiskCache.bootstrapBlobs) > 0 {
								replaced = true
							}
							runCursor = fEnd
							continue
						}
					}
					var bootBlobs []string
					st.referencedDigests = &bootBlobs
					capStart := buf.Len()
					bootReplaced, err := externalizeRunPhysicalValue(canonicalBytes, fStart, fEnd, false, fieldKey, buf, &st)
					st.referencedDigests = nil
					if err != nil {
						return nil, nil, err
					}
					if bootReplaced {
						replaced = true
					}
					nextCache.bootstrapBytes = slices.Clone(buf.Bytes()[capStart:])
					nextCache.bootstrapBlobs = bootBlobs
				case meta.stateEnd > meta.stateStart && meta.stateSpans != nil && fStart == meta.stateStart && fEnd == meta.stateEnd:
					stateReplaced, err := externalizeRunStateWithSpans(
						canonicalBytes, fStart, fEnd, meta.stateSpans, meta.prevDiskCache, path, blobsDir, buf, &st, nextCache,
					)
					if err != nil {
						return nil, nil, err
					}
					if stateReplaced {
						replaced = true
					}
				default:
					fieldReplaced, err := externalizeRunPhysicalValue(canonicalBytes, fStart, fEnd, false, fieldKey, buf, &st)
					if err != nil {
						return nil, nil, err
					}
					if fieldReplaced {
						replaced = true
					}
				}
				runCursor = fEnd
			}
			buf.Write(canonicalBytes[runCursor:vEnd])
		} else {
			otherReplaced, err := externalizeRunPhysicalValue(canonicalBytes, vStart, vEnd, false, "", buf, &st)
			if err != nil {
				return nil, nil, err
			}
			if otherReplaced {
				replaced = true
			}
		}
		cursor = vEnd
	}
	buf.Write(canonicalBytes[cursor:])
	if !replaced {
		buf.Reset()
		return canonicalBytes, nextCache, nil
	}
	return buf.Bytes(), nextCache, nil
}

func publishRunInventoryPhysicalBytes(
	path string,
	images runInventoryPhysicalMap,
	canonicalBytes []byte,
	meta runPhysicalWriteMeta,
	perm os.FileMode,
	commit atomicFileCommitFunc,
) error {
	buf := runPhysicalBlobWriteBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		capBytes := buf.Cap()
		buf.Reset()
		if capBytes <= runPhysicalBlobWriteBufPoolMaxCap {
			runPhysicalBlobWriteBufPool.Put(buf)
		}
	}()
	diskBytes, nextCache, err := externalizeRunMapWithMetaInto(path, canonicalBytes, meta, buf)
	if err != nil {
		return err
	}
	if nextCache != nil {
		if img, ok := images[meta.writtenID]; ok && (!meta.isTerminal || shouldKeepTerminalRunCached(img)) {
			img.diskCache = nextCache
			images[meta.writtenID] = img
		}
	}
	return publishMapBytes(path, images, diskBytes, perm, commit)
}

func publishRunPhysicalBytes[M ~map[K]V, K comparable, V any](path string, items M, canonicalBytes []byte, perm os.FileMode, commit atomicFileCommitFunc) error {
	buf := runPhysicalBlobWriteBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		capBytes := buf.Cap()
		buf.Reset()
		if capBytes <= runPhysicalBlobWriteBufPoolMaxCap {
			runPhysicalBlobWriteBufPool.Put(buf)
		}
	}()
	diskBytes, err := externalizeRunPhysicalBlobsInto(path, canonicalBytes, buf)
	if err != nil {
		return err
	}
	return publishMapBytes(path, items, diskBytes, perm, commit)
}

func isUnquotedBlobRefObjectStart(data []byte, bracePos int) bool {
	j := bracePos + 1
	for j < len(data) && isJSONWhitespace(data[j]) {
		j++
	}
	return bytes.HasPrefix(data[j:], runPhysicalBlobMarker)
}

func isUnquotedBlobChunkObjectStart(data []byte, bracePos int) bool {
	j := bracePos + 1
	for j < len(data) && isJSONWhitespace(data[j]) {
		j++
	}
	return bytes.HasPrefix(data[j:], runPhysicalBlobChunkMarker)
}

func scanJSONContainerEnd(data []byte, start int, openByte, closeByte byte) (int, bool) {
	if start < 0 || start >= len(data) || data[start] != openByte {
		return 0, false
	}
	depth := 0
	for i := start; i < len(data); {
		switch data[i] {
		case '"':
			end, ok := scanJSONStringEnd(data, i)
			if !ok {
				return 0, false
			}
			i = end
		case openByte:
			depth++
			i++
		case closeByte:
			depth--
			i++
			if depth == 0 {
				return i, true
			}
		default:
			i++
		}
	}
	return 0, false
}

func scanJSONObjectEnd(data []byte, braceStart int) (int, bool) {
	return scanJSONContainerEnd(data, braceStart, '{', '}')
}

func scanJSONArrayEnd(data []byte, bracketStart int) (int, bool) {
	return scanJSONContainerEnd(data, bracketStart, '[', ']')
}

func scanJSONValueEnd(data []byte, start int) (int, bool) {
	pos := skipJSONWhitespace(data, start, len(data))
	if pos >= len(data) {
		return 0, false
	}
	switch data[pos] {
	case '"':
		return scanJSONStringEnd(data, pos)
	case '{':
		return scanJSONObjectEnd(data, pos)
	case '[':
		return scanJSONArrayEnd(data, pos)
	default:
		i := pos
		for i < len(data) {
			c := data[i]
			if isJSONWhitespace(c) || c == ',' || c == '}' || c == ']' {
				break
			}
			i++
		}
		if i == pos {
			return 0, false
		}
		return i, true
	}
}

func decodeStrictRunPhysicalBlobRefWithKey(objBytes []byte, markerKey string) (runPhysicalBlobRef, error) {
	dec := json.NewDecoder(bytes.NewReader(objBytes))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return runPhysicalBlobRef{}, fmt.Errorf("%w: invalid run physical blob reference", common.ErrConflict)
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return runPhysicalBlobRef{}, fmt.Errorf("%w: invalid run physical blob reference", common.ErrConflict)
	}
	var (
		ref       runPhysicalBlobRef
		seenBlob  bool
		seenBytes bool
	)
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return runPhysicalBlobRef{}, fmt.Errorf("%w: invalid run physical blob reference", common.ErrConflict)
		}
		key, ok := keyTok.(string)
		if !ok {
			return runPhysicalBlobRef{}, fmt.Errorf("%w: invalid run physical blob reference", common.ErrConflict)
		}
		valTok, err := dec.Token()
		if err != nil {
			return runPhysicalBlobRef{}, fmt.Errorf("%w: invalid run physical blob reference", common.ErrConflict)
		}
		switch key {
		case markerKey:
			if seenBlob {
				return runPhysicalBlobRef{}, fmt.Errorf("%w: duplicate run physical blob key", common.ErrConflict)
			}
			val, ok := valTok.(string)
			if !ok {
				return runPhysicalBlobRef{}, fmt.Errorf("%w: invalid run physical blob digest", common.ErrConflict)
			}
			ref.Digest = val
			seenBlob = true
		case "bytes":
			if seenBytes {
				return runPhysicalBlobRef{}, fmt.Errorf("%w: duplicate run physical blob bytes", common.ErrConflict)
			}
			num, ok := valTok.(json.Number)
			if !ok {
				return runPhysicalBlobRef{}, fmt.Errorf("%w: invalid run physical blob byte count", common.ErrConflict)
			}
			rawNum := num.String()
			if rawNum == "" || strings.ContainsAny(rawNum, "-+.eE") {
				return runPhysicalBlobRef{}, fmt.Errorf("%w: invalid run physical blob byte count", common.ErrConflict)
			}
			parsed, err := strconv.Atoi(rawNum)
			if err != nil || parsed <= 0 {
				return runPhysicalBlobRef{}, fmt.Errorf("%w: invalid run physical blob byte count", common.ErrConflict)
			}
			ref.Bytes = parsed
			seenBytes = true
		default:
			return runPhysicalBlobRef{}, fmt.Errorf("%w: unexpected run physical blob field %q", common.ErrConflict, key)
		}
	}
	endTok, err := dec.Token()
	if err != nil {
		return runPhysicalBlobRef{}, fmt.Errorf("%w: invalid run physical blob reference", common.ErrConflict)
	}
	if delim, ok := endTok.(json.Delim); !ok || delim != '}' {
		return runPhysicalBlobRef{}, fmt.Errorf("%w: invalid run physical blob reference", common.ErrConflict)
	}
	if _, err := dec.Token(); err != io.EOF {
		return runPhysicalBlobRef{}, fmt.Errorf("%w: trailing data in run physical blob reference", common.ErrConflict)
	}
	if !seenBlob || !seenBytes || !isLowerHex64(ref.Digest) || ref.Bytes <= 0 {
		return runPhysicalBlobRef{}, fmt.Errorf("%w: incomplete run physical blob reference", common.ErrConflict)
	}
	return ref, nil
}

func decodeStrictRunPhysicalBlobRef(objBytes []byte) (runPhysicalBlobRef, error) {
	return decodeStrictRunPhysicalBlobRefWithKey(objBytes, runPhysicalBlobKey)
}

func decodeStrictRunPhysicalBlobChunkRef(objBytes []byte) (runPhysicalBlobRef, error) {
	return decodeStrictRunPhysicalBlobRefWithKey(objBytes, runPhysicalBlobChunkKey)
}

func readVerifiedRunPhysicalBlobBytes(blobsDir string, dirVerified *bool, ref runPhysicalBlobRef) ([]byte, error) {
	if !*dirVerified {
		if err := verifyRunPhysicalBlobsDirExisting(blobsDir); err != nil {
			return nil, err
		}
		*dirVerified = true
	}
	blobPath := filepath.Join(blobsDir, ref.Digest+".blob")
	info, err := os.Lstat(blobPath)
	if err != nil {
		return nil, fmt.Errorf("%w: missing run physical blob %s: %v", common.ErrConflict, ref.Digest, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() != int64(ref.Bytes) {
		return nil, fmt.Errorf("%w: invalid run physical blob %s", common.ErrConflict, ref.Digest)
	}
	raw, err := os.ReadFile(blobPath)
	if err != nil {
		return nil, fmt.Errorf("%w: read run physical blob %s: %v", common.ErrConflict, ref.Digest, err)
	}
	if len(raw) != ref.Bytes {
		return nil, fmt.Errorf("%w: truncated run physical blob %s", common.ErrConflict, ref.Digest)
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != ref.Digest {
		return nil, fmt.Errorf("%w: checksum mismatch for run physical blob %s", common.ErrConflict, ref.Digest)
	}
	return raw, nil
}

func verifyRunPhysicalBlobValue(ref runPhysicalBlobRef, raw []byte) error {
	if len(raw) < 2 || isJSONWhitespace(raw[0]) || isJSONWhitespace(raw[len(raw)-1]) {
		return fmt.Errorf("%w: run physical blob %s is not a canonical json value", common.ErrConflict, ref.Digest)
	}
	switch raw[0] {
	case '"':
	case '{':
		if isUnquotedBlobRefObjectStart(raw, 0) || isUnquotedBlobChunkObjectStart(raw, 0) {
			return fmt.Errorf("%w: run physical blob %s cannot contain nested blob marker", common.ErrConflict, ref.Digest)
		}
	case '[':
	default:
		return fmt.Errorf("%w: run physical blob %s has disallowed json value type", common.ErrConflict, ref.Digest)
	}
	end, ok := scanJSONValueEnd(raw, 0)
	if !ok || end != len(raw) || !json.Valid(raw) {
		return fmt.Errorf("%w: run physical blob %s is not one valid json value", common.ErrConflict, ref.Digest)
	}
	return nil
}

func verifyRunPhysicalBlobChunkValue(ref runPhysicalBlobRef, raw []byte) error {
	if len(raw) == 0 || isJSONWhitespace(raw[0]) || isJSONWhitespace(raw[len(raw)-1]) || raw[0] == ',' || raw[len(raw)-1] == ',' {
		return fmt.Errorf("%w: run physical blob chunk %s has invalid framing", common.ErrConflict, ref.Digest)
	}
	wrapped := make([]byte, len(raw)+2)
	wrapped[0] = '['
	copy(wrapped[1:], raw)
	wrapped[len(wrapped)-1] = ']'
	if !json.Valid(wrapped) {
		return fmt.Errorf("%w: run physical blob chunk %s is not valid json elements", common.ErrConflict, ref.Digest)
	}
	return nil
}

const maxRunPhysicalBlobExpandDepth = 16

type runPhysicalBlobExpandFrame struct {
	data      []byte
	digest    string
	pos       int
	emitStart int
	emitEnd   int
}

type runPhysicalBlobExpandReader struct {
	blobsDir    string
	dirVerified bool
	stack       []runPhysicalBlobExpandFrame
	err         error
}

func newRunPhysicalBlobExpandReader(runFilePath string, compactData []byte) io.Reader {
	blobsDir := filepath.Clean(filepath.Join(filepath.Dir(runFilePath), runPhysicalBlobsDirName))
	return &runPhysicalBlobExpandReader{
		blobsDir: blobsDir,
		stack: []runPhysicalBlobExpandFrame{{
			data: compactData,
		}},
	}
}

func (r *runPhysicalBlobExpandReader) hasActiveDigest(digest string) bool {
	if digest == "" {
		return false
	}
	for _, f := range r.stack {
		if f.digest == digest {
			return true
		}
	}
	return false
}

func (r *runPhysicalBlobExpandReader) Read(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	if len(p) == 0 {
		return 0, nil
	}
	total := 0
	for len(p) > 0 {
		if len(r.stack) == 0 {
			if total > 0 {
				return total, nil
			}
			return 0, io.EOF
		}
		f := &r.stack[len(r.stack)-1]
		if f.emitStart < f.emitEnd {
			n := copy(p, f.data[f.emitStart:f.emitEnd])
			f.emitStart += n
			p = p[n:]
			total += n
			continue
		}
		if f.pos >= len(f.data) {
			r.stack[len(r.stack)-1] = runPhysicalBlobExpandFrame{}
			r.stack = r.stack[:len(r.stack)-1]
			continue
		}
		rel := bytes.IndexAny(f.data[f.pos:], `"{`)
		if rel < 0 {
			f.emitStart, f.emitEnd = f.pos, len(f.data)
			f.pos = len(f.data)
			continue
		}
		pos := f.pos + rel
		if f.data[pos] == '"' {
			end, ok := scanJSONStringEnd(f.data, pos)
			if !ok {
				r.err = fmt.Errorf("%w: unterminated json string in run file", common.ErrConflict)
				if total > 0 {
					return total, nil
				}
				return 0, r.err
			}
			f.emitStart, f.emitEnd = f.pos, end
			f.pos = end
			continue
		}
		if isUnquotedBlobRefObjectStart(f.data, pos) {
			if pos > f.pos {
				f.emitStart, f.emitEnd = f.pos, pos
				f.pos = pos
				continue
			}
			objEnd, ok := scanJSONObjectEnd(f.data, pos)
			if !ok {
				r.err = fmt.Errorf("%w: unterminated run physical blob reference", common.ErrConflict)
				if total > 0 {
					return total, nil
				}
				return 0, r.err
			}
			ref, err := decodeStrictRunPhysicalBlobRef(f.data[pos:objEnd])
			if err != nil {
				r.err = err
				if total > 0 {
					return total, nil
				}
				return 0, r.err
			}
			if len(r.stack) >= maxRunPhysicalBlobExpandDepth || r.hasActiveDigest(ref.Digest) {
				r.err = fmt.Errorf("%w: run physical blob %s exceeds expansion depth or cycles", common.ErrConflict, ref.Digest)
				if total > 0 {
					return total, nil
				}
				return 0, r.err
			}
			raw, err := readVerifiedRunPhysicalBlobBytes(r.blobsDir, &r.dirVerified, ref)
			if err == nil {
				err = verifyRunPhysicalBlobValue(ref, raw)
			}
			if err != nil {
				r.err = err
				if total > 0 {
					return total, nil
				}
				return 0, r.err
			}
			f.pos = objEnd
			r.stack = append(r.stack, runPhysicalBlobExpandFrame{data: raw, digest: ref.Digest})
			continue
		}
		if isUnquotedBlobChunkObjectStart(f.data, pos) {
			if pos > f.pos {
				f.emitStart, f.emitEnd = f.pos, pos
				f.pos = pos
				continue
			}
			objEnd, ok := scanJSONObjectEnd(f.data, pos)
			if !ok {
				r.err = fmt.Errorf("%w: unterminated run physical blob chunk reference", common.ErrConflict)
				if total > 0 {
					return total, nil
				}
				return 0, r.err
			}
			if !isArrayElementPosition(f.data, pos, objEnd) {
				r.err = fmt.Errorf("%w: run physical blob chunk reference outside array element position", common.ErrConflict)
				if total > 0 {
					return total, nil
				}
				return 0, r.err
			}
			ref, err := decodeStrictRunPhysicalBlobChunkRef(f.data[pos:objEnd])
			if err != nil {
				r.err = err
				if total > 0 {
					return total, nil
				}
				return 0, r.err
			}
			if len(r.stack) >= maxRunPhysicalBlobExpandDepth || r.hasActiveDigest(ref.Digest) {
				r.err = fmt.Errorf("%w: run physical blob chunk %s exceeds expansion depth or cycles", common.ErrConflict, ref.Digest)
				if total > 0 {
					return total, nil
				}
				return 0, r.err
			}
			raw, err := readVerifiedRunPhysicalBlobBytes(r.blobsDir, &r.dirVerified, ref)
			if err == nil {
				err = verifyRunPhysicalBlobChunkValue(ref, raw)
			}
			if err != nil {
				r.err = err
				if total > 0 {
					return total, nil
				}
				return 0, r.err
			}
			f.pos = objEnd
			r.stack = append(r.stack, runPhysicalBlobExpandFrame{data: raw, digest: ref.Digest})
			continue
		}
		f.emitStart, f.emitEnd = f.pos, pos+1
		f.pos = pos + 1
	}
	return total, nil
}

func isArrayElementPosition(data []byte, start, end int) bool {
	j := start - 1
	for j >= 0 && isJSONWhitespace(data[j]) {
		j--
	}
	if j < 0 || (data[j] != '[' && data[j] != ',') {
		return false
	}
	k := end
	for k < len(data) && isJSONWhitespace(data[k]) {
		k++
	}
	return k < len(data) && (data[k] == ']' || data[k] == ',')
}

func expandRunPhysicalBlobs(runFilePath string, data []byte) ([]byte, error) {
	if !bytes.Contains(data, runPhysicalBlobMarker) && !bytes.Contains(data, runPhysicalBlobChunkMarker) {
		return data, nil
	}
	return io.ReadAll(newRunPhysicalBlobExpandReader(runFilePath, data))
}

func streamCanonicalRuntimeStateHash(r io.Reader) (string, error) {
	h := sha256.New()
	quoted, escaped := false, false
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			start := 0
			for i, c := range chunk {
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
					if i > start {
						_, _ = h.Write(chunk[start:i])
					}
					start = i + 1
				}
			}
			if len(chunk) > start {
				_, _ = h.Write(chunk[start:])
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return "runtime-state-" + hex.EncodeToString(h.Sum(nil)), nil
}

func readRunPhysicalFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return expandRunPhysicalBlobs(path, data)
}
