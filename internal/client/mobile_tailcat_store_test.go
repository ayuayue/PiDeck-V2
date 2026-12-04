package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func tailcatStoredLink(app *nsgotest.App, account string) string {
	for item, value := range app.Secrets.Items() {
		if item.Account == account {
			return value
		}
	}
	return ""
}

func TestMobileTailcatRotatedPairingUsesSecureStore(t *testing.T) {
	app, a := newTailcatTestApp(t, true)
	pairing := tailcatTestPairing()
	account := tailcatSecretAccount(pairing)
	originalToken := pairing.Token
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/ping":
			if r.Header.Get("Authorization") != "Bearer "+originalToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set(remotewire.TokenHeader, "initial-rotated-fixture")
			json.NewEncoder(w).Encode(remotePing{Host: "Tailcat desk"})
		case "/api/state":
			auth := r.Header.Get("Authorization")
			if auth != "Bearer initial-rotated-fixture" && auth != "Bearer later-rotated-fixture" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			json.NewEncoder(w).Encode(remotewire.Snapshot{Host: "Tailcat desk"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	a.connectScanned(tailcatTestLink(t, pairing))
	emitTailcatStatus(t, app, tailcatReadyStatus(a, server.URL))
	app.WaitUntil(5*time.Second, func() bool {
		return a.connected.GetUntracked() && loadMobileSaved(a.cx).Tailcat == account
	})
	pairing.Token = "initial-rotated-fixture"
	if a.server.GetUntracked() != tailcatTestLink(t, pairing) || tailcatStoredLink(app, account) != tailcatTestLink(t, pairing) {
		t.Fatal("the initial HTTP token rotation was not applied to the original pairing")
	}
	client := a.client
	pairing.Token = "later-rotated-fixture"
	header := make(http.Header)
	header.Set(remotewire.TokenHeader, pairing.Token)
	client.rotate(&http.Response{Header: header})
	app.WaitUntil(5*time.Second, func() bool {
		return a.token.GetUntracked() == pairing.Token && tailcatStoredLink(app, account) == tailcatTestLink(t, pairing)
	})
	if a.client.source != tailcatTestLink(t, pairing) || len(a.recent.GetUntracked()) != 1 || len(app.Secrets.Items()) != 1 {
		t.Fatal("rotation changed the tunnel identity or duplicated recent credentials")
	}
	saved := loadMobileSaved(a.cx)
	if saved.Server != "" || saved.Token != "" || saved.Tailcat != account || len(saved.Recent) != 1 || saved.Recent[0].Tailcat != account || saved.Recent[0].Server != "" || saved.Recent[0].Token != "" {
		t.Fatal("ordinary storage retained pairing data instead of a secure reference")
	}
	raw, err := readMobileStore(a.cx)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{pairing.Address, pairing.Token, "tailcat-fixture-token", "initial-rotated-fixture", server.URL, "pideck-v2://tailcat?"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("ordinary storage exposed pairing credentials or the ephemeral endpoint")
		}
	}
	header.Set(remotewire.TokenHeader, "invalid token")
	client.rotate(&http.Response{Header: header})
	app.Settle()
	if client.currentToken() != pairing.Token || a.token.GetUntracked() != pairing.Token {
		t.Fatal("an invalid issued token broke the canonical pairing")
	}
	app.Post(func() {
		a.disconnect()
		header.Set(remotewire.TokenHeader, "stale-fixture-token")
		client.rotate(&http.Response{Header: header})
	})
	app.Settle()
	if tailcatStoredLink(app, account) != tailcatTestLink(t, pairing) || a.token.GetUntracked() != pairing.Token {
		t.Fatal("a disconnected client's callback replaced the saved pairing")
	}
}

func TestMobileTailcatRecentReconnectStartsTunnel(t *testing.T) {
	pairing := tailcatTestPairing()
	account := tailcatSecretAccount(pairing)
	link := tailcatTestLink(t, pairing)
	app, a := newTailcatTestApp(t, true, nsgotest.Secrets(map[string]string{account: link}))
	a.recent.Set([]mobileRecent{{Tailcat: account, Name: "Tailcat desk"}})
	app.Settle()
	app.ScrollIntoView("id:mobile-recent")
	app.Press("id:mobile-recent")
	app.WaitUntil(5*time.Second, func() bool { return a.tailcat.owned })
	if a.tailcat.pairing != pairing || a.client != nil || tailcatRequestAction(t, a) != "tailcat_connect" {
		t.Fatal("recent reconnect did not restore the original pairing before starting a new tunnel")
	}
	server := newTestHTTPServer(t, pairing.Token, remotewire.Snapshot{Host: "Tailcat desk"}, remotewire.Transcript{})
	defer server.Close()
	emitTailcatStatus(t, app, tailcatReadyStatus(a, server.URL))
	app.WaitUntil(5*time.Second, func() bool { return a.connected.GetUntracked() })
	if a.client.base != server.URL || a.client.source != link || len(a.recent.GetUntracked()) != 1 {
		t.Fatal("recent reconnect reused an endpoint or duplicated the pairing")
	}
}

func TestMobileTailcatSavedReferenceResumesThroughConnect(t *testing.T) {
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	pairing := tailcatTestPairing()
	account := tailcatSecretAccount(pairing)
	if err := saveMobileSaved(nil, mobileSaved{Tailcat: account, Recent: []mobileRecent{{Tailcat: account, Name: "Tailcat desk"}}}); err != nil {
		t.Fatal(err)
	}
	var a *mobileApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = newMobileApp(cx)
		a.tailcat.enabled = true
		return a.localRuntimeBridge()
	}, nsgotest.ManualFrames(), nsgotest.Secrets(map[string]string{account: tailcatTestLink(t, pairing)}))
	t.Cleanup(func() { app.Post(a.disconnect); app.Settle() })
	a.connect()
	app.WaitUntil(5*time.Second, func() bool { return a.tailcat.owned })
	if a.tailcat.pairing != pairing || a.server.GetUntracked() != tailcatTestLink(t, pairing) || tailcatRequestAction(t, a) != "tailcat_connect" {
		t.Fatal("the saved reference did not resume using its original pairing")
	}
}

