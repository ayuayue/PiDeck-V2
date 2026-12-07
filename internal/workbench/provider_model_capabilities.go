//go:build !js && !android && !ios

package workbench

import (
	"math"
	"strings"
)

// Exact same-provider IDs are authoritative. A provider-qualified ID may name
// its catalog directly; unqualified cross-provider matches are usable only when
// every matching catalog entry has the same known state and value per field.
func modelCapabilityDefaults(provider, id string, catalog []providerConfig) (modelConfig, bool, bool) {
	for _, cfg := range catalog {
		if cfg.ID == provider {
			for _, m := range cfg.Models {
				if m.ID == id {
					return normalizeModelCapabilityPresence(m), true, true
				}
			}
		}
	}
	prefix, suffix, qualified := strings.Cut(id, "/")
	if qualified {
		for _, cfg := range catalog {
			if cfg.ID == prefix {
				for _, m := range cfg.Models {
					if m.ID == suffix {
						return normalizeModelCapabilityPresence(m), true, false
					}
				}
			}
		}
	}
	var out modelConfig
	found := false
	contextAgree, maxAgree, reasoningAgree, imagesAgree := true, true, true, true
	var first modelConfig
	for _, cfg := range catalog {
		for _, m := range cfg.Models {
			if m.ID != id {
				continue
			}
			m = normalizeModelCapabilityPresence(m)
			if !found {
				first, out, found = m, modelConfig{ID: m.ID}, true
				continue
			}
			if !m.contextWindowSet || !first.contextWindowSet || m.ContextWindow != first.ContextWindow {
				contextAgree = false
			}
			if !m.maxTokensSet || !first.maxTokensSet || m.MaxTokens != first.MaxTokens {
				maxAgree = false
			}
			if !m.reasoningSet || !first.reasoningSet || m.Reasoning != first.Reasoning {
				reasoningAgree = false
			}
			if !m.imagesSet || !first.imagesSet || m.Images != first.Images {
				imagesAgree = false
			}
		}
	}
	if !found {
		return modelConfig{}, false, false
	}
	if contextAgree && first.contextWindowSet {
		out.ContextWindow, out.contextWindowSet = first.ContextWindow, true
	}
	if maxAgree && first.maxTokensSet {
		out.MaxTokens, out.maxTokensSet = first.MaxTokens, true
	}
	if reasoningAgree && first.reasoningSet {
		out.Reasoning, out.reasoningSet = first.Reasoning, true
	}
	if imagesAgree && first.imagesSet {
		out.Images, out.imagesSet = first.Images, true
	}
	return out, true, false
}

func normalizeModelCapabilityPresence(m modelConfig) modelConfig {
	// Positive limits and true capabilities also come from typed presets.
	m.contextWindowSet = m.contextWindowSet || m.ContextWindow > 0
	m.maxTokensSet = m.maxTokensSet || m.MaxTokens > 0
	m.reasoningSet = m.reasoningSet || m.Reasoning
	m.imagesSet = m.imagesSet || m.Images
	return m
}

func completeModelCapabilities(provider string, m modelConfig, catalog []providerConfig) modelConfig {
	m = normalizeModelCapabilityPresence(m)
	defaults, found, sameProvider := modelCapabilityDefaults(provider, m.ID, catalog)
	if !found {
		return m
	}
	if sameProvider && (m.Name == "" || m.Name == m.ID) {
		m.Name = defaults.Name
	}
	if !m.contextWindowSet && defaults.contextWindowSet {
		m.ContextWindow, m.contextWindowSet = defaults.ContextWindow, true
	}
	if !m.maxTokensSet && defaults.maxTokensSet {
		m.MaxTokens, m.maxTokensSet = defaults.MaxTokens, true
	}
	if !m.reasoningSet && defaults.reasoningSet {
		m.Reasoning, m.reasoningSet = defaults.Reasoning, true
	}
	if !m.imagesSet && defaults.imagesSet {
		m.Images, m.imagesSet = defaults.Images, true
	}
	if sameProvider && m.Reasoning && m.ThinkingLevelMap == nil && defaults.reasoningSet && defaults.Reasoning && defaults.ThinkingLevelMap != nil {
		m.ThinkingLevelMap = cloneAdvancedMap(defaults.ThinkingLevelMap)
	}
	// Resellers own their prices and wire protocol; another provider's values
	// cannot safely describe this connection.
	if sameProvider {
		if m.Cost == (modelCost{}) {
			m.Cost = defaults.Cost
		}
		if m.Compat == nil {
			m.Compat = defaults.Compat
		}
	}
	return m
}

// Token limits must be positive whole numbers, not rounded or overflowed JSON
// values. Other consumers of intField retain their existing parsing semantics.
func modelTokenLimit(value any) int {
	if n, ok := value.(float64); ok {
		if n <= 0 || n >= float64(int(^uint(0)>>1)) || math.Trunc(n) != n {
			return 0
		}
	}
	if n := intField(value); n > 0 {
		return n
	}
	return 0
}

// A malformed modality list cannot confirm that image input is unsupported.
func modelImageInput(value any) (images, known bool) {
	input, ok := value.([]any)
	if !ok {
		return false, false
	}
	for _, item := range input {
		modality, ok := item.(string)
		if !ok || strings.TrimSpace(modality) == "" {
			return false, false
		}
		if strings.EqualFold(modality, "image") {
			images = true
		}
	}
	return images, true
}
