package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
)

func TestResponsesWireCacheAuditObservesActualAdapterAndFrozenInput(t *testing.T) {
	r, original := frozenProviderFixture(t)
	raw, ref, err := freezeRuntimeProviderInput(r, original)
	if err != nil {
		t.Fatal(err)
	}
	r.FrozenInput, r.FrozenInputRef = raw, ref
	r.SemanticContext.WorkContext.Content.Snapshots[0].Content = "unrelated mutable state"
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			request, err := runtimeProviderRequestForSubmission(r)
			if err != nil {
				t.Fatal(err)
			}
			var wire responsesRequest
			calls := 0
			client := &http.Client{Transport: lifecycleRoundTripper(func(req *http.Request) (*http.Response, error) {
				calls++
				if err := json.NewDecoder(req.Body).Decode(&wire); err != nil {
					return nil, err
				}
				if !samePromptSchemaJSON(wire.Input, request.FrozenSectionMessages) || wire.Stream != stream || wire.Text == nil || wire.Text.Format == nil {
					return nil, fmt.Errorf("outgoing frozen messages/schema lost")
				}
				output := `{"status":"completed","output_text":"{}","usage":{"input_tokens":100,"output_tokens":1,"total_tokens":101}}`
				if stream {
					output = "data: {\"type\":\"response.completed\",\"response\":" + output + "}\n\n"
				}
				media := "application/json"
				if stream {
					media = "text/event-stream"
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(output)), Header: http.Header{"Content-Type": []string{media}}}, nil
			})}
			config := testAIProxyProviderConfig("https://fixture.invalid/v1")
			config.Model = request.Model
			config.ContextProfile.MaxRequestBytes = r.SemanticContext.ProviderCeiling.MaxBytes // match the frozen model ceiling, not the unrelated small transport fixture
			config.Capabilities.JSONSchemaResponse = true
			provider := NewHTTPProviderWithClient(config, client)
			var result models.ProviderCompletionResult
			if stream {
				result, err = provider.StreamComplete(context.Background(), request, nil)
			} else {
				result, err = provider.Complete(context.Background(), request)
			}
			if err != nil {
				t.Fatal(err)
			}
			observation := providerContextBudgetAudit(request.ContextBudget).CacheObservation
			if calls != 1 || observation.WireSchemaHash == "" || observation.WireCachePrefixHash == "" || observation.WireCacheMode != "implicit_prefix" || observation.WireCacheBreakpoints != 0 || len(observation.WireCachePrefixes) < 2 {
				t.Fatalf("actual wire audit absent: %+v", observation)
			}
			if observation.WireCachePrefixes[len(observation.WireCachePrefixes)-1].Hash != observation.WireCachePrefixHash {
				t.Fatal("transport audit lost exact per-prefix inventory")
			}
			payload := observation.Payload()
			if prefix, _ := payload.String("wireCachePrefixHash"); prefix != observation.WireCachePrefixHash {
				t.Fatal("owner projection lost wire fingerprint")
			}
			if effective, _ := payload.String("effectiveHints"); effective != "unknown" || result.Usage == nil || result.Usage.CacheReadTokensKnown {
				t.Fatal("wire hints became remote cache proof")
			}
		})
	}
}

