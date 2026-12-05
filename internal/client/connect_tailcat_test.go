package client

import (
	"testing"
	"time"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMobileTailcatHomeChoiceWithoutLocalHost(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(map[bool]string{true: "bundled", false: "unsupported"}[enabled], func(t *testing.T) {
			app, a := newTailcatTestApp(t, enabled, nsgotest.Size(320, 568))
			app.Press("id:mobile-tailcat")
			app.Find("id:mobile-tailcat-help")
			if app.Exists("id:mobile-server") || app.Exists("id:mobile-token") || app.Exists("id:mobile-connect") {
				t.Fatal("Tailcat still asks for a manual endpoint or token before pairing")
			}
			if a.local.sequence != 0 || a.usingLocalHost() || a.local.state.GetUntracked().Installed {
				t.Fatal("choosing remote Tailcat started or installed the local host")
			}
			for _, id := range []string{"mobile-scan", "mobile-scan-library", "mobile-paste-connect"} {
				if app.Find("id:"+id).Props.Disabled == enabled {
					t.Fatalf("%s did not reflect forwarding availability", id)
				}
			}
			if !enabled {
				app.Find("text:" + tailcatUnavailableText())
			}
			app.Press("id:mobile-tailcat-back")
			app.Find("id:mobile-server")
			app.Find("id:mobile-token")
		})
	}
}

func TestMobileTailcatHomeCancelAndChangeMethod(t *testing.T) {
	app, a := newTailcatTestApp(t, true)
	app.Press("id:mobile-tailcat")
	app.Clipboard = tailcatTestLink(t, tailcatTestPairing())
	app.Press("id:mobile-paste-connect")
	app.Find("id:mobile-connect-cancel")
	app.Press("id:mobile-connect-cancel")
	sequence := a.local.sequence
	app.Advance(35 * time.Second)
	if a.busy.GetUntracked() || a.tailcat.owned || a.local.sequence != sequence {
		t.Fatal("canceled home connection restarted")
	}
	app.Press("id:mobile-tailcat-back")
	if a.tailcat.selected.GetUntracked() || a.server.GetUntracked() != "" || a.token.GetUntracked() != "" || a.tailcat.saved != "" {
		t.Fatal("changing method retained Tailcat credentials in the manual fields")
	}
}

func TestMobileTailcatLocalHostSwitchRestoresPairing(t *testing.T) {
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	account := tailcatSecretAccount(tailcatTestPairing())
	var a *mobileApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = newMobileApp(cx)
		return a.localHostBar(cx)
	})
	app.Post(func() {
		a.server.Set("Tailcat")
		a.tailcat.saved = account
		a.tailcat.selected.Set(true)
	})
	app.Settle()
	app.Press("id:mobile-host-local")
	if !a.usingLocalHost() || a.tailcat.saved != "" || a.tailcat.selected.GetUntracked() {
		t.Fatal("local host retained the active remote Tailcat target")
	}
	app.Post(func() {
		a.server.Set("http://127.0.0.1:18789")
		a.token.Set("local-process-token")
	})
	app.Settle()
	app.Press("id:mobile-host-remote")
	if a.usingLocalHost() || a.tailcat.saved != account || !a.tailcat.selected.GetUntracked() || a.server.GetUntracked() != "Tailcat" || a.token.GetUntracked() != "" {
		t.Fatal("returning to remote did not restore the independent Tailcat pairing form")
	}
}

// Forwarding is mocked at the native boundary; all authenticated HTTP work and
// the project/session/composer UI use the same path as an ordinary connection.
func TestMobileTailcatHomeToDesktopSession(t *testing.T) {
	for _, entry := range []string{"scan", "paste"} {
		t.Run(entry, func(t *testing.T) {
			t.Setenv("PIDECK_V2_HOME", t.TempDir())
			desk := newComposerDesktop(t, remotewire.Session{ID: "s1", Title: "电脑上的会话", Updated: time.Now().UnixMilli()})
			pairing := tailcatTestPairing()
			pairing.Token = desk.token
			link := tailcatTestLink(t, pairing)
			var a *mobileApp
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a = newMobileApp(cx)
				a.tailcat.enabled = true
				return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{a.localRuntimeBridge(), a.view()}}
			}, nsgotest.ManualFrames(), nsgotest.Size(1000, 900), nsgotest.Secrets(map[string]string{}),
				nsgotest.Environment(core.Environment{Camera: true, ScanCode: true}))
			t.Cleanup(func() { app.Post(a.disconnect); app.Settle() })
			app.Press("id:mobile-tailcat")
			if entry == "scan" {
				app.ScanCode = func(nsgotest.CodeScan) (*core.ScannedCode, error) { return &core.ScannedCode{Text: link}, nil }
				app.Press("id:mobile-scan")
			} else {
				app.Clipboard = link
				app.Press("id:mobile-paste-connect")
			}
			if tailcatRequestAction(t, a) != "tailcat_connect" || a.usingLocalHost() || a.local.state.GetUntracked().Installed {
				t.Fatal("home pairing depended on an installed Linux host")
			}
			emitTailcatStatus(t, app, tailcatReadyStatus(a, desk.server.URL))
			app.WaitFor("id:mobile-session", 5*time.Second)
			if projects := a.state.GetUntracked().Projects; len(projects) != 1 || projects[0].Name != "电脑项目" {
				t.Fatalf("desktop projects were not loaded: %+v", projects)
			}
			app.Press("id:mobile-session")
			app.WaitFor("text:先前的回复", 5*time.Second)
			app.WaitUntil(5*time.Second, func() bool { return a.options.GetUntracked().Model == "m1" })
			app.Type("id:mobile-draft", "来自 Tailcat 的消息")
			app.Advance(200 * time.Millisecond)
			app.Press("id:mobile-send")
			app.WaitUntil(5*time.Second, func() bool { return len(desk.sentPrompts()) == 1 })
			if desk.sentPrompts()[0] != "来自 Tailcat 的消息" || a.client.base != desk.server.URL || a.client.source != link {
				t.Fatal("session did not use the authenticated desktop transport")
			}
			app.Post(a.disconnect)
			app.Settle()
			app.Find("id:mobile-tailcat-help")
			app.WaitUntil(5*time.Second, func() bool { return len(loadMobileSaved(a.cx).Recent) == 1 })
			app.Press("id:mobile-recent")
			app.WaitUntil(5*time.Second, func() bool { return a.tailcat.owned })
			// The previous stop is acknowledged before the new request starts.
			emitTailcatStatus(t, app, localRuntimeStatus{RequestID: a.local.inflight})
			emitTailcatStatus(t, app, tailcatReadyStatus(a, desk.server.URL))
			app.WaitUntil(5*time.Second, func() bool { return a.connected.GetUntracked() })
			if a.usingLocalHost() || a.err.GetUntracked() != "" {
				t.Fatal(apptext.T("Tailcat 连接失败，请重新连接。"))
			}
		})
	}
}
