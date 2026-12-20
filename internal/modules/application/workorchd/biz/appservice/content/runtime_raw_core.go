package content

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/muidea/workorch/internal/modules/application/workorchd/biz/appservice/ownerreadports"
	orchestratorevents "github.com/muidea/workorch/internal/modules/kernel/orchestrator/pkg/events"
	"github.com/muidea/workorch/internal/pkg/common"
	runtimecontract "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// source: runtime_raw_files.go

func AllowedRuntimeRawContentFile(collection string, fileName string) bool {
	collection = strings.TrimSpace(collection)
	switch strings.TrimSpace(fileName) {
	case "dod-assessment.json", "summary-detail.json":
		return collection == "results"
	case "stdout.bin", "stderr.bin":
		return collection == "validation-output"
	default:
		return false
	}
}

func RuntimeRawContentType(fileName string) string {
	switch strings.TrimSpace(fileName) {
	case "dod-assessment.json", "summary-detail.json":
		return "application/json; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

// source: runtime_raw_types.go

const MaxRuntimePayloadBytes = 1 << 20

type RuntimeRawContent struct {
	Ref            string
	FileName       string
	ContentType    string
	Content        []byte
	ContentSHA256  string
	OutputIdentity *runtimecontract.RuntimeValidationOutputIdentity
}

func newRuntimeRawContent(ref RuntimeRawRef, body []byte) (RuntimeRawContent, error) {
	if len(body) == 0 || len(body) > MaxRuntimePayloadBytes {
		return RuntimeRawContent{}, fmt.Errorf("%w: runtime payload must contain between 1 and %d bytes", common.ErrConflict, MaxRuntimePayloadBytes)
	}
	content := append([]byte(nil), body...)
	hash := sha256.Sum256(content)
	return RuntimeRawContent{
		Ref: ref.Ref, FileName: ref.FileName, ContentType: RuntimeRawContentType(ref.FileName),
		Content: content, ContentSHA256: hex.EncodeToString(hash[:]),
	}, nil
}

type RuntimeRawRef struct {
	Ref         string
	WorkspaceID common.WorkspaceID
	RunID       common.RunID
	Collection  string
	ItemID      string
	FileName    string
}

// source: runtime_raw_ref.go

func ParseRuntimeRawRef(ref string) (RuntimeRawRef, error) {
	ref = strings.TrimSpace(ref)
	const prefix = "workorch://workspaces/"
	if ref == "" || !strings.HasPrefix(ref, prefix) {
		return RuntimeRawRef{}, common.ErrInvalidArgument
	}
	rest := strings.TrimPrefix(ref, prefix)
	parts := strings.Split(rest, "/")
	if len(parts) < 6 || !safeContentRefPart(parts[0]) || parts[1] != "runs" || !safeContentRefPart(parts[2]) || !safeContentRefPart(parts[3]) {
		return RuntimeRawRef{}, common.ErrInvalidArgument
	}
	collection := parts[3]
	fileName := parts[len(parts)-1]
	if !AllowedRuntimeRawContentFile(collection, fileName) {
		return RuntimeRawRef{}, common.ErrInvalidArgument
	}
	itemParts := parts[4 : len(parts)-1]
	// Runtime detail links carry the owner identity as one canonical base64url
	// token.  The application must not reinterpret an owner ID as a private
	// repository path, even when that ID itself contains slashes.
	if len(itemParts) != 1 || !safeContentRefPart(itemParts[0]) {
		return RuntimeRawRef{}, common.ErrInvalidArgument
	}
	itemID, err := decodeRuntimeRawItemID(itemParts[0])
	if collection == "validation-output" {
		itemID, err = decodeRuntimeValidationOutputSelector(itemParts[0])
	}
	if err != nil {
		return RuntimeRawRef{}, err
	}
	return RuntimeRawRef{
		Ref:         ref,
		WorkspaceID: common.WorkspaceID(parts[0]),
		RunID:       common.RunID(parts[2]),
		Collection:  collection,
		ItemID:      itemID,
		FileName:    fileName,
	}, nil
}

func decodeRuntimeRawItemID(token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 2048 || strings.Contains(token, "=") {
		return "", common.ErrInvalidArgument
	}
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(decoded) == 0 || len(decoded) > 1024 || !utf8.Valid(decoded) ||
		base64.RawURLEncoding.EncodeToString(decoded) != token {
		return "", common.ErrInvalidArgument
	}
	itemID := string(decoded)
	if strings.TrimSpace(itemID) != itemID || itemID == "" || strings.IndexFunc(itemID, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return "", common.ErrInvalidArgument
	}
	return itemID, nil
}

func safeContentRefPart(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && value != "." && value != ".." && !strings.Contains(value, "/") && !strings.Contains(value, "\\")
}

// source: runtime_validation_output_reader.go

func decodeRuntimeValidationOutputSelector(token string) (string, error) {
	if len(token) > 11000 {
		return "", common.ErrInvalidArgument
	}
	body, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(body) == 0 || len(body) > 8192 || !utf8.Valid(body) || base64.RawURLEncoding.EncodeToString(body) != token {
		return "", common.ErrInvalidArgument
	}
	return string(body), nil
}

func (r *Reader) readRuntimeValidationOutput(ctx context.Context, parsed RuntimeRawRef) (RuntimeRawContent, error) {
	var command orchestratorevents.QueryRuntimeValidationOutputCommand
	decoder := json.NewDecoder(strings.NewReader(parsed.ItemID))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&command) != nil || decoder.Decode(new(any)) != io.EOF || command.Validate() != nil || command.Offset != 0 ||
		command.WorkspaceID != parsed.WorkspaceID || command.RunID != parsed.RunID || parsed.FileName != command.Stream+".bin" {
		return RuntimeRawContent{}, common.ErrInvalidArgument
	}
	canonical, err := command.ContentRef()
	if err != nil || canonical != parsed.Ref {
		return RuntimeRawContent{}, common.ErrInvalidArgument
	}
	value, err := ownerreadports.ReadRuntimeValidationOutput(ctx, r.eventHub, command)
	if err != nil {
		return RuntimeRawContent{}, err
	}
	identity := value.Identity.Clone()
	savedSHA256 := value.SavedSHA256
	raw := append([]byte(nil), value.Raw...)
	for int64(len(raw)) < identity.SavedBytes {
		command.Offset = int64(len(raw))
		next, err := ownerreadports.ReadRuntimeValidationOutput(ctx, r.eventHub, command)
		if err != nil {
			return RuntimeRawContent{}, err
		}
		if !reflect.DeepEqual(next.Identity, identity) || next.SavedSHA256 != savedSHA256 {
			return RuntimeRawContent{}, common.ErrConflict
		}
		raw = append(raw, next.Raw...)
	}
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != savedSHA256 {
		return RuntimeRawContent{}, common.ErrConflict
	}
	return RuntimeRawContent{
		Ref: parsed.Ref, FileName: parsed.FileName, ContentType: "application/octet-stream",
		Content: raw, ContentSHA256: savedSHA256, OutputIdentity: &identity,
	}, nil
}
