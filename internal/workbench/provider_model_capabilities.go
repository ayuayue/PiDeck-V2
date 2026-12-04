//go:build !js && !android && !ios

package workbench

import (
	"reflect"
	"strings"
)

// Match exact IDs first. A provider-qualified ID may name its catalog directly;
// otherwise cross-provider matches must agree on capabilities. Version suffixes
// and fuzzy names are deliberately not interchangeable.
func modelCapabilityDefaults(provider, id string, catalog []providerConfig) (modelConfig, bool, bool) {
	for _, cfg := range catalog {
		if cfg.ID == provider {
			for _, m := range cfg.Models {
				if m.ID == id {
					return m, true, true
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
						return m, true, false
					}
				}
			}
		}
	}
	var match modelConfig
	found := false
	for _, cfg := range catalog {
		for _, m := range cfg.Models {
			if m.ID != id {
				continue
			}
			if found && (match.ContextWindow != m.ContextWindow || match.MaxTokens != m.MaxTokens || match.Reasoning != m.Reasoning || match.Images != m.Images || !reflect.DeepEqual(match.ThinkingLevelMap, m.ThinkingLevelMap)) {
				return modelConfig{}, false, false
			}
			match, found = m, true
		}
	}
	return match, found, false
}

func completeModelCapabilities(provider string, m modelConfig, catalog []providerConfig) modelConfig {
	defaults, found, sameProvider := modelCapabilityDefaults(provider, m.ID, catalog)
	if !found {
		return m
	}
	if m.Name == "" || m.Name == m.ID {
		m.Name = defaults.Name
	}
	if m.ContextWindow == 0 {
		m.ContextWindow = defaults.ContextWindow
	}
	if m.MaxTokens == 0 {
		m.MaxTokens = defaults.MaxTokens
		if m.ContextWindow > 0 && m.MaxTokens > m.ContextWindow {
			m.MaxTokens = m.ContextWindow
		}
	}
	if !m.reasoningSet && !m.Reasoning {
		m.Reasoning = defaults.Reasoning
	}
	if !m.imagesSet && !m.Images {
		m.Images = defaults.Images
	}
	if m.Reasoning && m.ThinkingLevelMap == nil && defaults.ThinkingLevelMap != nil {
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
