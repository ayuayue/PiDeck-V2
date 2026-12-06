//go:build !js && !android && !ios

package workbench

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestProviderSettingsDetailsCanBeSelected(t *testing.T) {
	for _, tab := range []string{"connection", "models", "usage"} {
		t.Run(tab, func(t *testing.T) {
			a, screen := startNativeSettingsApp(t)
			onNativeUI(t, screen, a, func() {
				a.openProviderDialog("fixture")
				a.selectProviderTab(tab)
			})
			screen.WaitUntil(5*time.Second, func() bool {
				var loaded bool
				onNativeUI(t, screen, a, func() {
					h := a.providerManagerState()
					loaded = !h.loading.GetUntracked() && (tab != "usage" || h.usage != nil)
				})
				return loaded
			})
			const secret = "PROVIDER_SELECTION_PRIVATE_DRAFT"
			const modelID = "fixture-chat/provider-model-version-2026-12-06:preview-full-identifier"
			var targets []struct{ area, text string }
			var field string
			onNativeUI(t, screen, a, func() {
				a.providerKeySig.Set(secret)
				h := a.providerManagerState()
				switch tab {
				case "connection":
					h.problem.Set("保存供应商配置失败：/fixture/models.json\n请检查目录写入权限\n完整错误的最后一行")
					a.providerTest.Set("连接测试失败：/fixture/provider.log")
					targets = []struct{ area, text string }{{"provider-error-text", h.problem.GetUntracked()}, {"provider-connection-test-text", a.providerTest.GetUntracked()}}
					field = "provider-base"
				case "models":
					a.providerModels[0].ID = modelID
					a.providerModelsRev.Update(func(n int) int { return n + 1 })
					a.providerTest.Set("模型测试结果：fixture-chat 请求失败\n详细信息的最后一行")
					a.providerFetchError.Set("获取模型列表失败：/fixture/catalog.json\n获取错误的最后一行")
					targets = []struct{ area, text string }{{"provider-model-results-text", a.providerTest.GetUntracked()}, {"provider-model-results-text", a.providerFetchError.GetUntracked()}, {"provider-model-identity-text-" + modelTestToken(modelID), modelID}}
					field = "provider-model-filter"
				case "usage":
					f := h.usage
					f.result.Set("用量查询结果：剩余 12.34 USD\n结果的最后一行")
					f.problem.Set("用量查询失败：/fixture/usage.json\n用量错误的最后一行")
					targets = []struct{ area, text string }{{"provider-usage-result-text", f.result.GetUntracked()}, {"provider-usage-result-text", f.problem.GetUntracked()}}
					field = "provider-usage-baseUrl"
				}
			})
			screen.ScrollIntoView("id:" + field)
			screen.Type("id:"+field, "fixture")
			input := screen.Find("id:" + field)
			fieldID, draft := input.ID, input.Text
			for _, target := range targets {
				t.Logf("selecting %s", target.area)
				selector := "id:" + target.area + " >> text:" + target.text
				screen.ScrollIntoView(selector)
				selectDetailsText(t, a, screen, target.area, selector)
				if nsgotest.Target() != "" {
					screen.Key("mod+a")
				}
				copied := copyAskSelection(t, screen, a, func(text string) bool { return strings.Contains(text, target.text) })
				if !strings.Contains(copied, target.text) || strings.Contains(copied, secret) {
					t.Fatalf("copy lost complete details or included the key draft: %q", copied)
				}
			}
			switch tab {
			case "connection":
				screen.ScrollIntoView("id:provider-advanced")
				screen.Press("id:provider-advanced")
				screen.Find("id:provider-headers")
			case "usage":
				var enabled bool
				onNativeUI(t, screen, a, func() { enabled = a.providerManagerState().usage.enabled.GetUntracked() })
				screen.ScrollIntoView("id:provider-usage-enabled")
				screen.Press("id:provider-usage-enabled")
				onNativeUI(t, screen, a, func() {
					if a.providerManagerState().usage.enabled.GetUntracked() == enabled {
						t.Error("usage checkbox no longer changes the enabled state")
					}
				})
			case "models":
				onNativeUI(t, screen, a, func() {
					if len(a.providerManagerState().selectedModels.GetUntracked()) != 0 {
						t.Error("copying model details unexpectedly selected the model")
					}
				})
				screen.ScrollIntoView("id:provider-model-select-" + modelTestToken(modelID))
				screen.Press("id:provider-model-select-" + modelTestToken(modelID))
				onNativeUI(t, screen, a, func() {
					if !a.providerManagerState().selectedModels.GetUntracked()[modelID] {
						t.Error("model checkbox no longer selects the model")
					}
				})
			}
			screen.ScrollIntoView("id:" + field)
			screen.Press("id:" + field)
			screen.Key("end")
			screen.Type("id:"+field, "-continued")
			input = screen.Find("id:" + field)
			if input.ID != fieldID || input.Text != draft+"-continued" || !input.Focused {
				t.Fatal("selecting details replaced the field, changed its draft, or prevented continued editing")
			}
		})
	}
}
