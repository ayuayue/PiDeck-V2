//go:build !js && !android && !ios

package workbench

import (
	"strings"
	"testing"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// Render only the selected settings component: no probing, subprocesses or servers.
func detailsSelectionFixture(t *testing.T, content func(*app) core.Node) (*app, *nsgotest.App) {
	t.Helper()
	previous := apptext.CurrentLanguage()
	apptext.SetLanguage(apptext.LangZhCN)
	t.Cleanup(func() { apptext.SetLanguage(previous) })
	var a *app
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(viewkit.Theme())
		a = &app{cx: cx, settingsRev: core.NewSignal(cx, 0), piUpdate: core.NewSignal(cx, piUpdateState{}),
			env: core.NewSignalFunc(cx, envInfo{PiPath: "/fixture/runtime/pi", PiError: "fixture runtime probe failed", Probed: true}, nil),
			plugins: core.NewSignalFunc(cx, []plugin{{ID: "fixture", Name: "Fixture plugin", Version: "1.2.3", Description: "Plugin description to copy",
				Warnings: []string{"fixture warning to copy"}, Commands: []pluginCommand{{Title: "Fixture command", Group: "Fixture group"}}}}, nil),
			pluginArchive: core.NewSignalFunc(cx, pluginArchiveSnapshot{}, nil),
			mcpServers:    core.NewSignalFunc(cx, []mcpServer{{Name: "fixture-server", Scope: "global", Transport: "stdio", State: "failed", Enabled: true, Error: "fixture server connection failed"}}, nil),
			mcpBusy:       core.NewSignal(cx, false), mcpErr: core.NewSignal(cx, "fixture MCP list failed\nfirst diagnostic line\nsecond diagnostic line\nthird diagnostic line\nlast diagnostic line"),
			mcpAddOpen: core.NewSignal(cx, false), mcpAddBusy: core.NewSignal(cx, false), mcpAddErr: core.NewSignal(cx, ""),
			mcpName: core.NewSignal(cx, ""), mcpURL: core.NewSignal(cx, ""), mcpCommand: core.NewSignal(cx, ""), mcpDesc: core.NewSignal(cx, ""), mcpLocal: core.NewSignal(cx, false),
			activeWS: core.NewSignal(cx, ""), activeID: core.NewSignal(cx, ""), workspaces: core.NewSignalFunc(cx, []*workspace(nil), nil),
		}
		return core.View{Style: ui.FillRest.Merge(core.Style{Padding: core.All(20), FontFamily: cx.Theme().Sans}), Children: []core.Node{content(a)}}
	}, nsgotest.Size(1000, 760), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	return a, screen
}

func selectDetailsText(t *testing.T, a *app, screen *nsgotest.App, area, selector string) string {
	t.Helper()
	if !screen.Find("id:" + area).Props.SelectionArea {
		t.Fatalf("%s is not selectable", area)
	}
	text := screen.Find(selector).Text
	if nsgotest.Target() == "" {
		screen.SelectText("id:"+area, core.Bounds{Size: screen.Find("id:" + area).Bounds().Size})
	} else {
		screen.DragAt(selector, core.Point{X: 1, Y: 6}, core.Point{X: 90, Y: 0})
	}
	matches := func(copied string) bool {
		if nsgotest.Target() == "" {
			return strings.Contains(copied, text)
		}
		return copied != "" && strings.Contains(text, copied)
	}
	copied := copyAskSelection(t, screen, a, matches)
	if !matches(copied) {
		t.Fatalf("drag selection copied %q, want part of %q", copied, text)
	}
	return copied
}

