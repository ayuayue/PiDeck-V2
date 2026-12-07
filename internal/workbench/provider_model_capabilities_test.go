//go:build !js && !android && !ios

package workbench

import (
	"reflect"
	"strconv"
	"testing"
)

func BenchmarkCompleteModelCapabilities(b *testing.B) {
	catalog := make([]providerConfig, 16)
	for p := range catalog {
		catalog[p] = providerConfig{ID: "provider-" + strconv.Itoa(p)}
		for m := range 128 {
			catalog[p].Models = append(catalog[p].Models, modelConfig{ID: "model-" + strconv.Itoa(m), ContextWindow: 128000, MaxTokens: 8000, Reasoning: true, Images: true})
		}
	}
	for _, provider := range []string{"provider-0", "proxy"} {
		b.Run(provider, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				got := completeModelCapabilities(provider, modelConfig{ID: "model-127"}, catalog)
				if got.MaxTokens != 8000 || !got.Reasoning {
					b.Fatal("lost catalog capabilities")
				}
			}
		})
	}
}

func TestApplyModelEntryPreservesUnknownAndWritesExplicitFalse(t *testing.T) {
	unknown := map[string]any{"id": "unknown", "extra": true, "input": []any{"text", "image"}}
	applyModelEntry(unknown, modelConfig{ID: "unknown"})
	if unknown["reasoning"] != nil || unknown["input"] == nil {
		t.Fatalf("unknown fields should retain the original catalog entry: %#v", unknown)
	}

	confirmed := map[string]any{"id": "model", "input": []any{"text", "image"}}
	applyModelEntry(confirmed, modelConfig{ID: "model", reasoningSet: true, imagesSet: true})
	if v, ok := confirmed["reasoning"].(bool); !ok || v {
		t.Fatalf("explicit reasoning=false was not persisted: %#v", confirmed)
	}
	input, ok := confirmed["input"].([]any)
	if !ok || len(input) != 1 || input[0] != "text" {
		t.Fatalf("explicit image-input=false was not persisted: %#v", confirmed)
	}
}

func TestApplyModelEntryPreservesKnownTrueCapabilities(t *testing.T) {
	got := modelConfig{ID: "model", Reasoning: true, Images: true}
	completed := completeModelCapabilities("proxy", got, []providerConfig{{ID: "other", Models: []modelConfig{{ID: "model", reasoningSet: true, imagesSet: true}}}})
	if !completed.Reasoning || !completed.Images || !completed.reasoningSet || !completed.imagesSet {
		t.Fatalf("known true capabilities were overwritten: %+v", completed)
	}
}

func TestCompleteModelCapabilitiesNormalizesExplicitValuesBeforeLookup(t *testing.T) {
	for _, catalog := range [][]providerConfig{nil, {{ID: "origin", Models: []modelConfig{{ID: "model", MaxTokens: 64000, maxTokensSet: true}}}}} {
		got := completeModelCapabilities("proxy", modelConfig{ID: "model", ContextWindow: 16000, MaxTokens: 8000, Reasoning: true, Images: true}, catalog)
		if got.MaxTokens != 8000 || !got.maxTokensSet || !got.contextWindowSet || !got.reasoningSet || !got.imagesSet {
			t.Fatalf("explicit values lost or stayed unknown: %+v", got)
		}
	}
}

func TestApplyModelEntryWritesImageUnsupportedWithoutPriorInput(t *testing.T) {
	for _, input := range []any{nil, []any{}, []any{"image"}} {
		entry := map[string]any{"id": "model", "input": input}
		applyModelEntry(entry, modelConfig{ID: "model", imagesSet: true})
		if !reflect.DeepEqual(entry["input"], []any{"text"}) {
			t.Fatalf("explicit image-input=false became unknown: %#v", entry)
		}
	}
}

func TestProviderModelMetadataRejectsMalformedCapabilities(t *testing.T) {
	parsed, err := parseProviderModelList([]byte(`{"data":[{"id":"model","input":[null,42],"maxTokens":8192.5,"contextWindow":1e30}]}`), "openai-completions")
	if err != nil {
		t.Fatal(err)
	}
	got := parsed[0]
	if got.contextWindowSet || got.maxTokensSet || got.imagesSet || got.ContextWindow != 0 || got.MaxTokens != 0 {
		t.Fatalf("malformed metadata reported as known: %+v", got)
	}
}

