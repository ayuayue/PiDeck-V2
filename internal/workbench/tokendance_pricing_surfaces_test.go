//go:build !js && !android && !ios

package workbench

import (
	"testing"
	"time"
)

func seedTokenDancePrices(a *app) {
	state := a.tokenDancePrices()
	state.next = a.cx.Now().Add(time.Hour)
	state.prices.Set(map[string]tokenDancePrice{
		"free-chat":     {free: true},
		"discount-chat": {saving: 50, uniform: true},
		"remote-chat":   {saving: 25, uniform: true},
	})
}

func TestTokenDancePricingInSessionModelMenu(t *testing.T) {
	a, screen, s := startModelOptionsApp(t)
	onNativeUI(t, screen, a, func() {
		seedTokenDancePrices(a)
		entry := a.modelOptionsFor(s.WS)
		entry.items = []modelOption{
			{modelInfo: modelInfo{Provider: tokenDanceProvider, ID: "free-chat", Name: "Free Chat"}},
			{modelInfo: modelInfo{Provider: tokenDanceProvider, ID: "discount-chat", Name: "Discount Chat"}},
			{modelInfo: modelInfo{Provider: "fixture", ID: "free-chat", Name: "Other Chat"}},
		}
		entry.checked = time.Now()
		a.publishModelOptions(s.WS, entry)
	})
	screen.Press("id:model-picker")
	screen.WaitFor("id:model-price-"+modelTestToken("tokendance:free-chat")+" >> text:免费", 5*time.Second)
	screen.Find("id:model-price-" + modelTestToken("tokendance:discount-chat") + " >> text:省 50%")
	if screen.Exists("id:model-price-" + modelTestToken("fixture:free-chat")) {
		t.Fatal("another provider inherited TokenDance's price")
	}
	screen.Type("id:model-search", "Discount Chat")
	screen.Find("id:model-price-" + modelTestToken("tokendance:discount-chat"))
	screen.Press("role:option Discount Chat")
	onNativeUI(t, screen, a, func() {
		if m := s.model.GetUntracked(); m.Provider != tokenDanceProvider || m.ID != "discount-chat" {
			t.Errorf("price badge changed model identity: %+v", m)
		}
		if s.hasAgent() || s.starting {
			t.Error("selecting a model started pi")
		}
	})
}

func TestTokenDancePricingInModelSettingsAndAdd(t *testing.T) {
	a, screen := startNativeSettingsApp(t)
	t.Cleanup(configWrites.Wait)
	models := []modelConfig{{ID: "free-chat", Name: "Free Chat"}, {ID: "discount-chat", Name: "Discount Chat", Cost: modelCost{Input: 9, Output: 18}}}
	if err := writeProviderConfig(providerConfig{ID: tokenDanceProvider, API: "openai-completions", BaseURL: tokenDanceRoot + "/gateway/v1", Models: models}, true); err != nil {
		t.Fatal(err)
	}
	onNativeUI(t, screen, a, func() {
		seedTokenDancePrices(a)
		a.refreshProviders()
		a.openSettingsPane()
		a.openSettingsSection("models")
	})
	screen.WaitFor("id:provider-open-tokendance", 5*time.Second)
	screen.Press("id:provider-open-tokendance")
	screen.Press("id:provider-tab-models")
	screen.WaitFor("id:provider-model-price-free-chat >> text:免费", 5*time.Second)
	screen.Find("id:provider-model-price-discount-chat >> text:省 50%")
	screen.Screenshot("tokendance/configured-models")
	screen.Press("id:provider-model-add-manual-tokendance")
	screen.Type("id:provider-model-id", "free-chat")
	screen.WaitFor("id:provider-model-form-price >> text:免费", time.Second)
	screen.Clear("id:provider-model-id")
	screen.Type("id:provider-model-id", "unknown")
	screen.WaitForGone("id:provider-model-form-price", time.Second)
	screen.Clear("id:provider-model-id")
	screen.Type("id:provider-model-id", "discount-chat")
	screen.WaitFor("id:provider-model-form-price >> text:省 50%", time.Second)
	screen.Screenshot("tokendance/add-model")
	screen.Press("id:provider-model-cancel")
	screen.Press("id:confirm-ok")
	onNativeUI(t, screen, a, func() {
		a.providerFetchedModels.Set([]modelConfig{{ID: "remote-chat", Name: "Remote Chat"}})
	})
	screen.WaitFor("id:provider-fetched-price-remote-chat >> text:省 25%", time.Second)
	screen.Press("id:provider-cancel")
	screen.WaitForGone("id:provider-dialog", time.Second)
	onNativeUI(t, screen, a, func() {
		a.setDefaultModel(modelChoice{Provider: tokenDanceProvider, ID: "free-chat"})
		a.setToolModel("commit", tokenDanceProvider, "free-chat")
	})
	screen.Press("id:models-tab-tools")
	screen.Press("id:default-model-select")
	screen.WaitFor("id:default-model-select-price-free-chat >> text:免费", time.Second)
	screen.Find("id:default-model-select-price-discount-chat >> text:省 50%")
	screen.Type("id:default-model-select-search", "discount-chat")
	screen.Key("down")
	screen.Key("enter")
	screen.WaitForGone("id:default-model-select-search", time.Second)
	screen.ScrollIntoView("id:tool-commit-model")
	screen.Press("id:tool-commit-model")
	screen.WaitFor("id:tool-commit-model-price-free-chat >> text:免费", time.Second)
	screen.Find("id:tool-commit-model-price-discount-chat >> text:省 50%")
	screen.Key("escape")
	cfg, _, _, err := readProviderConnection(tokenDanceProvider)
	if err != nil || len(cfg.Models) != 2 || cfg.Models[1].Cost.Input != 9 || cfg.Models[1].Cost.Output != 18 {
		t.Fatalf("display prices changed saved dollar costs: %+v, %v", cfg, err)
	}
	onNativeUI(t, screen, a, func() {
		if got := a.defaultModel; got.Provider != tokenDanceProvider || got.ID != "discount-chat" {
			t.Errorf("default model keyboard selection = %+v", got)
		}
	})
}
