//go:build !js && !android && !ios

package workbench

// Checks the tab bar's right-click menu: closing the others and all.

import (
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/apptext"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestTabMenuTranslations(t *testing.T) {
	for _, key := range []string{"固定标签页", "取消固定", "关闭标签页", "关闭多个标签", "关闭其他标签", "关闭左侧标签", "关闭右侧标签", "关闭非活动标签", "关闭本项目的标签", "关闭其他项目的标签", "管理标签页", "关闭全部标签"} {
		if apptext.Catalogs[apptext.LangEnUS][key] == "" || apptext.Catalogs[apptext.LangZhTW][key] == "" {
			t.Fatalf("%q has no en-US or zh-TW translation", key)
		}
	}
}

func TestTabMenu(t *testing.T) {
	if testing.Short() || nsgotest.Target() != "" {
		t.Skip("driven headless; a platform run is for pixels")
	}
	app := startApp(t, workspaceWith(t), 1320, 860)
	appReady(app)
	app.Key("mod+n")
	app.Key("mod+n")
	app.WaitUntil(10*time.Second, func() bool { return len(app.Query("id:tab")) == 3 })
	openMenu(t, app, "id:tab >> nth=0", "关闭多个标签")
	app.Press("id:session-close-tabs-menu")
	app.WaitFor("text:关闭其他标签", 5*time.Second)
	app.Press("text:关闭其他标签")
	app.WaitUntil(10*time.Second, func() bool { return len(app.Query("id:tab")) == 1 })
	openMenu(t, app, "id:tab >> nth=0", "关闭多个标签")
	app.Press("id:session-close-tabs-menu")
	app.WaitFor("text:关闭全部标签", 5*time.Second)
	app.Press("text:关闭全部标签")
	app.WaitUntil(10*time.Second, func() bool { return len(app.Query("id:tab")) == 0 })
}

// TestCloseTabsLeft closes everything to the left of the asking tab.
func TestCloseTabsLeft(t *testing.T) {
	project := t.TempDir()
	built, screen := railFixture(t, project)
	waitProjects(t, screen, 1)
	ids := []string{"tab-a", "tab-b", "tab-c", "tab-d"}
	screen.Post(func() {
		ws := built.workspaceOf(project)
		var list []*session
		for _, id := range ids {
			list = append(list, built.blankSession(id, ws, id))
			built.addTab(id)
		}
		ws.Sessions.Set(list)
		built.selectSession(built.byID["tab-c"])
	})
	screen.Settle()
	if got := strings.Join(built.tabs.GetUntracked(), ","); got != "tab-a,tab-b,tab-c,tab-d" {
		t.Fatalf("tabs before closing = %q, want the four in order", got)
	}
	screen.Post(func() { built.closeTabsLeft("tab-c") })
	screen.Settle()
	if got := strings.Join(built.tabs.GetUntracked(), ","); got != "tab-c,tab-d" {
		t.Fatalf("after closeTabsLeft(tab-c) = %q, want tab-c,tab-d", got)
	}
}

