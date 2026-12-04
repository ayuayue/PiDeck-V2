//go:build !js && !android && !ios

package workbench

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

func remoteTokenEditorFixture(t *testing.T, token string) (*app, *nsgotest.App) {
	t.Helper()
	t.Setenv("PIDECK_V2_LANG", "zh-CN")
	st, err := newStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st.change(func(c *config) { c.RemoteToken, c.RemoteTokenExpire = token, false })
	var a *app
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(viewkit.Theme())
		a = &app{cx: cx, st: st, cfg: st.config(), toaster: ui.NewToaster(cx), settingsRev: core.NewSignal(cx, 0)}
		a.remote = newRemoteHost(a)
		return core.View{Style: ui.FillRest, Children: []core.Node{a.settingsRemote(), ui.Toasts{Toaster: a.toaster}}}
	}, nsgotest.Size(760, 1500))
	t.Cleanup(configWrites.Wait)
	return a, screen
}

func TestRemoteTokenEditor(t *testing.T) {
	for _, initial := range []string{"", "existing-token"} {
		t.Run(map[bool]string{true: "initial", false: "replace"}[initial == ""], func(t *testing.T) {
			a, screen := remoteTokenEditorFixture(t, initial)
			screen.Press("id:remote-token-edit")
			if got := screen.Find("id:remote-token-input").Text; got != initial {
				t.Fatalf("editor starts with %q, want current token", got)
			}
			screen.Clear("id:remote-token-input")
			screen.Type("id:remote-token-input", "unsaved-token")
			input := screen.Find("id:remote-token-input")
			onNativeUI(t, screen, a, func() {
				a.remote.state.Update(func(v remoteView) remoteView { v.Detecting = true; return v })
			})
			after := screen.Find("id:remote-token-input")
			if after.ID != input.ID || after.Text != "unsaved-token" || !after.Focused {
				t.Fatal("remote refresh replaced the editor or lost the draft/focus")
			}
			if a.remote.currentToken() != initial || a.st.config().RemoteToken != initial {
				t.Fatal("typing changed the active or stored token")
			}
			screen.Press("id:remote-token-cancel")
			screen.Press("id:remote-token-edit")
			if screen.Find("id:remote-token-input").Text != initial {
				t.Fatal("cancel retained an unsaved draft")
			}
			screen.Clear("id:remote-token-input")
			screen.Type("id:remote-token-input", "invalid token")
			screen.Press("id:remote-token-save")
			if !strings.Contains(screen.Find("id:remote-token-error").Text, "不能为空") || a.remote.currentToken() != initial {
				t.Fatal("invalid input did not leave the active token unchanged with an error")
			}
			const custom = "manual-token_A.1+/#?=&%"
			screen.Clear("id:remote-token-input")
			screen.Type("id:remote-token-input", custom)
			if initial == "" {
				screen.Submit("id:remote-token-input")
			} else {
				screen.Press("id:remote-token-save")
			}
			if a.remote.currentToken() != custom || a.cfg.RemoteToken != custom || screen.Find("id:remote-token-current").Text != custom {
				t.Fatal("save did not update the active token, app config and display")
			}
			configWrites.Wait()
			reopened, err := newStore(a.st.dir)
			if err != nil {
				t.Fatal(err)
			}
			if reopened.config().RemoteToken != custom {
				t.Fatal("custom token did not survive reopening the store")
			}
			onNativeUI(t, screen, a, func() {
				restarted := newRemoteHost(&app{cx: a.cx, st: reopened, cfg: reopened.config()})
				if restarted.currentToken() != custom {
					t.Error("restarting the remote host lost the custom token")
				}
			})
			if got := a.remote.ensureToken(); got != custom {
				t.Fatal("enabling remote access would replace the custom token")
			}
			link, err := url.Parse(a.remote.link("127.0.0.1"))
			if err != nil || link.Query().Get("token") != custom {
				t.Fatal("connection link did not preserve the custom token")
			}
			screen.Press("id:remote-token-regenerate")
			if a.remote.currentToken() == custom || a.remote.remoteTokenAccepted(custom) {
				t.Fatal("regenerating did not invalidate the custom token")
			}
		})
	}
}

func TestRemoteTokenManualSettingRevokesOldTokens(t *testing.T) {
	a, screen := remoteTokenEditorFixture(t, "old-current")
	onNativeUI(t, screen, a, func() {
		a.remote.mu.Lock()
		a.remote.tokenExpire = true
		a.remote.prevToken, a.remote.prevReplaced = "old-grace", a.remote.now().UnixMilli()
		a.remote.mu.Unlock()
		if !a.remote.setToken("chosen-token") {
			t.Error("valid token was rejected")
		}
	})
	for _, token := range []string{"chosen-token", "old-current", "old-grace"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		if got := a.remote.authorize(rec, req); got != (token == "chosen-token") {
			t.Fatalf("authorization = %v for %q", got, token)
		}
		if rec.Header().Get(remoteTokenHeader) != "" {
			t.Fatal("manual setting disclosed a replacement token to a revoked device")
		}
	}
	if got := a.remote.tokenRotateAt(); got != screen.Clock.Now().Add(remoteTokenTTL).UnixMilli() {
		t.Fatal("manual setting did not reset the optional rotation lifetime")
	}
}

func TestRemoteTokenManualSettingRejectsInvalidInput(t *testing.T) {
	a, screen := remoteTokenEditorFixture(t, "unchanged-token")
	onNativeUI(t, screen, a, func() {
		before := a.st.config()
		for _, token := range []string{"", " ", " leading", "trailing ", "with space", "tab\t", "line\r\n", "null\x00", "delete\x7f", "中文", "é"} {
			if a.remote.setToken(token) {
				t.Errorf("accepted invalid token %q", token)
			}
		}
		if a.remote.currentToken() != before.RemoteToken || a.st.config().RemoteToken != before.RemoteToken || a.cfg.RemoteTokenIssued != before.RemoteTokenIssued {
			t.Error("invalid input changed token or lifetime")
		}
		if !a.remote.setToken(before.RemoteToken) || a.cfg.RemoteTokenIssued != before.RemoteTokenIssued {
			t.Error("saving the same token changed its lifetime")
		}
	})
}
