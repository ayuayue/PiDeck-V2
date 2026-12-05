//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func startFileProjectApp(t *testing.T) (*app, *nsgotest.App, string, string) {
	t.Helper()
	home, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("PIDECK_V2_HOME", home)
	t.Setenv("PIDECK_V2_PI_CONFIG", t.TempDir())
	t.Setenv("PIDECK_V2_LANG", "zh-CN")
	disabled := false
	cfg := config{Version: configVersion, Theme: "light", TelemetryEnabled: &disabled,
		Workspaces: []workspaceCfg{{Path: first, Name: "First"}, {Path: second, Name: "Second"}}}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, project := range []struct{ path, text string }{{first, "first project"}, {second, "second project"}} {
		if err := os.WriteFile(filepath.Join(project.path, "shared.txt"), []byte(project.text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var a *app
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = newApp(cx)
		ws := a.workspaceOf(first)
		s := a.blankSession("file-project-session", ws, "File project")
		a.activeID.Set(s.ID)
		a.activeWS.Set(projectWireKey(ws))
		return core.View{Style: ui.FillRest, Children: []core.Node{
			a.projectMenu(s, core.NewSignal(cx, false)), a.drawerFiles(),
		}}
	}, nsgotest.Size(400, 760))
	t.Cleanup(configWrites.Wait)
	t.Cleanup(sessionDraftWrites.Wait)
	t.Cleanup(a.closeDiag)
	screen.WaitFor("role:button shared.txt", 5*time.Second)
	return a, screen, first, second
}

func TestFileDrawerProjectMenuUsesSelectedRoot(t *testing.T) {
	a, screen, first, second := startFileProjectApp(t)
	screen.Press("id:project-chip")
	screen.WaitFor("role:option Second", 5*time.Second)
	screen.Press("role:option Second")
	screen.WaitForGone("role:option Second", 5*time.Second)
	screen.WaitFor("role:button shared.txt", 5*time.Second)
	if len(screen.Query("text:"+filepath.Base(second))) == 0 {
		t.Errorf("selected project %q, but its name is missing from the file drawer", second)
	}
	screen.Press("role:button shared.txt")
	var file *editorFile
	screen.WaitUntil(5*time.Second, func() bool {
		loaded := false
		screen.Post(func() {
			file = a.editor.activeFile()
			loaded = file != nil && !file.Loading.GetUntracked()
		})
		screen.Settle()
		return loaded
	})
	screen.Post(func() {
		if file.Root != second || file.Path != filepath.Join(second, "shared.txt") || file.Text.GetUntracked() != "second project" || file.Err.GetUntracked() != "" {
			t.Errorf("opened file root=%q path=%q text=%q error=%q; want the selected project's file", file.Root, file.Path, file.Text.GetUntracked(), file.Err.GetUntracked())
		}
		if s := a.active(); s == nil || s.WS != second {
			t.Errorf("selecting a project before the first message did not move the session from %q to %q", first, second)
		}
	})
	screen.Settle()
}

func TestFileDrawerFollowsProjectSelection(t *testing.T) {
	a, screen, first, second := startFileProjectApp(t)
	for _, selected := range []string{second, first} {
		screen.Post(func() {
			ws := a.workspaceOf(selected)
			a.openWorkspaceKey(ws.Target.key() + "|" + ws.Path)
		})
		screen.Settle()
		screen.Post(func() {
			if got := a.files.root.GetUntracked(); got != selected {
				t.Errorf("selected project %q, file tree still watches %q", selected, got)
			}
		})
		screen.Settle()
	}
}

func TestFileTreeDropsPreviousProjectRows(t *testing.T) {
	a, screen, _, second := startFileProjectApp(t)
	screen.Post(func() {
		a.files.watch(second)
		if got := a.files.nodes.GetUntracked(); len(got) != 0 {
			t.Errorf("new project exposes the previous project's rows while loading: %+v", got)
		}
	})
	screen.Settle()
	screen.WaitFor("role:button shared.txt", 5*time.Second)
}

func TestOverviewChangesOpensAllProjectFiles(t *testing.T) {
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	t.Setenv("PIDECK_V2_PI_CONFIG", t.TempDir())
	t.Setenv("PIDECK_V2_LANG", "zh-CN")
	root := t.TempDir()
	for _, name := range []string{"changed.txt", "untouched.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var a *app
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = newApp(cx)
		s := a.makeSession(sessionMeta{ID: "overview-all-files", Cwd: root}, localTarget)
		s.turns.Set([]turn{{Steps: []turnStep{{Tools: []toolRun{{Action: "编辑", Detail: "changed.txt", Added: 1, Status: chat.Completed}}}}}})
		a.files.watch(root)
		a.filesQuery.Set("changed")
		return core.View{Style: ui.FillRest, Children: []core.Node{a.overviewChanges(s), a.drawerFiles()}}
	}, nsgotest.Size(400, 760))
	t.Cleanup(configWrites.Wait)
	t.Cleanup(a.closeDiag)
	screen.WaitFor("id:overview-change-0", 5*time.Second)
	if got := screen.Find("id:overview-changes-all").Props.Label; got != "全部文件" {
		t.Fatalf("overview file action = %q, want 全部文件", got)
	}
	screen.Press("id:overview-changes-all")
	screen.Post(func() {
		if got := a.drawerTab.GetUntracked(); got != "files" {
			t.Errorf("overview action opened %q, want files", got)
		}
		if got := a.filesQuery.GetUntracked(); got != "" {
			t.Errorf("overview action retained the old file filter: %q", got)
		}
	})
	screen.Settle()
	screen.WaitFor("id:files-scroll >> role:button changed.txt", 5*time.Second)
	screen.WaitFor("id:files-scroll >> role:button untouched.txt", 5*time.Second)
}

func TestFileDrawerAlwaysShowsProjectFiles(t *testing.T) {
	a, screen, first, second := startFileProjectApp(t)
	if err := os.WriteFile(filepath.Join(first, "untouched.txt"), []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	screen.Post(func() {
		a.active().turns.Set([]turn{{Steps: []turnStep{{Tools: []toolRun{{Action: "编辑", Detail: "shared.txt", Added: 1, Status: chat.Completed}}}}}})
		a.files.reload()
	})
	screen.Settle()
	screen.WaitFor("role:button untouched.txt", 5*time.Second)
	for _, id := range []string{"files-scope", "files-scope-all", "files-scope-session", "file-session-row"} {
		if screen.Exists("id:" + id) {
			t.Errorf("file drawer still exposes the removed session scope: %s", id)
		}
	}
	for _, id := range []string{"files-hidden", "files-collapse"} {
		if !screen.Enabled("id:" + id) {
			t.Errorf("%s should be available with session changes present", id)
		}
	}
	for _, selected := range []string{second, first} {
		screen.Post(func() {
			a.activeWS.Set(projectWireKey(a.workspaceOf(selected)))
			a.files.watch(selected)
		})
		screen.Settle()
		screen.WaitFor("role:button shared.txt", 5*time.Second)
		if selected == second {
			if screen.Exists("role:button untouched.txt") {
				t.Fatal("file tree kept a previous project's file")
			}
		} else {
			screen.WaitFor("role:button untouched.txt", 5*time.Second)
		}
	}
}
