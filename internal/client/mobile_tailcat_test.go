package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	qrcode "github.com/skip2/go-qrcode"
)

func tailcatTestPairing() remotewire.TailcatPairing {
	return remotewire.TailcatPairing{Address: "tc" + strings.Repeat("A", 24), Port: 8787, Token: "tailcat-fixture-token"}
}

func tailcatTestLink(t *testing.T, pairing remotewire.TailcatPairing) string {
	t.Helper()
	link, err := remotewire.TailcatLink(pairing)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func newTailcatTestApp(t *testing.T, enabled bool, options ...nsgotest.Option) (*nsgotest.App, *mobileApp) {
	t.Helper()
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	var a *mobileApp
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = newMobileApp(cx)
		a.tailcat.enabled = enabled
		bindRuntimeLinks(a)
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{a.localRuntimeBridge(), a.connectView(cx)}}
	}, append([]nsgotest.Option{nsgotest.ManualFrames(), nsgotest.PendingAlerts(), nsgotest.Size(420, 1000)}, options...)...)
	t.Cleanup(func() { app.Post(a.disconnect); app.Settle() })
	return app, a
}

func emitTailcatStatus(t *testing.T, app *nsgotest.App, status localRuntimeStatus) {
	t.Helper()
	raw, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	app.Emit("id:mobile-runtime-bridge", "onRuntime", []any{string(raw)})
}

func tailcatReadyStatus(a *mobileApp, endpoint string) localRuntimeStatus {
	return localRuntimeStatus{RequestID: a.tailcat.requestID, Tailcat: tailcatRuntimeStatus{
		Available: true, Ready: true, Endpoint: endpoint, Address: a.tailcat.pairing.Address, Port: a.tailcat.pairing.Port,
	}}
}

func tailcatRequestAction(t *testing.T, a *mobileApp) string {
	t.Helper()
	var command struct{ Action string }
	if json.Unmarshal([]byte(a.local.request.GetUntracked()), &command) != nil {
		t.Fatal("missing native request")
	}
	return command.Action
}

func TestMobileTailcatInputDispatch(t *testing.T) {
	for _, entry := range []string{"direct", "camera", "paste", "gallery"} {
		t.Run(entry, func(t *testing.T) {
			app, a := newTailcatTestApp(t, true)
			pairing := tailcatTestPairing()
			link := tailcatTestLink(t, pairing)
			switch entry {
			case "direct":
				app.Type("id:mobile-server", link)
				app.Press("id:mobile-connect-inline")
			case "camera":
				a.connectScanned(link)
			case "paste":
				app.Clipboard = link
				app.Press("id:mobile-paste-connect")
			case "gallery":
				png, err := qrcode.Encode(link, qrcode.Medium, 512)
				if err != nil {
					t.Fatal(err)
				}
				a.useScanned(png)
			}
			app.WaitUntil(5*time.Second, func() bool { return a.tailcat.owned })
			var command struct {
				ID      int
				Action  string
				Content string
			}
			if json.Unmarshal([]byte(a.local.request.GetUntracked()), &command) != nil || command.Action != "tailcat_connect" || command.ID != 1 {
				t.Fatal("pairing did not dispatch the fixed native connect action")
			}
			var content map[string]json.RawMessage
			if json.Unmarshal([]byte(command.Content), &content) != nil || len(content) != 2 || content["address"] == nil || content["port"] == nil || strings.Contains(command.Content, pairing.Token) {
				t.Fatal("native request must contain only address and port")
			}
			if !a.busy.GetUntracked() || a.client != nil || a.server.GetUntracked() != link {
				t.Fatal("connected before native readiness or lost original pairing identity")
			}
		})
	}
}

func TestMobileTailcatUnsupportedAndMalformed(t *testing.T) {
	for _, entry := range []string{"direct", "camera", "paste", "external"} {
		t.Run(entry, func(t *testing.T) {
			app, a := newTailcatTestApp(t, false)
			link := tailcatTestLink(t, tailcatTestPairing())
			switch entry {
			case "direct":
				app.Type("id:mobile-server", link)
				app.Press("id:mobile-connect-inline")
			case "camera":
				a.connectScanned(link)
			case "paste":
				app.Clipboard = link
				app.Press("id:mobile-paste-connect")
			case "external":
				app.OpenLinks(link)
			}
			app.Settle()
			if a.local.sequence != 0 || a.busy.GetUntracked() || a.err.GetUntracked() != tailcatUnavailableText() {
				t.Fatal("unsupported client did not explain support without executing native work")
			}
		})
	}
	app, a := newTailcatTestApp(t, true)
	for _, raw := range []string{
		"pideck-v2://tailcat?v=2&address=tc_invalid&port=8787&token=fixture",
		"pideck-v2://tailcat?command=fixture",
		tailcatTestLink(t, tailcatTestPairing()) + "&token=duplicate",
		"pideck-v2://tailcat?" + strings.Repeat("x", 8192),
	} {
		a.connectScanned(raw)
		app.Settle()
		if a.local.sequence != 0 || a.busy.GetUntracked() || a.err.GetUntracked() == "" {
			t.Fatal("malformed pairing dispatched native work")
		}
	}
}

