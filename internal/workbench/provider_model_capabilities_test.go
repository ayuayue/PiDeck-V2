//go:build !js && !android && !ios

package workbench

import (
	"reflect"
	"testing"
)

func TestCompleteModelCapabilitiesForCustomProvider(t *testing.T) {
	known := modelConfig{ID: "reasoner-1", Name: "Reasoner", ContextWindow: 200000, MaxTokens: 32000, Reasoning: true, Images: true, ThinkingLevelMap: map[string]any{"xhigh": "extra", "minimal": nil}, Cost: modelCost{Input: 3}, Compat: map[string]bool{"supportsStore": true}}
	catalog := []providerConfig{{ID: "origin", Models: []modelConfig{known}}}
	for _, id := range []string{"reasoner-1", "origin/reasoner-1"} {
		t.Run(id, func(t *testing.T) {
			got := completeModelCapabilities("my-proxy", modelConfig{ID: id}, catalog)
			if got.ID != id || got.Name != known.Name || got.ContextWindow != known.ContextWindow || got.MaxTokens != known.MaxTokens || !got.Reasoning || !got.Images || !reflect.DeepEqual(got.ThinkingLevelMap, known.ThinkingLevelMap) {
				t.Fatalf("missing custom-provider capabilities: %+v", got)
			}
			if got.Cost != (modelCost{}) || got.Compat != nil {
				t.Fatalf("copied another provider's price or protocol flags: %+v", got)
			}
			got.ThinkingLevelMap["xhigh"] = "changed"
			if known.ThinkingLevelMap["xhigh"] != "extra" {
				t.Fatal("completion shares mutable thinking map with catalog")
			}
		})
	}
	got := completeModelCapabilities("origin", modelConfig{ID: known.ID}, catalog)
	if got.Cost != known.Cost || !reflect.DeepEqual(got.Compat, known.Compat) {
		t.Fatalf("same-provider defaults lost: %+v", got)
	}
}

func TestCompleteModelCapabilitiesPreservesExplicitValues(t *testing.T) {
	catalog := []providerConfig{{ID: "origin", Models: []modelConfig{{ID: "reasoner", ContextWindow: 200000, MaxTokens: 64000, Reasoning: true, Images: true, ThinkingLevelMap: map[string]any{"max": "max"}}}}}
	remote, err := parseProviderModelList([]byte(`{"data":[{"id":"reasoner","name":"My model","contextWindow":16000,"maxTokens":8000,"reasoning":false,"input":["text"]}]}`), "openai-completions")
	if err != nil {
		t.Fatal(err)
	}
	got := completeModelCapabilities("proxy", remote[0], catalog)
	if got.Name != "My model" || got.ContextWindow != 16000 || got.MaxTokens != 8000 || got.Reasoning || got.Images || got.ThinkingLevelMap != nil {
		t.Fatalf("overwrote explicit API capabilities: %+v", got)
	}
	manual := modelConfig{ID: "reasoner", Name: "Local name", ContextWindow: 12000, reasoningSet: true, imagesSet: true}
	got = completeModelCapabilities("proxy", manual, catalog)
	if got.Name != manual.Name || got.ContextWindow != 12000 || got.MaxTokens != 12000 || got.Reasoning || got.Images {
		t.Fatalf("overwrote explicit form values or produced invalid limits: %+v", got)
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
		{ID: "a", Models: []modelConfig{{ID: "model", ContextWindow: 32000, MaxTokens: 4000}}},
		{ID: "b", Models: []modelConfig{{ID: "model", ContextWindow: 64000, MaxTokens: 8000}}},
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
