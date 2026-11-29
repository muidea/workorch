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
	"strconv"
	"strings"
	"sync"

	"github.com/muidea/workorch/internal/pkg/common"
)

const (
	runPhysicalBlobThresholdBytes     = 2048
	runPhysicalBlobKey                = "$workorch_blob"
	runPhysicalBlobsDirName           = "blobs"
	runPhysicalBlobWriteBufPoolMaxCap = 128 << 20
)

var (
	runPhysicalBlobMarker       = []byte(`"` + runPhysicalBlobKey + `"`)
	runPhysicalBlobWriteBufPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}
)

type runPhysicalBlobRef struct {
	Digest string
	Bytes  int
}

type runPhysicalBlobStat struct {
	size            int64
	modTimeUnixNano int64
}

var (
	verifiedWriteBlobsMu sync.RWMutex
	verifiedWriteBlobs   = map[string]runPhysicalBlobStat{}
)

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
		verifiedWriteBlobsMu.Lock()
		verifiedWriteBlobs[blobPath] = runPhysicalBlobStat{size: committedInfo.Size(), modTimeUnixNano: committedInfo.ModTime().UnixNano()}
		verifiedWriteBlobsMu.Unlock()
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
	verifiedWriteBlobsMu.Lock()
	verifiedWriteBlobs[blobPath] = stat
	verifiedWriteBlobsMu.Unlock()
	return nil
}

// externalizeRunPhysicalBlobs replaces large raw JSON string literal values in
// canonicalJSON with content-addressed SHA-256 blob references stored atomically
// under `<dir>/blobs/<sha256>.blob` prior to run.json publication. Object keys
// and sub-threshold literals are never externalized.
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
	blobsDir := filepath.Clean(filepath.Join(filepath.Dir(runFilePath), runPhysicalBlobsDirName))
	dirVerified := false
	writtenThisPass := make(map[string]struct{})
	lastCopied := 0
	replaced := false

	for i := 0; i < len(canonicalJSON); {
		rel := bytes.IndexByte(canonicalJSON[i:], '"')
		if rel < 0 {
			break
		}
		strStart := i + rel
		strEnd, ok := scanJSONStringEnd(canonicalJSON, strStart)
		if !ok {
			return nil, fmt.Errorf("%w: unterminated json string literal", common.ErrInvalidArgument)
		}
		raw := canonicalJSON[strStart:strEnd]
		if len(raw) >= runPhysicalBlobThresholdBytes && !isJSONObjectKey(canonicalJSON, strEnd) {
			if !dirVerified {
				if err := ensureRunPhysicalBlobsDir(blobsDir); err != nil {
					return nil, err
				}
				dirVerified = true
			}
			sum := sha256.Sum256(raw)
			digestHex := hex.EncodeToString(sum[:])
			if _, seen := writtenThisPass[digestHex]; !seen {
				if err := ensureRunPhysicalBlobWritten(blobsDir, digestHex, sum, raw); err != nil {
					return nil, err
				}
				writtenThisPass[digestHex] = struct{}{}
			}
			if !replaced {
				if out.Cap() < len(canonicalJSON) {
					out.Grow(len(canonicalJSON))
				}
				replaced = true
			}
			out.Write(canonicalJSON[lastCopied:strStart])
			out.WriteString(`{"`)
			out.WriteString(runPhysicalBlobKey)
			out.WriteString(`":"`)
			out.WriteString(digestHex)
			out.WriteString(`","bytes":`)
			out.WriteString(strconv.Itoa(len(raw)))
			out.WriteByte('}')
			lastCopied = strEnd
		}
		i = strEnd
	}
	if !replaced {
		return canonicalJSON, nil
	}
	out.Write(canonicalJSON[lastCopied:])
	return out.Bytes(), nil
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

func scanJSONObjectEnd(data []byte, braceStart int) (int, bool) {
	if braceStart < 0 || braceStart >= len(data) || data[braceStart] != '{' {
		return 0, false
	}
	depth := 0
	for i := braceStart; i < len(data); {
		switch data[i] {
		case '"':
			end, ok := scanJSONStringEnd(data, i)
			if !ok {
				return 0, false
			}
			i = end
		case '{':
			depth++
			i++
		case '}':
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

func decodeStrictRunPhysicalBlobRef(objBytes []byte) (runPhysicalBlobRef, error) {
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
		case runPhysicalBlobKey:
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

func loadVerifiedRunPhysicalBlob(blobsDir string, dirVerified *bool, ref runPhysicalBlobRef, loaded map[string][]byte) ([]byte, error) {
	if raw, ok := loaded[ref.Digest]; ok {
		if len(raw) != ref.Bytes {
			return nil, fmt.Errorf("%w: run physical blob %s size mismatch", common.ErrConflict, ref.Digest)
		}
		return raw, nil
	}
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
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return nil, fmt.Errorf("%w: run physical blob %s is not a json string literal", common.ErrConflict, ref.Digest)
	}
	end, ok := scanJSONStringEnd(raw, 0)
	if !ok || end != len(raw) || !json.Valid(raw) {
		return nil, fmt.Errorf("%w: run physical blob %s is not one valid json string literal", common.ErrConflict, ref.Digest)
	}
	loaded[ref.Digest] = raw
	return raw, nil
}

func expandRunPhysicalBlobs(runFilePath string, data []byte) ([]byte, error) {
	if !bytes.Contains(data, runPhysicalBlobMarker) {
		return data, nil
	}
	blobsDir := filepath.Clean(filepath.Join(filepath.Dir(runFilePath), runPhysicalBlobsDirName))
	dirVerified := false
	loaded := make(map[string][]byte)
	lastCopied := 0
	var out bytes.Buffer

	for i := 0; i < len(data); {
		rel := bytes.IndexAny(data[i:], `"{`)
		if rel < 0 {
			break
		}
		pos := i + rel
		if data[pos] == '"' {
			end, ok := scanJSONStringEnd(data, pos)
			if !ok {
				return nil, fmt.Errorf("%w: unterminated json string in run file", common.ErrConflict)
			}
			i = end
			continue
		}
		if isUnquotedBlobRefObjectStart(data, pos) {
			objEnd, ok := scanJSONObjectEnd(data, pos)
			if !ok {
				return nil, fmt.Errorf("%w: unterminated run physical blob reference", common.ErrConflict)
			}
			ref, err := decodeStrictRunPhysicalBlobRef(data[pos:objEnd])
			if err != nil {
				return nil, err
			}
			raw, err := loadVerifiedRunPhysicalBlob(blobsDir, &dirVerified, ref, loaded)
			if err != nil {
				return nil, err
			}
			if out.Len() == 0 {
				out.Grow(len(data))
			}
			out.Write(data[lastCopied:pos])
			out.Write(raw)
			lastCopied = objEnd
			i = objEnd
			continue
		}
		i = pos + 1
	}
	if lastCopied == 0 {
		return data, nil
	}
	out.Write(data[lastCopied:])
	return out.Bytes(), nil
}

func readRunPhysicalFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return expandRunPhysicalBlobs(path, data)
}