func TestModelTokenLimitsAndImageMetadata(t *testing.T) {
	for _, value := range []any{nil, -1, 0, 0.5, 8192.5, 1e30} {
		if got := modelTokenLimit(value); got != 0 {
			t.Errorf("invalid token limit %v = %d", value, got)
		}
	}
	for _, value := range []any{8192, float64(8192)} {
		if got := modelTokenLimit(value); got != 8192 {
			t.Errorf("valid token limit %v = %d", value, got)
		}
	}
	for _, tc := range []struct {
		input         any
		images, known bool
	}{
		{nil, false, false},
		{[]any{nil, "image"}, false, false},
		{[]any{"text"}, false, true},
		{[]any{"text", "image"}, true, true},
	} {
		images, known := modelImageInput(tc.input)
		if images != tc.images || known != tc.known {
			t.Errorf("input %v = %v,%v, want %v,%v", tc.input, images, known, tc.images, tc.known)
		}
	}
}

func TestCompleteModelCapabilitiesForCustomProvider(t *testing.T) {
	known := modelConfig{ID: "reasoner-1", Name: "Reasoner", ContextWindow: 200000, MaxTokens: 32000, Reasoning: true, Images: true, ThinkingLevelMap: map[string]any{"xhigh": "extra", "minimal": nil}, Cost: modelCost{Input: 3}, Compat: map[string]bool{"supportsStore": true}, contextWindowSet: true, maxTokensSet: true, reasoningSet: true, imagesSet: true}
	catalog := []providerConfig{{ID: "origin", Models: []modelConfig{known}}}
	for _, id := range []string{"reasoner-1", "origin/reasoner-1"} {
		t.Run(id, func(t *testing.T) {
			got := completeModelCapabilities("my-proxy", modelConfig{ID: id}, catalog)
			if got.ID != id || got.Name != "" || got.ContextWindow != known.ContextWindow || got.MaxTokens != known.MaxTokens || !got.Reasoning || !got.Images || got.ThinkingLevelMap != nil {
				t.Fatalf("missing custom-provider capabilities: %+v", got)
			}
			if got.Cost != (modelCost{}) || got.Compat != nil {
				t.Fatalf("copied another provider's price or protocol flags: %+v", got)
			}
		})
	}
	got := completeModelCapabilities("origin", modelConfig{ID: known.ID}, catalog)
	if got.Name != known.Name || got.Cost != known.Cost || !reflect.DeepEqual(got.Compat, known.Compat) || !reflect.DeepEqual(got.ThinkingLevelMap, known.ThinkingLevelMap) {
		t.Fatalf("same-provider defaults lost: %+v", got)
	}
	got.ThinkingLevelMap["xhigh"] = "changed"
	if known.ThinkingLevelMap["xhigh"] != "extra" {
		t.Fatal("completion shares mutable thinking map with catalog")
	}
}

func TestCompleteModelCapabilitiesRejectsUnknownCrossProviderMetadata(t *testing.T) {
	catalog := []providerConfig{
		{ID: "a", Models: []modelConfig{{ID: "model"}}},
		{ID: "b", Models: []modelConfig{{ID: "model"}}},
	}
	got := completeModelCapabilities("proxy", modelConfig{ID: "model"}, catalog)
	if got.contextWindowSet || got.maxTokensSet || got.reasoningSet || got.imagesSet || got.ContextWindow != 0 || got.MaxTokens != 0 || got.Reasoning || got.Images {
		t.Fatalf("unknown values became known defaults: %+v", got)
	}

	catalog[0].Models[0] = modelConfig{ID: "model", Reasoning: false, reasoningSet: true, Images: false, imagesSet: true, ContextWindow: 64000, contextWindowSet: true, MaxTokens: 8192, maxTokensSet: true}
	catalog[1].Models[0] = modelConfig{ID: "model", Reasoning: false, reasoningSet: true, Images: false, imagesSet: true, ContextWindow: 64000, contextWindowSet: true, MaxTokens: 8192, maxTokensSet: true}
	got = completeModelCapabilities("proxy", modelConfig{ID: "model"}, catalog)
	if !got.reasoningSet || !got.imagesSet || !got.contextWindowSet || !got.maxTokensSet || got.Reasoning || got.Images || got.ContextWindow != 64000 || got.MaxTokens != 8192 {
		t.Fatalf("identical, known cross-provider values did not complete: %+v", got)
	}
	catalog[1].Models[0].MaxTokens = 4096
	got = completeModelCapabilities("proxy", modelConfig{ID: "model"}, catalog)
	if got.maxTokensSet {
		t.Fatalf("conflicting cross-provider max output was copied: %+v", got)
	}
}