func TestMobileTailcatRecentCredentialFailure(t *testing.T) {
	for _, failure := range []string{"missing", "corrupt", "different target", "unsupported"} {
		t.Run(failure, func(t *testing.T) {
			pairing := tailcatTestPairing()
			account := tailcatSecretAccount(pairing)
			values := map[string]string{}
			switch failure {
			case "corrupt":
				values[account] = "invalid pairing fixture"
			case "different target":
				pairing.Address += "B"
				values[account] = tailcatTestLink(t, pairing)
			case "unsupported":
				values[account] = tailcatTestLink(t, pairing)
			}
			app, a := newTailcatTestApp(t, failure != "unsupported", nsgotest.Secrets(values))
			a.reconnectRecent(mobileRecent{Tailcat: account})
			app.WaitUntil(5*time.Second, func() bool { return !a.busy.GetUntracked() })
			want := apptext.T("Tailcat 配对凭据不可用，请重新扫码。")
			if failure == "unsupported" {
				want = tailcatUnavailableText()
			}
			if a.tailcat.owned || a.local.sequence != 0 || a.err.GetUntracked() != want {
				t.Fatal("missing, mismatched or unsupported credentials dispatched native work")
			}
		})
	}
}

func TestMobileTailcatSecretRestoreCancelsOnTargetChange(t *testing.T) {
	for _, cancel := range []string{"target", "disconnect", "local"} {
		t.Run(cancel, func(t *testing.T) {
			pairing := tailcatTestPairing()
			account := tailcatSecretAccount(pairing)
			app, a := newTailcatTestApp(t, true, nsgotest.Secrets(map[string]string{account: tailcatTestLink(t, pairing)}))
			var canceled bool
			app.Post(func() {
				a.reconnectRecent(mobileRecent{Tailcat: account})
				ctx := a.tailcat.ctx
				switch cancel {
				case "target":
					a.setConnectionServer("http://another.example:8787")
				case "disconnect":
					a.disconnect()
				case "local":
					a.chooseLocalHost(true)
				}
				canceled = ctx.Err() != nil
			})
			app.Settle()
			if !canceled || a.tailcat.owned || a.busy.GetUntracked() || a.local.sequence != 0 {
				t.Fatal("a stale secret read started a tunnel after its connection was canceled")
			}
		})
	}
}

func TestMobileTailcatStoreBoundaryAndUnavailableSecrets(t *testing.T) {
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	before := mobileSaved{Server: "http://desktop.example:8787", Token: "ordinary-fixture", Language: "en-US"}
	if err := saveMobileSaved(nil, before); err != nil {
		t.Fatal(err)
	}
	pairing := tailcatTestPairing()
	link := tailcatTestLink(t, pairing)
	account := tailcatSecretAccount(pairing)
	for _, unprotected := range []mobileSaved{
		{Server: link, Token: pairing.Token},
		{Recent: []mobileRecent{{Server: link}}},
		{Tailcat: account, Token: pairing.Token},
		{Server: "http://127.0.0.1:45678", Tailcat: account},
		{Tailcat: "invalid-reference"},
	} {
		if saveMobileSaved(nil, unprotected) == nil {
			t.Fatal("ordinary storage accepted unprotected pairing data")
		}
	}
	if _, err := protectTailcatSaved(core.Secrets{}, mobileSaved{Server: link, Token: pairing.Token}); err == nil {
		t.Fatal("an unavailable secure store silently fell back to ordinary storage")
	}
	if !reflect.DeepEqual(loadMobileSaved(nil), before) {
		t.Fatal("failed pairing protection replaced existing ordinary connection data")
	}
}