func TestMobileTailcatExternalLinkConfirmation(t *testing.T) {
	app, a := newTailcatTestApp(t, true)
	link := tailcatTestLink(t, tailcatTestPairing())
	app.OpenLinks(link)
	if len(app.Alerts()) != 1 || a.local.sequence != 0 {
		t.Fatal("external pairing connected before confirmation")
	}
	app.Answer(0)
	app.Settle()
	if a.local.sequence != 0 {
		t.Fatal("declined pairing changed the native request")
	}
	app.OpenLinks(link)
	app.Answer(1)
	app.Settle()
	if tailcatRequestAction(t, a) != "tailcat_connect" {
		t.Fatal("confirmed pairing did not connect")
	}
}

func TestMobileTailcatReadinessAckAndCleanup(t *testing.T) {
	app, a := newTailcatTestApp(t, true)
	pairing := tailcatTestPairing()
	server := newTestHTTPServer(t, pairing.Token, remotewire.Snapshot{Host: "Tailcat desk"}, remotewire.Transcript{})
	defer server.Close()
	link := tailcatTestLink(t, pairing)
	a.connectScanned(link)
	ready := tailcatReadyStatus(a, server.URL)
	ready.RequestID = 0
	emitTailcatStatus(t, app, ready)
	if a.client != nil || a.tailcat.connecting || a.local.request.GetUntracked() == "" {
		t.Fatal("stale readiness was accepted before request acknowledgement")
	}
	ready.RequestID = a.tailcat.requestID
	ready.Tailcat.Address += "B"
	emitTailcatStatus(t, app, ready)
	if a.tailcat.connecting {
		t.Fatal("readiness for a different target was accepted")
	}
	ready.Tailcat.Address = pairing.Address
	emitTailcatStatus(t, app, ready)
	app.WaitUntil(5*time.Second, func() bool { return a.connected.GetUntracked() })
	if a.local.request.GetUntracked() != "" || a.server.GetUntracked() != link || a.client.source != link || a.client.base != server.URL {
		t.Fatal("ack replay or loopback replaced the persistent pairing identity")
	}
	emitTailcatStatus(t, app, localRuntimeStatus{})
	if !a.connected.GetUntracked() {
		t.Fatal("empty bridge remount status disconnected a live tunnel")
	}
	a.local.state.Set(localRuntimeStatus{Available: true, Installed: true})
	a.localRuntimeAction("stop", "")
	if !a.tailcat.owned || !a.connected.GetUntracked() || tailcatRequestAction(t, a) != "stop" {
		t.Fatal("stopping the local host stopped an independent remote tunnel")
	}
	ctx := a.client.ctx
	a.disconnect()
	app.Settle()
	if a.tailcat.owned || a.connected.GetUntracked() || ctx.Err() == nil || tailcatRequestAction(t, a) != "stop" {
		t.Fatal("manual disconnect lost the in-flight local stop or kept the tunnel alive")
	}
	emitTailcatStatus(t, app, localRuntimeStatus{RequestID: a.local.inflight})
	if tailcatRequestAction(t, a) != "tailcat_stop" {
		t.Fatal("owned tunnel stop was overwritten by a concurrent host request")
	}
	emitTailcatStatus(t, app, ready)
	if a.client != nil || a.busy.GetUntracked() {
		t.Fatal("late ready event revived a disconnected target")
	}
}

func TestMobileTailcatRetriesAreBoundedAndCancelable(t *testing.T) {
	for _, stop := range []string{"exhaust", "disconnect", "target", "local"} {
		t.Run(stop, func(t *testing.T) {
			app, a := newTailcatTestApp(t, true)
			a.connectScanned(tailcatTestLink(t, tailcatTestPairing()))
			failed := localRuntimeStatus{RequestID: a.tailcat.requestID, Tailcat: tailcatRuntimeStatus{Available: true, Error: "native fixture details"}}
			emitTailcatStatus(t, app, failed)
			if !a.busy.GetUntracked() || a.tailcat.attempts != 1 {
				t.Fatal("first failure did not schedule bounded backoff")
			}
			switch stop {
			case "disconnect":
				a.disconnect()
			case "target":
				a.setConnectionServer("http://another.example:8787")
			case "local":
				a.chooseLocalHost(true)
			}
			sequence := a.local.sequence
			emitTailcatStatus(t, app, localRuntimeStatus{RequestID: a.local.inflight})
			app.Advance(1500 * time.Millisecond)
			if stop != "exhaust" {
				if a.local.sequence != sequence || a.tailcat.owned || a.busy.GetUntracked() {
					t.Fatal("canceled backoff restarted native work")
				}
				return
			}
			if a.tailcat.attempts != 2 || tailcatRequestAction(t, a) != "tailcat_connect" {
				t.Fatal("second attempt did not start after backoff")
			}
			failed.RequestID = a.tailcat.requestID
			emitTailcatStatus(t, app, failed)
			sequence = a.local.sequence
			app.Advance(35 * time.Second)
			if a.local.sequence != sequence || a.busy.GetUntracked() || a.tailcat.owned || a.err.GetUntracked() != tailcatFailedText() {
				t.Fatal("failure retried forever or exposed native error details")
			}
		})
	}
}