func TestCompleteModelCapabilitiesOnlyUsesValidImageAndOutputMetadata(t *testing.T) {
	parsed, err := parseProviderModelList([]byte(`{"data":[{"id":"unknown-input","input":"text","maxTokens":"bad"},{"id":"known-input","input":["text"],"maxTokens":9000}]}`), "openai-completions")
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]modelConfig, len(parsed))
	for _, model := range parsed {
		byID[model.ID] = model
	}
	unknown, ok := byID["unknown-input"]
	if !ok || unknown.imagesSet || unknown.maxTokensSet || unknown.Images || unknown.MaxTokens != 0 {
		t.Fatalf("invalid metadata became a known capability: %+v", unknown)
	}
	known, ok := byID["known-input"]
	if !ok || !known.imagesSet || known.Images || !known.maxTokensSet || known.MaxTokens != 9000 {
		t.Fatalf("explicit metadata was not preserved: %+v", known)
	}
}

func TestCompleteModelCapabilitiesPreservesExplicitValues(t *testing.T) {
	catalog := []providerConfig{{ID: "origin", Models: []modelConfig{{ID: "reasoner", ContextWindow: 200000, MaxTokens: 64000, Reasoning: true, Images: true, ThinkingLevelMap: map[string]any{"max": "max"}, contextWindowSet: true, maxTokensSet: true, reasoningSet: true, imagesSet: true}}}}
	remote, err := parseProviderModelList([]byte(`{"data":[{"id":"reasoner","name":"My model","contextWindow":16000,"maxTokens":8000,"reasoning":false,"input":["text"]}]}`), "openai-completions")
	if err != nil {
		t.Fatal(err)
	}
	got := completeModelCapabilities("proxy", remote[0], catalog)
	if got.Name != "My model" || got.ContextWindow != 16000 || got.MaxTokens != 8000 || got.Reasoning || got.Images || got.ThinkingLevelMap != nil {
		t.Fatalf("overwrote explicit API capabilities: %+v", got)
	}
	manual := modelConfig{ID: "reasoner", Name: "Local name", ContextWindow: 12000, contextWindowSet: true, reasoningSet: true, imagesSet: true}
	got = completeModelCapabilities("proxy", manual, catalog)
	if got.Name != manual.Name || got.ContextWindow != 12000 || got.MaxTokens != 64000 || got.Reasoning || got.Images {
		t.Fatalf("overwrote explicit form values or dropped known maximum output: %+v", got)
	}
	remote, err = parseProviderModelList([]byte(`{"data":[{"id":"reasoner","reasoning":true,"thinkingLevelMap":{"high":"custom","xhigh":null}}]}`), "openai-completions")
	if err != nil {
		t.Fatal(err)
	}
	got = completeModelCapabilities("proxy", remote[0], catalog)
	if !reflect.DeepEqual(got.ThinkingLevelMap, remote[0].ThinkingLevelMap) {
		t.Fatalf("remote thinking mapping overwritten: %+v", got)
	}
}

func TestCompleteModelCapabilitiesRejectsAmbiguousAndFuzzyMatches(t *testing.T) {
	catalog := []providerConfig{
		{ID: "a", Models: []modelConfig{{ID: "model", ContextWindow: 32000, MaxTokens: 4000, contextWindowSet: true, maxTokensSet: true}}},
		{ID: "b", Models: []modelConfig{{ID: "model", ContextWindow: 64000, MaxTokens: 8000, contextWindowSet: true, maxTokensSet: true}}},
	}
	for _, id := range []string{"model", "model-latest", "MODEL", "random/model"} {
		got := completeModelCapabilities("proxy", modelConfig{ID: id}, catalog)
		if got.ContextWindow != 0 || got.MaxTokens != 0 {
			t.Errorf("guessed capabilities for %q: %+v", id, got)
		}
	}
	got := completeModelCapabilities("a", modelConfig{ID: "model"}, catalog)
	if got.ContextWindow != 32000 {
		t.Fatalf("same provider did not take priority: %+v", got)
	}
	got = completeModelCapabilities("proxy", modelConfig{ID: "b/model"}, catalog)
	if got.ContextWindow != 64000 {
		t.Fatalf("qualified ID did not resolve: %+v", got)
	}
}
