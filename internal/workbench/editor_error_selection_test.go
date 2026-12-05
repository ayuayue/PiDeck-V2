//go:build !js && !android && !ios

package workbench

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

func TestEditorErrorsCanBeSelected(t *testing.T) {
	t.Run("acp", func(t *testing.T) {
		a, screen := detailsSelectionFixture(t, func(a *app) core.Node {
			cx := a.cx
			a.acpPresetSel = core.NewSignal(cx, "fixture")
			a.acpPresetTab = core.NewSignal(cx, "launch")
			a.acpEditID = core.NewSignal(cx, "fixture")
			a.acpEditName = core.NewSignal(cx, "Fixture preset")
			a.acpEditCommand = core.NewSignal(cx, "")
			a.acpEditArgs = core.NewSignal(cx, "--fixture")
			a.acpEditEnv = core.NewSignal(cx, "FIXTURE_TOKEN=private-draft")
			a.acpEditBypass = core.NewSignal(cx, false)
			a.acpManageBusy = core.NewSignal(cx, false)
			a.acpManageErr = core.NewSignal(cx, "")
			a.acpManager = core.NewSignalFunc(cx, acpManagerSnapshot{
				checked: true, presets: []acpPreset{{ID: "fixture", Name: "Fixture preset", Builtin: true}},
				status: map[string]acpPresetStatus{"fixture": {label: "fixture executable was not found"}},
			}, nil)
			return core.Dynamic(a.acpPresetEditor)
		})
		selectDetailsText(t, a, screen, "acp-preset-status", "text:fixture executable was not found")
		screen.Type("id:acp-preset-name", " draft")
		field := screen.Find("id:acp-preset-name")
		id, draft := field.ID, field.Text
		screen.Press("id:acp-preset-save") // Missing command: validation only, no disk write.
		selectDetailsText(t, a, screen, "acp-preset-error-text", "id:acp-preset-error")
		const failure = "fixture save failed at /fixture/acp/presets.json\nfirst diagnostic line\nsecond diagnostic line\nthird diagnostic line\nlast diagnostic line"
		onNativeUI(t, screen, a, func() { a.acpManageErr.Set(failure) })
		selectDetailsText(t, a, screen, "acp-preset-error-text", "id:acp-preset-error")
		screen.Key("mod+a")
		copied := copyAskSelection(t, screen, a, func(s string) bool { return strings.Contains(s, "last diagnostic line") })
		if copied != failure || strings.Contains(copied, "private-draft") {
			t.Fatalf("ACP error copy = %q; want only complete diagnostic", copied)
		}
		if after := screen.Find("id:acp-preset-name"); after.ID != id || after.Text != draft {
			t.Fatal("copying ACP status/error changed the name draft")
		}
		screen.Press("id:acp-preset-name")
		screen.Key("End")
		screen.Type("id:acp-preset-name", " continued")
		if after := screen.Find("id:acp-preset-name"); after.ID != id || after.Text != draft+" continued" || !after.Focused {
			t.Fatal("ACP draft cannot continue editing after copying")
		}
		screen.Press("id:acp-preset-tab-access")
		screen.Press("id:acp-preset-bypass")
		if !screen.Find("id:acp-preset-bypass").Props.Checked {
			t.Fatal("ACP permission switch click was intercepted")
		}
	})
	t.Run("agent", func(t *testing.T) {
		a, screen := detailsSelectionFixture(t, func(a *app) core.Node {
			cx := a.cx
			a.langRev = core.NewSignal(cx, 0)
			a.agentEditKey = core.NewSignal(cx, "fixture")
			a.agentEditID = core.NewSignal(cx, "")
			a.agentEditName = core.NewSignal(cx, "Agent draft")
			a.agentEditDesc = core.NewSignal(cx, "Description draft")
			a.agentEditPrompt = core.NewSignal(cx, "Private prompt draft")
			a.agentManageErr = core.NewSignal(cx, "fixture agent save failed at /fixture/agents/custom.json\nfirst diagnostic line\nsecond diagnostic line\nlast diagnostic line")
			a.agentWriting = core.NewSignal(cx, false)
			return core.View{Style: ui.FillRest, Children: []core.Node{a.agentFormDialog()}}
		})
		screen.Type("id:agent-field-name", " continued")
		field := screen.Find("id:agent-field-name")
		id, draft := field.ID, field.Text
		selectDetailsText(t, a, screen, "agent-error-text", "id:agent-error")
		screen.Key("mod+a")
		copied := copyAskSelection(t, screen, a, func(s string) bool { return strings.Contains(s, "last diagnostic line") })
		if !strings.Contains(copied, "/fixture/agents/custom.json") || strings.Contains(copied, "Private prompt draft") {
			t.Fatalf("agent error copy lost the path or included the prompt: %q", copied)
		}
		screen.Press("id:agent-field-name")
		screen.Key("End")
		screen.Type("id:agent-field-name", " again")
		if after := screen.Find("id:agent-field-name"); after.ID != id || after.Text != draft+" again" || !after.Focused {
			t.Fatal("agent draft cannot continue editing after copying")
		}
		screen.Press("id:agent-cancel")
		if screen.Exists("id:agent-field-name") {
			t.Fatal("agent cancel no longer closes the form")
		}
	})
}
