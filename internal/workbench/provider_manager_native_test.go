//go:build !js && !android && !ios

package workbench

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// These fixtures exercise the same controls as the headless journeys, while
// retaining screenshots for checking clipping and hierarchy on the native host.
func TestNativeProviderManagerWorkflowScreens(t *testing.T) {
	if nsgotest.Target() == "" {
		t.Skip("native screenshot fixture")
	}
	a, screen := startNativeSettingsApp(t)
	onNativeUI(t, screen, a, func() { a.openSettingsPane(); a.openSettingsSection("models") })
	screen.WaitFor("id:provider-open-fixture", 5*time.Second)
	shot(screen, "provider-manager/providers")
	screen.Press("id:provider-select-mode")
	screen.Press("id:provider-open-fixture")
	shot(screen, "provider-manager/providers-selected")
	screen.Press("id:provider-select-mode")
	onNativeUI(t, screen, a, func() {
		a.providers.Update(func(providers []providerInfo) []providerInfo {
			return append(append([]providerInfo(nil), providers...), providerInfo{ID: "example-preset", API: "openai-completions", BaseURL: "https://preset.example.invalid/v1", Builtin: true})
		})
	})
	screen.Press("id:provider-add")
	screen.WaitFor("id:provider-preset-example-preset", 5*time.Second)
	shot(screen, "provider-manager/provider-presets")
	screen.Press("id:provider-preset-custom")
	screen.WaitFor("id:provider-add-key", 5*time.Second)
	shot(screen, "provider-manager/add-provider")
	screen.Press("id:provider-add-cancel")
	screen.WaitForGone("id:provider-add-dialog", 5*time.Second)
	screen.Press("id:provider-preset-close")
	screen.Press("id:provider-open-fixture")
	screen.WaitFor("id:provider-base", 5*time.Second)
	shot(screen, "provider-manager/connection")
	screen.Press("id:provider-tab-models")
	screen.WaitFor("id:provider-model-fixture-chat", 5*time.Second)
	shot(screen, "provider-manager/models")
	screen.Press("id:provider-model-fixture-chat")
	screen.WaitFor("id:provider-model-id", 5*time.Second)
	shot(screen, "provider-manager/model-editor")
	screen.Resize(900, 640)
	revealEmbeddedProviderControl(t, screen, "id:provider-model-advanced")
	screen.Press("id:provider-model-advanced")
	revealEmbeddedProviderControl(t, screen, "id:provider-model-save")
	shot(screen, "provider-manager/model-editor-scrolled")
	save, viewport := screen.Find("id:provider-model-save").Bounds(), screen.Find("id:settings-content").Bounds()
	if save.Origin.X < viewport.Origin.X || save.Origin.X+save.Size.Width > viewport.Origin.X+viewport.Size.Width || save.Origin.Y < viewport.Origin.Y || save.Origin.Y+save.Size.Height > viewport.Origin.Y+viewport.Size.Height {
		t.Fatal("model save button cannot be revealed in the narrow editor")
	}
	screen.Resize(1520, 920)
	revealEmbeddedProviderControl(t, screen, "id:provider-model-cancel")
	screen.Press("id:provider-model-cancel")
	screen.WaitFor("id:provider-model-more-fixture-chat", 5*time.Second)
	screen.Press("id:provider-model-more-fixture-chat")
	screen.Press("id:provider-model-advanced-fixture-chat")
	screen.WaitFor("id:provider-model-user-agent", 5*time.Second)
	shot(screen, "provider-manager/model-advanced")
	revealEmbeddedProviderControl(t, screen, "id:provider-model-tier-add")
	shot(screen, "provider-manager/model-advanced-scrolled")
	revealEmbeddedProviderControl(t, screen, "id:provider-model-advanced-cancel")
	screen.Press("id:provider-model-advanced-cancel")
	screen.Press("id:provider-tab-usage")
	screen.WaitFor("id:provider-usage-enabled", 5*time.Second)
	shot(screen, "provider-manager/usage")
	screen.Resize(900, 640)
	revealEmbeddedProviderControl(t, screen, "id:provider-usage-save")
	shot(screen, "provider-manager/usage-scrolled")
	save, viewport = screen.Find("id:provider-usage-save").Bounds(), screen.Find("id:settings-content").Bounds()
	if save.Origin.X < viewport.Origin.X || save.Origin.X+save.Size.Width > viewport.Origin.X+viewport.Size.Width || save.Origin.Y < viewport.Origin.Y || save.Origin.Y+save.Size.Height > viewport.Origin.Y+viewport.Size.Height {
		t.Fatal("usage save button cannot be revealed in the narrow editor")
	}
	screen.Resize(1520, 920)
	revealEmbeddedProviderControl(t, screen, "id:provider-cancel")
	screen.Press("id:provider-cancel")
	screen.WaitForGone("id:provider-dialog", 5*time.Second)
	screen.Press("id:models-tab-usage")
	screen.WaitFor("id:provider-quota-fixture", 5*time.Second)
	shot(screen, "provider-manager/usage-overview")
	screen.Resize(900, 640)
	shot(screen, "provider-manager/usage-overview-narrow")
	screen.Press("id:models-tab-accounts")
	shot(screen, "provider-manager/accounts-narrow")
	screen.Resize(1520, 920)
	screen.Press("id:models-tab-tools")
	screen.WaitFor("id:default-model-provider", 5*time.Second)
	shot(screen, "provider-manager/tools")
	screen.Resize(900, 640)
	shot(screen, "provider-manager/tools-narrow")
	screen.Press("id:models-tab-providers")
	screen.WaitFor("id:provider-open-fixture", 5*time.Second)
	screen.Press("id:provider-open-fixture")
	screen.Press("id:provider-tab-models")
	screen.WaitFor("id:provider-model-fixture-chat", 5*time.Second)
	shot(screen, "provider-manager/models-narrow")
	onNativeUI(t, screen, a, func() { a.theme.Set("dark"); a.applyTheme() })
	shot(screen, "provider-manager/models-dark")
}