func TestSettingsDetailsCanBeSelected(t *testing.T) {
	t.Run("runtime", func(t *testing.T) {
		a, screen := detailsSelectionFixture(t, (*app).settingsPiRuntime)
		screen.Press("id:pi-change")
		screen.Type("id:pi-executable", "draft-path")
		before := screen.Find("id:pi-executable")
		id, draft := before.ID, before.Text
		selectDetailsText(t, a, screen, "pi-runtime-details", "id:pi-path")
		selectDetailsText(t, a, screen, "pi-runtime-details", "id:pi-error")
		if after := screen.Find("id:pi-executable"); after.ID != id || after.Text != draft {
			t.Fatal("selecting runtime details changed the program draft")
		}
		screen.Press("id:pi-executable")
		screen.Key("End")
		screen.Type("id:pi-executable", "-continued")
		if after := screen.Find("id:pi-executable"); after.ID != id || after.Text != draft+"-continued" || !after.Focused {
			t.Fatal("runtime draft cannot continue editing after selection")
		}
		screen.Press("id:pi-cancel")
		if screen.Exists("id:pi-executable") {
			t.Fatal("runtime cancel no longer works")
		}
	})
	t.Run("plugin", func(t *testing.T) {
		a, screen := detailsSelectionFixture(t, (*app).settingsAddons)
		for _, text := range []string{"Plugin description to copy", "fixture warning to copy", "Fixture command"} {
			selectDetailsText(t, a, screen, "plugin-details-fixture", "text:"+text)
		}
		var revision int
		onNativeUI(t, screen, a, func() { revision = a.settingsRev.GetUntracked() })
		if revision != 0 {
			t.Fatal("selecting plugin metadata triggered a setting change")
		}
		screen.Press("id:plugin-toggle-fixture")
		onNativeUI(t, screen, a, func() {
			if a.settingsRev.GetUntracked() != revision+1 {
				t.Error("plugin toggle did not receive its click")
			}
		})
	})
	t.Run("mcp", func(t *testing.T) {
		a, screen := detailsSelectionFixture(t, func(a *app) core.Node {
			return core.View{Style: ui.FillRest, Children: []core.Node{a.settingsMCP(), a.mcpDialog()}}
		})
		selectDetailsText(t, a, screen, "mcp-server-details-fixture-server", "text:fixture server connection failed")
		selectDetailsText(t, a, screen, "mcp-list-error", "text:fixture MCP list failed")
		if screen.Find("text:fixture MCP list failed").MaxLines != 0 {
			t.Fatal("MCP list error is truncated")
		}
		screen.Key("mod+a")
		copied := copyAskSelection(t, screen, a, func(s string) bool { return strings.Contains(s, "last diagnostic line") })
		if !strings.Contains(copied, "fixture MCP list failed") || !strings.Contains(copied, "last diagnostic line") {
			t.Fatalf("MCP list error copy lost lines: %q", copied)
		}
		screen.Press("id:mcp-add")
		screen.Type("id:mcp-name", "keep-name")
		screen.Type("id:mcp-command", "keep-command")
		field := screen.Find("id:mcp-command")
		id, draft := field.ID, field.Text
		onNativeUI(t, screen, a, func() { a.mcpAddErr.Set("fixture add failed; inspect this command") })
		selectDetailsText(t, a, screen, "mcp-add-error", "id:mcp-error")
		if after := screen.Find("id:mcp-command"); after.ID != id || after.Text != draft {
			t.Fatal("error selection changed MCP command draft")
		}
		screen.Press("id:mcp-cancel")
		if screen.Exists("id:mcp-name") {
			t.Fatal("MCP cancel no longer works")
		}
	})
	t.Run("process", func(t *testing.T) {
		p := procInfo{Kind: "shell", ID: "fixture", Name: "Fixture process", PID: 12345, State: "运行中", CanStop: true,
			Detail: "/fixture/process/project", Stderr: "Authorization: Bearer fixture-secret-value"}
		a, screen := detailsSelectionFixture(t, func(a *app) core.Node {
			b := a.newDiagProcessBrowser(a.cx)
			rows := diagProcs{p}
			a.diagProcs = core.NewSignal(a.cx, &rows)
			return b.row(a.cx, func() procInfo { return p })
		})
		screen.Press("id:diag-process-details-shell-fixture")
		selectDetailsText(t, a, screen, "diag-process-text-shell-fixture", "id:diag-process-content-shell-fixture")
		screen.Key("mod+a")
		copied := copyAskSelection(t, screen, a, func(s string) bool {
			return strings.Contains(s, "PID 12345") && strings.Contains(s, "/fixture/process/project")
		})
		if copied != diagProcessText(p) || strings.Contains(copied, "fixture-secret-value") {
			t.Fatalf("process selection lost details or bypassed redaction: %q", copied)
		}
		screen.Press("id:diag-process-select-shell-fixture")
		if !screen.Find("id:diag-process-select-shell-fixture").Props.Checked {
			t.Fatal("process checkbox click was intercepted")
		}
		screen.Press("id:diag-process-details-shell-fixture")
		if screen.Exists("id:diag-process-text-shell-fixture") {
			t.Fatal("process details cannot collapse")
		}
	})
}
