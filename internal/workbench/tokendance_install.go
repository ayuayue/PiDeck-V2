//go:build !js && !android && !ios

package workbench

import (
	"errors"

	"example.com/pideck/internal/apptext"
)

// installTokenDanceModels runs on a worker. Fetch before touching the model
// file so an unavailable catalog leaves the user's existing models intact.
func installTokenDanceModels() (int, error) {
	catalog, err := fetchTokenDanceCatalog()
	if err != nil {
		return 0, err
	}
	chat := chatModels(catalog)
	if len(chat) == 0 {
		return 0, errors.New(apptext.T("TokenDance 目录中没有可用的 OpenAI 兼容模型。"))
	}
	if err := ensureTokenDanceProvider(""); err != nil {
		return 0, err
	}
	var existing []modelConfig
	for _, cfg := range readProviderConfigs() {
		if cfg.ID == tokenDanceProvider {
			existing = cfg.Models
			break
		}
	}
	merged, added, _, _ := tokenDanceMerge(existing, chat)
	// Existing entries retain their custom capabilities, including explicit
	// false values; only new entries inherit pi's exact-ID catalog metadata.
	tokenDanceFillCapabilities(merged[len(existing):])
	if err := saveProviderModels(tokenDanceProvider, merged); err != nil {
		return 0, err
	}
	return added, nil
}

func tokenDanceFillCapabilities(models []modelConfig) {
	capabilities := map[string]modelConfig{}
	for _, provider := range readCatalogProviders() {
		for _, model := range provider.Models {
			if _, exists := capabilities[model.ID]; !exists {
				capabilities[model.ID] = model
			}
		}
	}
	for i := range models {
		model, ok := capabilities[models[i].ID]
		if !ok {
			continue
		}
		if models[i].ContextWindow <= 0 {
			models[i].ContextWindow = model.ContextWindow
		}
		models[i].MaxTokens = model.MaxTokens
		models[i].Reasoning = model.Reasoning
		models[i].Images = model.Images
		models[i].ThinkingLevelMap = model.ThinkingLevelMap
	}
}