func TestResponsesWireCacheFingerprintSeparatesSchemaFromMessagePrefix(t *testing.T) {
	makeWire := func() responsesRequest {
		r := sectionCacheRequest("ws-a", "current")
		r.PromptContext.Sections[3].ID = "C3.semantic-authority"
		r.PromptContext.Sections[3].Content = `{"exact":"current authority"}`
		r.PromptContext.Sections = append(r.PromptContext.Sections, models.PromptSection{ID: "C4.tail", Role: "user", Content: "attempt zero"})
		return responsesRequest{Model: "model", Input: responsesWireInputForRequest(&r), PromptCacheKey: responsesPromptCacheKey(r), Reasoning: &responsesReasoning{Effort: "high"}, Text: &responsesTextConfig{Format: &responsesTextFormat{Type: "json_schema", Name: "exact", Strict: true, Schema: map[string]any{"const": "original"}}}}
	}
	observe := func(w responsesRequest) *models.ProviderContextBudget {
		b := &models.ProviderContextBudget{}
		observeResponsesCacheWire(b, w)
		return b
	}
	base := observe(makeWire())
	for _, field := range []string{"tail", "stream", "output", "schema", "model", "reasoning", "authority", "scope"} {
		w := makeWire()
		switch field {
		case "tail", "authority":
			var messages []responsesInputMessage
			_ = json.Unmarshal(w.Input, &messages)
			index := 4
			if field == "authority" {
				index = 3
			}
			messages[index].Content[0].Text += "changed"
			w.Input, _ = json.Marshal(messages)
		case "stream":
			w.Stream = true
		case "output":
			w.MaxOutputTokens = 123
		case "schema":
			w.Text.Format.Schema = map[string]any{"const": "different"}
		case "model":
			w.Model = "different"
		case "reasoning":
			w.Reasoning.Effort = "low"
		case "scope":
			w.PromptCacheKey = "different-workspace"
		}
		got := observe(w)
		wantSame := field == "tail" || field == "stream" || field == "output"
		if (base.WireCachePrefixHash == got.WireCachePrefixHash) != wantSame {
			t.Fatalf("wrong prefix identity for %s", field)
		}
		if (base.WireSchemaHash == got.WireSchemaHash) != (field != "schema") {
			t.Fatalf("schema evidence mixed for %s", field)
		}
	}
	// Pre-deploy legacy multi-block M[3] still yields complete wire prefix observations.
	w := makeWire()
	var legacyMessages []responsesInputMessage
	_ = json.Unmarshal(w.Input, &legacyMessages)
	fullC3 := legacyMessages[3].Content[0].Text
	legacyMessages[3].Type = ""
	legacyMessages[3].Content = []responsesInputContent{
		{Type: "input_text", Text: fullC3[:20]},
		{Type: "input_text", Text: fullC3[20:]},
	}
	w.Input, _ = json.Marshal(legacyMessages)
	legacyGot := observe(w)
	if legacyGot.WireCacheMode != "implicit_prefix" || legacyGot.WireCacheBreakpoints != 0 || len(legacyGot.WireCachePrefixes) != 2 || legacyGot.WireCachePrefixHash == "" {
		t.Fatalf("legacy multi-block wire observation lost: %+v", legacyGot)
	}
	w.PromptCacheKey = ""
	observeResponsesCacheWire(legacyGot, w)
	if legacyGot.WireSchemaHash != "" || legacyGot.WireCacheMode != "" || len(legacyGot.WireCachePrefixes) != 0 {
		t.Fatal("stale audit retained for unrequested cache")
	}
	for _, sharedID := range []string{"C3.semantic-shared-files", "C3.runtime-shared-context"} {
		authID := "C3.semantic-authority"
		if sharedID == "C3.runtime-shared-context" {
			authID = "C3.runtime-authority"
		}
		split := sectionCacheRequest("ws-split", "current")
		split.PromptContext.Sections = []models.PromptSection{
			split.PromptContext.Sections[0],
			split.PromptContext.Sections[1],
			split.PromptContext.Sections[2],
			{ID: sharedID, Role: "user", DisplayOrder: 3, Content: `{"workspaceId":"ws-split"}`},
			{ID: authID, Role: "user", DisplayOrder: 4, Content: `{"exact":"volatile authority"}`},
			{ID: "C4.tail", Role: "user", DisplayOrder: 5, Content: "attempt zero"},
		}
		obs := observe(responsesRequest{Model: "model", Input: responsesWireInputForRequest(&split), PromptCacheKey: responsesPromptCacheKey(split)})
		if len(obs.WireCachePrefixes) < 3 || obs.WireCachePrefixes[1].MessageIndex != 3 || obs.WireCachePrefixes[1].BlockIndex != 0 || obs.WireCachePrefixes[2].MessageIndex != 4 {
			t.Fatalf("%s did not record MessageIndex=3 prefix ahead of MessageIndex=4: %+v", sharedID, obs.WireCachePrefixes)
		}
	}
}