func TestMobileTailcatAuthFailureDoesNotRetry(t *testing.T) {
	app, a := newTailcatTestApp(t, true)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	a.connectScanned(tailcatTestLink(t, tailcatTestPairing()))
	emitTailcatStatus(t, app, tailcatReadyStatus(a, server.URL))
	app.WaitUntil(5*time.Second, func() bool { return !a.busy.GetUntracked() })
	sequence := a.local.sequence
	app.Advance(35 * time.Second)
	if calls.Load() != 1 || a.local.sequence != sequence || a.tailcat.owned || a.connected.GetUntracked() {
		t.Fatal("initial authentication failure restarted the tunnel")
	}
}

func TestMobileTailcatIdleAckWaitsForService(t *testing.T) {
	app, a := newTailcatTestApp(t, true)
	a.connectScanned(tailcatTestLink(t, tailcatTestPairing()))
	emitTailcatStatus(t, app, localRuntimeStatus{RequestID: a.tailcat.requestID, Tailcat: tailcatRuntimeStatus{Available: true}})
	if !a.tailcat.acknowledged || !a.tailcat.owned || !a.busy.GetUntracked() || a.tailcat.attempts != 1 || a.local.request.GetUntracked() != "" {
		t.Fatal("the bridge's idle acknowledgement was mistaken for a failed connection")
	}
	app.Advance(30 * time.Second)
	if !a.busy.GetUntracked() || a.local.sequence != 2 {
		t.Fatal("an acknowledged attempt without readiness did not time out")
	}
}

func TestMobileTailcatQueuedCleanupOnTargetSwitch(t *testing.T) {
	app, a := newTailcatTestApp(t, true)
	first := tailcatTestPairing()
	a.connectScanned(tailcatTestLink(t, first))
	stale := tailcatReadyStatus(a, "http://127.0.0.1:45678")
	second := first
	second.Address += "B"
	second.Token = "second-fixture-token"
	server := newTestHTTPServer(t, second.Token, remotewire.Snapshot{Host: "second"}, remotewire.Transcript{})
	defer server.Close()
	a.connectScanned(tailcatTestLink(t, second))
	if a.tailcat.requestID != 3 || a.local.inflight != 1 {
		t.Fatal("switch did not queue cleanup ahead of the new pairing")
	}
	emitTailcatStatus(t, app, stale)
	if tailcatRequestAction(t, a) != "tailcat_stop" || a.tailcat.connecting {
		t.Fatal("stale ready connected the old target or skipped its stop")
	}
	stale.RequestID = a.local.inflight
	emitTailcatStatus(t, app, stale)
	if tailcatRequestAction(t, a) != "tailcat_connect" || a.tailcat.connecting {
		t.Fatal("old stop acknowledgement was accepted as readiness for the new target")
	}
	emitTailcatStatus(t, app, tailcatReadyStatus(a, server.URL))
	app.WaitUntil(5*time.Second, func() bool { return a.connected.GetUntracked() })
	if a.server.GetUntracked() != tailcatTestLink(t, second) || a.local.request.GetUntracked() != "" {
		t.Fatal("the new target did not retain its pairing or clear its acknowledgement")
	}
}

func TestMobileTailcatEndpointBoundary(t *testing.T) {
	for _, raw := range []string{"http://127.0.0.1:45678", "http://127.0.0.1:45678/"} {
		if _, ok := tailcatEndpoint(raw); !ok {
			t.Fatal("valid assigned loopback endpoint rejected")
		}
	}
	for _, raw := range []string{
		"https://127.0.0.1:45678", "http://localhost:45678", "http://[::1]:45678", "http://192.168.1.1:45678",
		"http://user@127.0.0.1:45678", "http://127.0.0.1:45678/api", "http://127.0.0.1:45678?token=fixture",
		"http://127.0.0.1:45678?", "http://127.0.0.1:45678#fragment", "http://127.0.0.1:45678#", "http://127.0.0.1:80", "http://127.0.0.1:65536",
	} {
		if _, ok := tailcatEndpoint(raw); ok {
			t.Fatalf("untrusted endpoint accepted: %s", raw)
		}
	}
}
