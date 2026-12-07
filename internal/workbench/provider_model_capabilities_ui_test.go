//go:build !js && !android && !ios

package workbench

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProviderModelsCompleteCapabilitiesWhenSaved(t *testing.T) {
	for _, source := range []string{"manual", "remote", "manual-override"} {
		t.Run(source, func(t *testing.T) {
			a, screen := startNativeSettingsApp(t)
			catalog := `{"origin":{"models":[{"id":"known-reasoner","name":"Known Reasoner","contextWindow":200000,"maxTokens":32000,"reasoning":true,"input":["text","image"],"thinkingLevelMap":{"xhigh":"extra","minimal":null}}]}}`
			if err := os.WriteFile(filepath.Join(piConfigDir(), "models-store.json"), []byte(catalog), 0600); err != nil {
				t.Fatal(err)
			}
			if source == "remote" {
				previousClient := appHTTPClient
				remoteClient := *previousClient
				remoteClient.Transport = usageProbeRoundTripper(func(r *http.Request) (*http.Response, error) {
					if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
						t.Errorf("model request = %s %s, want GET /v1/models", r.Method, r.URL.Path)
						return usageProbeTestResponse(http.StatusNotFound, `{}`), nil
					}
					if r.Header.Get("Authorization") != "Bearer fixture-key" {
						t.Errorf("model request authorization = %q, want fixture key", r.Header.Get("Authorization"))
					}
					return usageProbeTestResponse(http.StatusOK, `{"data":[{"id":"known-reasoner"},{"id":"unknown-model"}]}`), nil
				})
				appHTTPClient = &remoteClient
				t.Cleanup(func() { appHTTPClient = previousClient })
				cfg := readProviderConfigs()[0]
				cfg.BaseURL, cfg.APIKey = "https://model-fixture.invalid/v1", "fixture-key"
				if err := writeProviderConfig(cfg, false); err != nil {
					t.Fatal(err)
				}
			}
			onNativeUI(t, screen, a, func() {
				a.openSettingsPane()
				a.openSettingsSection("models")
				a.openProviderWorkspace("fixture", "models")
			})
			screen.WaitFor("id:provider-model-add-manual-fixture", 5*time.Second)
			if source == "remote" {
				screen.Press("id:provider-fetch-models-fixture")
				screen.WaitFor("id:provider-fetched-model-fixture-known-reasoner", 5*time.Second)
				first := screen.Find("id:provider-fetched-card-known-reasoner").WindowFrame()
				second := screen.Find("id:provider-fetched-card-unknown-model").WindowFrame()
				if first.Origin.Y != second.Origin.Y || second.Origin.X <= first.Origin.X {
					t.Errorf("fetched models did not use horizontal cards: first=%+v second=%+v", first, second)
				}
				if got := screen.Find("id:provider-model-thinking-known-reasoner").Text; strings.Contains(got, "xhigh") || strings.Contains(got, "minimal") || !strings.Contains(got, "继承后端规则") {
					t.Errorf("remote preview copied another provider's thinking mapping: %q", got)
				}
				screen.Press("id:provider-fetched-model-fixture-known-reasoner")
				shot(screen, "providers/fetched-capability-cards")
				revealEmbeddedProviderControl(t, screen, "id:provider-fetched-add-fixture")
				screen.Press("id:provider-fetched-add-fixture")
			} else {
				screen.Press("id:provider-model-add-manual-fixture")
				screen.WaitFor("id:provider-model-id", 5*time.Second)
				screen.Type("id:provider-model-id", "known-reasoner")
				if source == "manual-override" {
					screen.Type("id:provider-model-name", "My reasoner")
					screen.Type("id:provider-model-context", "16000")
					for _, id := range []string{"reasoning", "images"} {
						revealEmbeddedProviderControl(t, screen, "id:provider-model-"+id)
						screen.Press("id:provider-model-" + id)
						screen.Press("id:provider-model-" + id)
					}
				}
				revealEmbeddedProviderControl(t, screen, "id:provider-model-save")
				screen.Press("id:provider-model-save")
			}
			screen.WaitFor("id:provider-model-known-reasoner", 5*time.Second)
			cfg, _, _, err := readProviderConnection("fixture")
			if err != nil || len(cfg.Models) != 2 {
				t.Fatalf("saved models = %+v, %v; want original and selected model", cfg.Models, err)
			}
			got := cfg.Models[1]
			if source == "manual-override" {
				if got.Name != "My reasoner" || got.ContextWindow != 16000 || got.MaxTokens != 32000 || got.Reasoning || got.Images || got.ThinkingLevelMap != nil {
					t.Fatalf("save overwrote explicit form values: %+v", got)
				}
			} else if got.Name != "" || got.ContextWindow != 200000 || got.MaxTokens != 32000 || !got.Reasoning || !got.Images || got.ThinkingLevelMap != nil {
				t.Fatalf("save lost completed capabilities: %+v", got)
			}
		})
	}
}
