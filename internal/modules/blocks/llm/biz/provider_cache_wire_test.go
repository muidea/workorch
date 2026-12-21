package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	models "github.com/muidea/workorch/internal/modules/blocks/llm/pkg/models"
)

func sameJSONBytes(actual, expected []byte) bool {
	decode := func(raw []byte) (any, error) {
		var value any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&value); err != nil {
			return nil, err
		}
		if err := d.Decode(new(any)); err != io.EOF {
			return nil, fmt.Errorf("trailing JSON")
		}
		return value, nil
	}
	a, err := decode(actual)
	if err != nil {
		return false
	}
	b, err := decode(expected)
	return err == nil && reflect.DeepEqual(a, b)
}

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
				var frozenMsgs []responsesInputMessage
				if err := json.Unmarshal(request.FrozenSectionMessages, &frozenMsgs); err != nil {
					return nil, err
				}
				wantInstr, wantMsgs := splitResponsesSectionMessages(frozenMsgs)
				wantIn, _ := json.Marshal(wantMsgs)
				if wire.Instructions != wantInstr || !sameJSONBytes(wire.Input, wantIn) || wire.Stream != stream || wire.Text == nil || wire.Text.Format == nil {
					return nil, fmt.Errorf("outgoing frozen instructions/messages/schema lost")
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
		instr, in := responsesWirePayloadForRequest(&r)
		return responsesRequest{Model: "model", Instructions: instr, Input: in, PromptCacheKey: responsesPromptCacheKey(r), Reasoning: &responsesReasoning{Effort: "high"}, Text: &responsesTextConfig{Format: &responsesTextFormat{Type: "json_schema", Name: "exact", Strict: true, Schema: map[string]any{"const": "original"}}}}
	}
	observe := func(w responsesRequest) *models.ProviderContextBudget {
		b := &models.ProviderContextBudget{}
		observeResponsesCacheWire(b, w)
		return b
	}
	base := observe(makeWire())
	for _, field := range []string{"tail", "stream", "output", "schema", "model", "reasoning", "instructions", "authority", "scope"} {
		w := makeWire()
		switch field {
		case "tail", "authority":
			var messages []responsesInputMessage
			_ = json.Unmarshal(w.Input, &messages)
			index := 3
			if field == "authority" {
				index = 2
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
		case "instructions":
			w.Instructions += "changed"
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
	// Pre-deploy legacy multi-block authority still yields complete wire prefix observations.
	w := makeWire()
	var legacyMessages []responsesInputMessage
	_ = json.Unmarshal(w.Input, &legacyMessages)
	fullC3 := legacyMessages[2].Content[0].Text
	legacyMessages[2].Type = ""
	legacyMessages[2].Content = []responsesInputContent{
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
	for _, authID := range []string{"C3.semantic-authority", "C3.runtime-authority"} {
		sharedID := runtimeSharedFilesSectionID
		split := sectionCacheRequest("ws-split", "current")
		split.PromptContext.Sections = []models.PromptSection{
			split.PromptContext.Sections[0],
			split.PromptContext.Sections[1],
			split.PromptContext.Sections[2],
			{ID: sharedID, Role: "user", DisplayOrder: 3, Content: `{"workspaceId":"ws-split"}`},
			{ID: authID, Role: "user", DisplayOrder: 4, Content: `{"exact":"volatile authority"}`},
			{ID: "C4.tail", Role: "user", DisplayOrder: 5, Content: "attempt zero"},
		}
		splitInstr, splitIn := responsesWirePayloadForRequest(&split)
		obs := observe(responsesRequest{Model: "model", Instructions: splitInstr, Input: splitIn, PromptCacheKey: responsesPromptCacheKey(split)})
		if len(obs.WireCachePrefixes) < 3 || obs.WireCachePrefixes[1].MessageIndex != 2 || obs.WireCachePrefixes[1].BlockIndex != 0 || obs.WireCachePrefixes[2].MessageIndex != 3 {
			t.Fatalf("%s did not record MessageIndex=2 prefix ahead of MessageIndex=3: %+v", sharedID, obs.WireCachePrefixes)
		}
		// When C1 and C2 use system role (Runtime layout), all three hoist into Instructions (-1),
		// leaving C3_shared at MessageIndex=0 and C3_authority at MessageIndex=1.
		split.PromptContext.Sections[1].Role = "system"
		split.PromptContext.Sections[2].Role = "system"
		runtimeInstr, runtimeIn := responsesWirePayloadForRequest(&split)
		runtimeObs := observe(responsesRequest{Model: "model", Instructions: runtimeInstr, Input: runtimeIn, PromptCacheKey: responsesPromptCacheKey(split)})
		if len(runtimeObs.WireCachePrefixes) < 3 ||
			runtimeObs.WireCachePrefixes[0].MessageIndex != -1 ||
			runtimeObs.WireCachePrefixes[1].MessageIndex != 0 || runtimeObs.WireCachePrefixes[1].BlockIndex != 0 ||
			runtimeObs.WireCachePrefixes[2].MessageIndex != 1 {
			t.Fatalf("%s runtime instructions layout unexpected prefixes: %+v", sharedID, runtimeObs.WireCachePrefixes)
		}
	}
}