func TestCloseInactiveTabsKeepsRunningSessions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		active string
		mixed  bool
		single bool
	}{
		{name: "selected idle tab", active: "idle", mixed: true},
		{name: "selected running tab", active: "running", mixed: true},
		{name: "all idle tabs", active: "idle"},
		{name: "single idle tab", active: "idle", single: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			built, screen := railFixture(t, project)
			waitProjects(t, screen, 1)
			ids := []string{"idle"}
			if tc.mixed {
				ids = append(ids, "running", "waiting", "compacting", "failed")
			} else if !tc.single {
				ids = append(ids, "cold")
			}
			screen.Post(func() {
				ws := built.workspaceOf(project)
				var list []*session
				for _, id := range ids {
					s := built.blankSession(id, ws, id)
					s.loaded.Set(true)
					switch id {
					case "idle":
						s.readySig.Set(true)
					case "running":
						s.readySig.Set(true)
						s.status.Set(statusRunning)
						s.turns.Set([]turn{{ID: id, Status: chat.Running}})
						s.runningSig.Set(true)
					case "waiting":
						s.readySig.Set(true)
						s.status.Set(statusWaiting)
						s.turns.Set([]turn{{ID: id, Status: chat.Waiting}})
						s.runningSig.Set(true)
					case "compacting":
						s.readySig.Set(true)
						s.status.Set(statusWaiting)
					case "failed":
						s.status.Set(statusFailed)
						s.turns.Set([]turn{{ID: id, Status: chat.Failed}})
					}
					list = append(list, s)
					built.addTab(id)
				}
				ws.Sessions.Set(list)
				built.selectSession(built.byID[tc.active])
			})
			screen.Settle()
			openMenu(t, screen, "id:tab >> nth=0", "关闭多个标签")
			screen.Press("id:session-close-tabs-menu")
			screen.WaitFor("text:关闭非活动标签", 5*time.Second)
			screen.Press("text:关闭非活动标签")
			screen.Settle()
			want := ""
			if tc.mixed {
				want = "running,waiting,compacting"
			}
			if got := strings.Join(built.tabs.GetUntracked(), ","); got != want {
				t.Fatalf("after close inactive tabs = %q, want %q", got, want)
			}
			wantActive := ""
			if tc.mixed {
				wantActive = "running"
			}
			if got := built.activeID.GetUntracked(); got != wantActive {
				t.Errorf("selected tab = %q, want %q", got, wantActive)
			}
			for _, id := range ids {
				if built.byID[id] == nil {
					t.Errorf("closing the tab removed session %q", id)
				}
			}
		})
	}
}

// TestCloseProjectTabs closes by project: the tabs of the asking tab's
// project, then the tabs of every project but its own.
func TestCloseProjectTabs(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	built, screen := railFixture(t, first, second)
	waitProjects(t, screen, 2)
	screen.Post(func() {
		for _, p := range []struct {
			dir string
			ids []string
		}{{first, []string{"a1", "a2"}}, {second, []string{"b1", "b2"}}} {
			ws := built.workspaceOf(p.dir)
			var list []*session
			for _, id := range p.ids {
				list = append(list, built.blankSession(id, ws, id))
				built.addTab(id)
			}
			ws.Sessions.Set(list)
		}
		built.selectSession(built.byID["a1"])
	})
	screen.Settle()
	if screen.Exists("id:tabs-menu") {
		t.Fatal("the tab bar still shows its standalone batch menu")
	}
	openMenu(t, screen, "id:tab >> nth=0", "会话管理…")
	screen.Press("id:session-close-tabs-menu")
	screen.WaitFor("text:关闭本项目的标签", 5*time.Second)
	screen.Key("escape")
	screen.Settle()
	screen.Post(func() { built.closeProjectTabs("b1", true) })
	screen.Settle()
	if got := strings.Join(built.tabs.GetUntracked(), ","); got != "b1,b2" {
		t.Fatalf("after closing other projects' tabs = %q, want b1,b2", got)
	}
	screen.Post(func() { built.closeProjectTabs("b2", false) })
	screen.Settle()
	if got := built.tabs.GetUntracked(); len(got) != 0 {
		t.Fatalf("after closing this project's tabs = %v, want none", got)
	}
}

// TestReopenTab brings back the last closed session tab.
func TestReopenTab(t *testing.T) {
	if testing.Short() || nsgotest.Target() != "" {
		t.Skip("driven headless; a platform run is for pixels")
	}
	t.Setenv("PIDECK_V2_HOME", editorWorkspace(t))
	app := startApp(t, workspaceWith(t), 1320, 860)
	appReady(app)
	app.Key("mod+n")
	app.Key("mod+n")
	app.WaitUntil(10*time.Second, func() bool { return len(app.Query("id:tab")) == 3 })
	app.Key("mod+w")
	app.WaitUntil(10*time.Second, func() bool { return len(app.Query("id:tab")) == 2 })
	app.Key("mod+alt+t")
	app.WaitUntil(10*time.Second, func() bool { return len(app.Query("id:tab")) == 3 })
}
