//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTokenDanceInstallFiltersAndPreservesModels(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PIDECK_V2_PI_CONFIG", dir)
	path := filepath.Join(dir, "models.json")
	original := `{"customRoot":true,"providers":{"tokendance":{"api":"openai-completions","apiKey":"sk-existing","headers":{"X-Custom":"kept"},"models":[{"id":"existing","maxTokens":1234,"reasoning":false,"input":["text"],"thinkingLevelMap":{"high":null},"extra":"kept"},{"id":"custom","name":"My model"}]},"other":{"models":[{"id":"untouched"}]}}}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	catalog := `{"fixture":{"models":[{"id":"new-chat","api":"openai-completions","contextWindow":64000,"maxTokens":8192,"reasoning":true,"input":["text","image"],"thinkingLevelMap":{"low":"minimal","high":null}},{"id":"existing","reasoning":true,"maxTokens":9999,"input":["text","image"]}]}}`
	if err := os.WriteFile(filepath.Join(dir, "models-store.json"), []byte(catalog), 0600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/gateway/v1/models" {
			t.Errorf("catalog path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"new-chat","name":"New Chat","context_length":0,"supported_protocols":["openai:chat-completions"]},{"id":"existing","name":"Updated","context_length":32000,"supported_protocols":["openai:chat-completions"]},{"id":"image-only","supported_protocols":["openai:images"]},{"id":"anthropic-only","supported_protocols":["anthropic:messages"]}]}`))
	}))
	defer srv.Close()
	old := tokenDanceRoot
	tokenDanceRoot = srv.URL
	defer func() { tokenDanceRoot = old }()
	if added, err := installTokenDanceModels(); err != nil || added != 1 {
		t.Fatalf("install = %d, %v", added, err)
	}
	var td providerConfig
	for _, cfg := range readProviderConfigs() {
		if cfg.ID == tokenDanceProvider {
			td = cfg
		}
	}
	if len(td.Models) != 3 || td.Models[0].ID != "existing" || td.Models[1].ID != "custom" || td.Models[2].ID != "new-chat" {
		t.Fatalf("imported models = %+v", td.Models)
	}
	oldModel, fresh := td.Models[0], td.Models[2]
	if oldModel.Name != "Updated" || oldModel.ContextWindow != 32000 || oldModel.MaxTokens != 1234 || oldModel.Reasoning || oldModel.Images {
		t.Fatalf("custom capabilities overwritten: %+v", oldModel)
	}
	if fresh.ContextWindow != 64000 || fresh.MaxTokens != 8192 || !fresh.Reasoning || !fresh.Images || fresh.ThinkingLevelMap["low"] != "minimal" {
		t.Fatalf("catalog capabilities not imported: %+v", fresh)
	}
	if high, ok := fresh.ThinkingLevelMap["high"]; !ok || high != nil {
		t.Fatalf("disabled thinking level lost: %+v", fresh.ThinkingLevelMap)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	providers := root["providers"].(map[string]any)
	provider := providers["tokendance"].(map[string]any)
	entry := provider["models"].([]any)[0].(map[string]any)
	if root["customRoot"] != true || providers["other"] == nil || entry["extra"] != "kept" || provider["apiKey"] != "sk-existing" || provider["headers"].(map[string]any)["X-Custom"] != "kept" {
		t.Fatalf("unrelated settings lost: %s", raw)
	}
	if added, err := installTokenDanceModels(); err != nil || added != 0 {
		t.Fatalf("second install = %d, %v", added, err)
	}
}

