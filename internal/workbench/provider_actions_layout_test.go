//go:build !js && !android && !ios

package workbench

import (
	"fmt"
	"testing"
	"time"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/core"
)

func TestProviderActionsStayAboveLongModelList(t *testing.T) {
	language := apptext.CurrentLanguage()
	t.Cleanup(func() { apptext.SetLanguage(language) })
	for _, test := range []struct {
		scale         float32
		embedded      bool
		width, height core.Points
	}{{1, true, 1520, 920}, {1, true, 900, 640}, {2, true, 960, 520}, {2, false, 960, 640}} {
		t.Run(fmt.Sprintf("font%g/embedded=%t/width%g", test.scale, test.embedded, test.width), func(t *testing.T) {
			a, screen := welcomeLayoutFixture(t, test.scale, false, false)
			screen.Resize(test.width, test.height)
			const id = "fixed-actions"
			if err := writeProviderConfig(providerConfig{ID: id, API: "openai-completions", BaseURL: "https://models.example.invalid/v1"}, true); err != nil {
				t.Fatal(err)
			}
			onNativeUI(t, screen, a, func() {
				if test.embedded {
					a.openSettingsPane()
					a.openSettingsSection("models")
					a.openProviderWorkspace(id, "models")
				} else {
					a.openProviderDialog(id)
					a.selectProviderTab("models")
				}
			})
			screen.WaitUntil(5*time.Second, func() bool { return !a.providerManagerState().loading.GetUntracked() })
			fetched := make([]modelConfig, 42)
			for i := range fetched {
				fetched[i] = modelConfig{ID: fmt.Sprintf("remote-%02d", i), Name: fmt.Sprintf("Remote model %02d", i), ContextWindow: 128000, MaxTokens: 16000}
			}
			onNativeUI(t, screen, a, func() { a.providerFetchedModels.Set(fetched) })
			screen.WaitFor("id:provider-fetched-add-"+id, 5*time.Second)
			viewport := screen.Find("id:provider-scroll").Bounds()
			if viewport.Size.Height < viewkit.PanelControlSize*core.Points(test.scale) {
				t.Fatalf("fixed actions left no readable model viewport: %v", viewport)
			}
			panel := screen.Find("id:provider-dialog").Bounds()
			checkActions := func() {
				t.Helper()
				for _, selector := range []string{"id:provider-cancel", "id:provider-fetched-add-" + id, "id:provider-fetch-models-" + id, "id:provider-model-add-manual-" + id} {
					button := screen.Find(selector)
					settingsShellLabelFits(t, button, panel)
					bounds := button.Bounds()
					if bounds.Origin.Y+bounds.Size.Height > screen.Find("id:provider-scroll").Bounds().Origin.Y+1 {
						t.Errorf("action did not stay above scrolling content: %s %v", selector, bounds)
					}
				}
			}
			checkActions()
			screen.ScrollIntoView("id:provider-fetched-model-" + id + "-remote-00")
			screen.Press("id:provider-fetched-model-" + id + "-remote-00")
			before := screen.Find("id:provider-fetched-add-" + id).Bounds()
			screen.Scroll("id:provider-scroll", 1200)
			if screen.Find("id:provider-scroll").Offset.Y <= 0 {
				t.Fatal("long model list did not scroll")
			}
			checkActions()
			if after := screen.Find("id:provider-fetched-add-" + id).Bounds(); after != before {
				t.Errorf("adding selected models moved with the list: before=%v after=%v", before, after)
			}
			if test.embedded {
				if len(screen.QueryMounted("id:settings-done")) != 0 || len(screen.Query("id:pane-tab-settings")) != 1 {
					t.Fatal("settings still exposes a global completion action or lost its tab")
				}
			}
			shot(screen, fmt.Sprintf("providers/fixed-actions-font%g-embedded-%t-width%g", test.scale, test.embedded, test.width))
			screen.Press("id:provider-fetched-add-" + id)
			screen.WaitUntil(5*time.Second, func() bool {
				cfg, _, _, err := readProviderConnection(id)
				return err == nil && len(cfg.Models) == 1 && cfg.Models[0].ID == "remote-00"
			})
			screen.Press("id:provider-cancel")
			screen.WaitForGone("id:provider-dialog", 5*time.Second)
			if test.embedded {
				if len(screen.Query("id:settings")) == 0 {
					t.Fatal("returning to providers closed settings")
				}
				screen.Find("id:pane-tab-settings")
			}
		})
	}
}
