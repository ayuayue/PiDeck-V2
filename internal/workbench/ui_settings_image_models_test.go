//go:build !js && !android && !ios

package workbench

import (
	"testing"
	"time"
)

func TestImageModelSettingsRegisterSelectAndRemove(t *testing.T) {
	a, screen := startNativeSettingsApp(t)
	t.Cleanup(configWrites.Wait)
	onNativeUI(t, screen, a, func() {
		a.providers.Set([]providerInfo{{ID: "fixture", API: "openai-completions", BaseURL: "https://api.example.invalid/v1", Configured: true,
			Models: []modelConfig{{ID: "image-gen-1", Name: "Image Gen 1"}, {ID: "chat-1", Name: "Chat 1"}}}})
		a.openSettingsPane()
		a.openSettingsSection("models")
	})
	screen.Press("id:models-tab-images")
	screen.Press("id:image-settings-provider")
	screen.Press("id:image-settings-provider-0")
	screen.Press("id:image-settings-catalog-model")
	screen.Type("id:image-settings-catalog-model-search", "Image Gen 1")
	screen.Press("id:image-settings-catalog-model-0")
	screen.Press("id:image-model-register-catalog")
	if len(a.cfg.ImageModels) != 1 || a.cfg.ImageModels[0] != (modelChoice{Provider: "fixture", ID: "image-gen-1"}) {
		t.Fatalf("registered image models = %+v", a.cfg.ImageModels)
	}
	if len(registeredImageModelItemsForProvider(a.cfg, providerConfig{ID: "fixture", Models: []modelConfig{{ID: "image-gen-1", Name: "Image Gen 1"}}}, "")) != 1 {
		t.Fatal("image model appears more than once in the image picker")
	}
	screen.Press("id:image-settings-default")
	screen.Press("id:image-settings-default-0")
	if a.cfg.ImageProvider != "fixture" || a.cfg.ImageModel != "image-gen-1" {
		t.Fatalf("default image model = %s/%s", a.cfg.ImageProvider, a.cfg.ImageModel)
	}
	screen.Press("id:image-model-remove-" + modelTestToken("image-gen-1"))
	if len(a.cfg.ImageModels) != 0 || a.cfg.ImageModel != "" {
		t.Fatalf("removing selected image model left it configured: models=%+v selection=%q", a.cfg.ImageModels, a.cfg.ImageModel)
	}
}

func TestImageModelSettingsOpensDirectly(t *testing.T) {
	a, screen := startNativeSettingsApp(t)
	onNativeUI(t, screen, a, func() { a.openImageModelSettings() })
	screen.WaitFor("id:image-model-settings", 5*time.Second)
}

func TestImageModelCatalogKeepsImageOnlyModels(t *testing.T) {
	cfg := config{ImageModels: []modelChoice{{Provider: "fixture", ID: "image-only"}}}
	items := registeredImageModelItemsForProvider(cfg, providerConfig{ID: "fixture"}, "image-only")
	if len(items) != 1 || items[0].Value != "image-only" {
		t.Fatalf("image-only catalog entries = %+v", items)
	}
	if got := registeredImageModelItemsForProvider(config{}, providerConfig{ID: "siliconflow", BaseURL: "https://api.siliconflow.cn/v1"}, ""); len(got) != 0 {
		t.Fatalf("unregistered recommendation appeared selectable: %+v", got)
	}
}
