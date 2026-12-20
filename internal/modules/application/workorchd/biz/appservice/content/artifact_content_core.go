package content

import (
	"strings"

	magicevent "github.com/muidea/magicCommon/event"
	"github.com/muidea/workorch/internal/pkg/common"
)

// source: content.go

// Package content contains content reference parsing, lookup, path safety, and
// the typed owner-backed readers used by appservice content reads.

// source: content_reader.go

type Reader struct {
	eventHub magicevent.Hub
}

func NewReader(eventHub magicevent.Hub) *Reader {
	return &Reader{eventHub: eventHub}
}

// source: artifact_types.go

type ArtifactContent struct {
	URI           string
	FileName      string
	ContentType   string
	Content       []byte
	ContentSHA256 string
}

type ArtifactRef struct {
	URI          string
	WorkspaceID  common.WorkspaceID
	RunID        common.RunID
	RelativePath string
}

// source: artifact_ref.go

func ParseArtifactURI(artifactURI string) (ArtifactRef, error) {
	artifactURI = strings.TrimSpace(artifactURI)
	const prefix = "workorch://workspaces/"
	if artifactURI == "" || !strings.HasPrefix(artifactURI, prefix) {
		return ArtifactRef{}, common.ErrInvalidArgument
	}
	rest := strings.TrimPrefix(artifactURI, prefix)
	parts := strings.Split(rest, "/")
	if len(parts) < 4 || !safeContentRefPart(parts[0]) || parts[1] != "artifacts" || !safeContentRefPart(parts[2]) {
		return ArtifactRef{}, common.ErrInvalidArgument
	}
	relativePath := strings.Join(parts[3:], "/")
	if strings.TrimSpace(relativePath) == "" {
		return ArtifactRef{}, common.ErrInvalidArgument
	}
	for _, part := range parts[3:] {
		if !safeContentRefPart(part) {
			return ArtifactRef{}, common.ErrInvalidArgument
		}
	}
	return ArtifactRef{
		URI:          artifactURI,
		WorkspaceID:  common.WorkspaceID(parts[0]),
		RunID:        common.RunID(parts[2]),
		RelativePath: relativePath,
	}, nil
}