func TestTokenDanceInstallFailureKeepsExistingFile(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"unavailable", http.StatusServiceUnavailable, `{"error":{"message":"offline"}}`},
		{"no-callable-models", http.StatusOK, `{"data":[{"id":"image","supported_protocols":["openai:images"]}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PIDECK_V2_PI_CONFIG", dir)
			path := filepath.Join(dir, "models.json")
			original := `{"providers":{"custom":{"models":[{"id":"keep"}]}}}`
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			old := tokenDanceRoot
			tokenDanceRoot = srv.URL
			defer func() { tokenDanceRoot = old }()
			if _, err := installTokenDanceModels(); err == nil {
				t.Fatal("expected failed import")
			}
			raw, err := os.ReadFile(path)
			if err != nil || string(raw) != original {
				t.Fatalf("failed import changed file: %s, %v", raw, err)
			}
		})
	}
}

func TestEnsureTokenDanceProviderRejectsInvalidStructure(t *testing.T) {
	for _, original := range []string{`null`, `{"providers":[]}`, `{"providers":{"tokendance":null}}`} {
		t.Run(original, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PIDECK_V2_PI_CONFIG", dir)
			path := filepath.Join(dir, "models.json")
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			if err := ensureTokenDanceProvider("sk-new"); err == nil {
				t.Fatal("invalid structure was accepted")
			}
			raw, err := os.ReadFile(path)
			if err != nil || string(raw) != original {
				t.Fatalf("invalid file overwritten: %s, %v", raw, err)
			}
		})
	}
}

func TestTokenDanceKeySaveImportsModels(t *testing.T) {
	for _, failCatalog := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "catalog-failure"}[failCatalog], func(t *testing.T) {
			var catalogUnavailable atomic.Bool
			catalogUnavailable.Store(failCatalog)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/portal/api/v1/user/balance":
					if r.Header.Get("Authorization") != "Bearer sk-test-auto" {
						t.Error("key validation did not use the supplied key")
					}
					_, _ = w.Write([]byte(`{"balance":{"credits":10000000,"balance":10000000}}`))
				case "/gateway/v1/models":
					if catalogUnavailable.Load() {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					_, _ = w.Write([]byte(`{"data":[{"id":"auto-chat","supported_protocols":["openai:chat-completions"]}]}`))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			old := tokenDanceRoot
			tokenDanceRoot = srv.URL
			defer func() { tokenDanceRoot = old }()
			a, screen := startNativeSettingsApp(t)
			onNativeUI(t, screen, a, func() {
				a.openSettingsPane()
				a.openSettingsSection("models")
			})
			screen.WaitFor("id:td-key-open", 5*time.Second)
			screen.Press("id:td-key-open")
			screen.Type("id:td-key", "sk-test-auto")
			screen.Press("id:td-key-save")
			screen.WaitForGone("id:td-key", 5*time.Second)
			if failCatalog {
				screen.WaitUntil(5*time.Second, func() bool { return strings.Contains(a.tdModelMsg.GetUntracked(), "自动导入模型失败") })
			} else {
				screen.WaitFor("text:模型目录已同步；新增 1 个。", 5*time.Second)
			}
			screen.Screenshot("models-settings/tokendance-import-" + map[bool]string{false: "success", true: "failure"}[failCatalog])
			if tokenDanceKey() != "sk-test-auto" {
				t.Fatal("validated key was not kept")
			}
			if failCatalog {
				catalogUnavailable.Store(false)
				screen.Press("id:td-models-pull")
				screen.WaitFor("text:模型目录已同步；新增 1 个。", 5*time.Second)
				screen.Screenshot("models-settings/tokendance-import-retry")
			}
			for _, cfg := range readProviderConfigs() {
				if cfg.ID != tokenDanceProvider {
					continue
				}
				if len(cfg.Models) != 1 || cfg.Models[0].ID != "auto-chat" {
					t.Fatalf("authentication did not import models: %+v", cfg.Models)
				}
				return
			}
			t.Fatal("authentication did not add provider")
		})
	}
}

func TestProviderPresetImportsCatalogModels(t *testing.T) {
	a, screen := startNativeSettingsApp(t)
	catalog := `{"builtin-fixture":{"models":[{"id":"catalog-chat","api":"openai-completions","baseUrl":"https://example.invalid/v1","contextWindow":64000,"maxTokens":4096,"reasoning":true,"thinkingLevelMap":{"high":null}}]}}`
	if err := os.WriteFile(filepath.Join(piConfigDir(), "models-store.json"), []byte(catalog), 0600); err != nil {
		t.Fatal(err)
	}
	onNativeUI(t, screen, a, func() {
		a.openSettingsPane()
		a.openSettingsSection("models")
		a.refreshProviders()
	})
	screen.WaitUntil(5*time.Second, func() bool {
		for _, provider := range a.providers.GetUntracked() {
			if provider.ID == "builtin-fixture" {
				return true
			}
		}
		return false
	})
	onNativeUI(t, screen, a, func() { a.openProviderWorkspace("", "connection") })
	screen.WaitFor("id:provider-preset-filter", 5*time.Second)
	screen.Type("id:provider-preset-filter", "catalog-chat")
	screen.WaitFor("id:provider-preset-builtin-fixture", 5*time.Second)
	screen.Press("id:provider-preset-builtin-fixture")
	screen.Screenshot("models-settings/builtin-preset")
	// A manually specified first model already in the catalog is not duplicated.
	screen.Type("id:provider-add-model", "catalog-chat")
	screen.Press("id:provider-add-save")
	screen.WaitFor("id:provider-model-add-manual-builtin-fixture", 5*time.Second)
	screen.Screenshot("models-settings/builtin-models-imported")
	for _, cfg := range readProviderConfigs() {
		if cfg.ID == "builtin-fixture" {
			if len(cfg.Models) != 1 || cfg.Models[0].ID != "catalog-chat" || cfg.Models[0].MaxTokens != 4096 || !cfg.Models[0].Reasoning {
				t.Fatalf("preset models not imported: %+v", cfg.Models)
			}
			if high, ok := cfg.Models[0].ThinkingLevelMap["high"]; !ok || high != nil {
				t.Fatalf("preset thinking map lost: %+v", cfg.Models[0])
			}
			return
		}
	}
	t.Fatal("preset was not saved")
}
