//go:build !js && !android && !ios

package workbench

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/apptext"
)

func TestToolModelLinkedSelectionAndKeyboard(t *testing.T) {
	a, screen := toolModelUIFixture(t)
	screen.Post(func() {
		a.providers.Set([]providerInfo{
			{ID: "fixture", Models: []modelConfig{{ID: "shared", Name: "Shared model"}, {ID: "fixture-deep", Name: "Shared model"}}},
			{ID: "alternate", Models: []modelConfig{{ID: "shared", Name: "Shared model"}, {ID: "alternate-deep", Name: "Shared model"}}},
		})
	})
	screen.Settle()
	for _, tool := range toolNames {
		provider, model := "id:tool-"+tool+"-provider", "id:tool-"+tool+"-model"
		screen.ScrollIntoView(provider)
		screen.Press(provider)
		screen.Press(provider + "-0")
		if screen.Exists(model+"-search") || screen.Exists(provider+"-search") {
			t.Fatalf("%s: choosing a provider left a menu open", tool)
		}
		screen.ScrollIntoView(model)
		screen.Press(model)
		screen.Press(model + "-1")
		if got := a.cfg.ToolModels[tool]; got.Model != "fixture-deep" {
			t.Fatalf("%s: first provider model = %+v", tool, got)
		}
		screen.Press(provider)
		screen.Press(provider + "-1")
		if got := a.cfg.ToolModels[tool]; got.Provider != "alternate" || got.Model != "shared" {
			t.Fatalf("%s: changed provider did not replace the linked model: %+v", tool, got)
		}
		screen.Press(model)
		screen.Type(model+"-search", "alternate-deep")
		screen.Key("down")
		screen.Key("enter")
		if got := a.cfg.ToolModels[tool]; got.Model != "alternate-deep" {
			t.Fatalf("%s: keyboard-selected model = %+v", tool, got)
		}
		screen.Press(provider)
		screen.Press(provider + "-1")
		if got := a.cfg.ToolModels[tool]; got.Model != "alternate-deep" {
			t.Fatalf("%s: reselecting provider reset its model: %+v", tool, got)
		}
	}
}

func TestDefaultModelLinkedSelectionAndClear(t *testing.T) {
	a, screen := startNativeSettingsApp(t)
	t.Cleanup(configWrites.Wait)
	onNativeUI(t, screen, a, func() {
		a.providers.Set([]providerInfo{
			{ID: "fixture", Models: []modelConfig{{ID: "fixture-chat", Name: "Fixture Chat"}, {ID: "fixture-deep", Name: "Fixture Deep"}}},
			{ID: "alternate", Models: []modelConfig{{ID: "alternate-chat", Name: "Alternate Chat"}}},
		})
		a.openSettingsPane()
		a.openSettingsSection("models")
	})
	screen.Press("id:models-tab-tools")
	screen.Press("id:default-model-provider")
	screen.Press("id:default-model-provider-0")
	if screen.Exists("id:default-model-select-search") || screen.Exists("id:default-model-provider-search") {
		t.Fatal("default model menu opened through the provider selection")
	}
	screen.Press("id:default-model-select")
	screen.Type("id:default-model-select-search", "fixture-deep")
	screen.Press("id:default-model-select-1")
	if got := a.st.config().Model; got.Provider != "fixture" || got.ID != "fixture-deep" {
		t.Fatalf("selected default model = %+v", got)
	}
	screen.Press("id:default-model-provider")
	screen.Press("id:default-model-provider-0")
	if got := a.st.config().Model; got.ID != "fixture-deep" {
		t.Fatalf("reselecting default provider reset its model: %+v", got)
	}
	screen.Press("id:default-model-provider")
	screen.Type("id:default-model-provider-search", "alternate")
	screen.Key("down")
	screen.Key("enter")
	if got := a.st.config().Model; got.Provider != "alternate" || got.ID != "alternate-chat" {
		t.Fatalf("default provider keyboard selection = %+v", got)
	}
	screen.Press("id:models-tab-providers")
	screen.Press("id:models-tab-tools")
	if !screen.Exists("id:default-model-select >> text:Alternate Chat") {
		t.Fatal("default model disappeared after changing pages")
	}
	screen.Press("id:default-model-provider-clear")
	if got := a.st.config().Model; got.Provider != "" || got.ID != "" {
		t.Fatalf("cleared default = %+v", got)
	}
}

func TestModelSettingsPickersFitScaledWindow(t *testing.T) {
	language := apptext.CurrentLanguage()
	t.Cleanup(func() { apptext.SetLanguage(language) })
	for _, scale := range []float32{1, 2} {
		t.Run(fmt.Sprintf("font%g", scale), func(t *testing.T) {
			a, screen := welcomeLayoutFixture(t, scale, false, false)
			t.Cleanup(configWrites.Wait)
			screen.Resize(960, 520)
			provider := "provider-" + strings.Repeat("long-name-", 8)
			model := "model-" + strings.Repeat("long-identity-", 8)
			onNativeUI(t, screen, a, func() {
				a.providers.Set([]providerInfo{{ID: provider, Models: []modelConfig{{ID: model, Name: strings.Repeat("Modèle multilingue ", 6)}}}})
				a.setToolModel("commit", provider, model)
				a.openSettingsPane()
				a.openSettingsSection("models")
			})
			screen.Press("id:models-tab-tools")
			for _, id := range []string{"tool-commit-provider", "tool-commit-model"} {
				screen.ScrollIntoView("id:" + id)
				control, viewport := screen.Find("id:"+id).WindowFrame(), screen.Find("id:settings-content").WindowFrame()
				if control.Origin.X < viewport.Origin.X || control.Origin.X+control.Size.Width > viewport.Origin.X+viewport.Size.Width || control.Size.Width <= 0 {
					t.Fatalf("%s extends outside the viewport: control=%v viewport=%v", id, control, viewport)
				}
				screen.Press("id:" + id)
				popup := screen.Find("role:listbox").Parent.WindowFrame()
				root := screen.Find("id:" + id)
				for root.Parent != nil {
					root = root.Parent
				}
				window := root.WindowFrame()
				if popup.Origin.X < window.Origin.X || popup.Origin.Y < window.Origin.Y || popup.Origin.X+popup.Size.Width > window.Origin.X+window.Size.Width+1 || popup.Origin.Y+popup.Size.Height > window.Origin.Y+window.Size.Height+1 {
					t.Fatalf("%s popup extends outside the window: popup=%v window=%v", id, popup, window)
				}
				screen.Find("id:" + id + "-search")
				shot(screen, fmt.Sprintf("tools/%s-font%g", id, scale))
				screen.Key("escape")
				screen.WaitForGone("id:"+id+"-search", 5*time.Second)
			}
		})
	}
}
