package integration_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	rc "github.com/muidea/workorch/internal/pkg/workorchruntimecontract"
)

// The synthetic provider consumes the same frozen-request aliases as a model.
// Resolve only the declared local corpus, then retain the existing complete
// content/intent assertions. An empty aliased body is not a missing owner body.
func fixtureFrozenWorkSource(input fixtureResponsesInput, context, outputContract json.RawMessage) (*rc.RuntimeCandidateWorkContent, int, error) {
	var tail struct {
		Attempt *int                            `json:"candidateAttempt"`
		Source  *rc.RuntimeCandidateWorkContent `json:"implementationWorkContent"`
		Rule    string                          `json:"referenceRule"`
		Refs    []struct {
			Snapshot int    `json:"snapshot"`
			Source   string `json:"source"`
		} `json:"workFileRefs"`
	}
	count := 0
	for _, line := range strings.Split(string(input), "\n") {
		var value json.RawMessage = []byte(line)
		var candidate struct {
			Attempt *int `json:"candidateAttempt"`
		}
		if json.Unmarshal(value, &candidate) == nil && candidate.Attempt != nil {
			if err := json.Unmarshal(value, &tail); err != nil {
				return nil, -1, err
			}
			count++
		}
	}
	if count != 1 || tail.Source == nil {
		return nil, -1, fmt.Errorf("fixture requires one exact execution tail")
	}
	var authority struct {
		SharedFiles []rc.RuntimeValidationInputReviewFile `json:"sharedFiles"`
	}
	if err := json.Unmarshal(context, &authority); err != nil {
		return nil, -1, err
	}
	if len(tail.Refs) > 0 && tail.Rule == "" {
		return nil, -1, fmt.Errorf("fixture reference rule missing")
	}
	sources := map[string]rc.RuntimeValidationInputReviewFile{}
	for i, f := range authority.SharedFiles {
		sources[fmt.Sprintf("C3.runtime-shared-files.sharedFiles[%d].content", i)] = f
	}
	_ = outputContract
	seen := map[int]bool{}
	for _, ref := range tail.Refs {
		if ref.Snapshot < 0 || ref.Snapshot >= len(tail.Source.Snapshots) || seen[ref.Snapshot] {
			return nil, -1, fmt.Errorf("fixture reference duplicate or outside request")
		}
		seen[ref.Snapshot] = true
		f, found := sources[ref.Source]
		if !found {
			return nil, -1, fmt.Errorf("fixture corpus missing: %s", ref.Source)
		}
		s := &tail.Source.Snapshots[ref.Snapshot]
		if s.Content != "" || f.Content == "" || s.TargetRef != f.TargetRef || s.ContentHash != f.ContentHash || rc.RuntimeValidationInputContentHash(f.Content) != f.ContentHash {
			return nil, -1, fmt.Errorf("fixture alias changed exact bytes/identity")
		}
		s.Content = f.Content
	}
	return tail.Source, *tail.Attempt, nil
}

func TestFixtureFrozenWorkSourceCurrentReferences(t *testing.T) {
	f := rc.RuntimeValidationInputReviewFile{TargetRef: "exact-target", Content: "完整原文\r\n"}
	f.ContentHash = rc.RuntimeValidationInputContentHash(f.Content)
	source := "C3.runtime-shared-files.sharedFiles[0].content"
	context, _ := json.Marshal(map[string]any{"sharedFiles": []any{f}})
	output, _ := json.Marshal(map[string]any{"operationContracts": []any{}})
	for _, invalid := range []string{"", "unknown-source", "wrong-hash", "duplicate"} {
		t.Run(invalid, func(t *testing.T) {
			hash := f.ContentHash
			path := source
			if invalid == "wrong-hash" {
				hash = "wrong"
			}
			if invalid == "unknown-source" {
				path = "outside.request"
			}
			refs := []any{map[string]any{"snapshot": 0, "source": path}}
			if invalid == "duplicate" {
				refs = append(refs, refs[0])
			}
			tail, _ := json.Marshal(map[string]any{"candidateAttempt": 0, "implementationWorkContent": map[string]any{"snapshots": []any{map[string]any{"TargetRef": f.TargetRef, "ContentHash": hash, "Content": ""}}}, "referenceRule": "closed same-request source", "workFileRefs": refs})
			got, attempt, err := fixtureFrozenWorkSource(fixtureResponsesInput(tail), context, output)
			if invalid != "" {
				if err == nil {
					t.Fatal("broken source accepted")
				}
				return
			}
			if err != nil || attempt != 0 || got == nil || len(got.Snapshots) != 1 || got.Snapshots[0].Content != f.Content {
				t.Fatal("exact source did not expand", err)
			}
		})
	}
}
