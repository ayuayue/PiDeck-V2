//go:build !js && !android && !ios

package workbench

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

func TestRemoteDiagnosticsCanBeSelected(t *testing.T) {
	const channelError = "fixture tunnel failed\ncheck the installed network adapter\ncheck the service permissions\nlast channel diagnostic"
	const relayError = "fixture relay failed\ncheck the relay address\ncheck the certificate\ncheck the proxy\nlast relay diagnostic"
	a, screen := detailsSelectionFixture(t, func(a *app) core.Node {
		a.toaster = ui.NewToaster(a.cx)
		a.cfg.RemoteToken = "fixture-token"
		a.remote = newRemoteHost(a)
		a.remote.state.Update(func(v remoteView) remoteView {
			v.Running, v.Error = true, "fixture service startup failed"
			v.LAN = []remoteLANAddress{{Address: "192.0.2.10", Interface: "fixture network adapter"}}
			v.Tailscale = remoteChannel{Installed: true, Detail: "/fixture/network/tailscale", Error: channelError}
			v.RelayOn = true
			v.Relay = remoteChannel{Address: "wss://relay.example.invalid", Error: relayError}
			return v
		})
		return core.View{Style: ui.FillRest, Children: []core.Node{a.settingsRemote(), ui.Toasts{Toaster: a.toaster}}}
	})
	selectText := func(area, selector string) {
		t.Helper()
		screen.ScrollIntoView(selector)
		selectDetailsText(t, a, screen, area, selector)
	}
	selectText("remote-service-details", "text:fixture service startup failed")
	selectText("remote-lan-0-address", "text:192.0.2.10")
	selectText("remote-lan-0-address", "text:fixture network adapter")
	selectText("remote-channel-tailscale", "text:tailscale")
	selectText("remote-channel-tailscale", "text:fixture tunnel failed")
	if screen.Find("text:fixture tunnel failed").MaxLines != 0 {
		t.Fatal("network diagnostic is truncated")
	}
	screen.Key("mod+a")
	copied := copyAskSelection(t, screen, a, func(s string) bool { return strings.Contains(s, "last channel diagnostic") })
	if !strings.Contains(copied, channelError) || strings.Contains(copied, a.remote.currentToken()) {
		t.Fatalf("channel copy lost diagnostic lines or included the access token: %q", copied)
	}

	// Selecting channel text must not rebuild or overwrite the adjacent input.
	screen.ScrollIntoView("id:remote-easytier-ip")
	screen.Type("id:remote-easytier-ip", "192.0.2.20")
	field := screen.Find("id:remote-easytier-ip")
	id, draft := field.ID, field.Text
	selectText("remote-channel-tailscale", "text:fixture tunnel failed")
	screen.ScrollIntoView("id:remote-easytier-ip")
	screen.Press("id:remote-easytier-ip")
	screen.Key("End")
	screen.Type("id:remote-easytier-ip", "1")
	if after := screen.Find("id:remote-easytier-ip"); after.ID != id || after.Text != draft+"1" || !after.Focused {
		t.Fatal("network draft cannot continue editing after diagnostic selection")
	}

	selectText("remote-relay-details", "text:fixture relay failed")
	if screen.Find("text:fixture relay failed").MaxLines != 0 {
		t.Fatal("relay diagnostic is truncated")
	}
	screen.Key("mod+a")
	if copied := copyAskSelection(t, screen, a, func(s string) bool { return strings.Contains(s, "last relay diagnostic") }); copied != relayError {
		t.Fatalf("relay copy = %q, want complete diagnostic %q", copied, relayError)
	}
	// The existing full-link copy action remains separate and functional.
	screen.ScrollIntoView("id:remote-lan-0")
	screen.Press("id:remote-lan-0")
	screen.WaitFor("text:已复制连接链接", 5*time.Second)
	if nsgotest.Target() == "" && screen.Clipboard != a.remote.link("192.0.2.10") {
		t.Fatalf("existing full-link copy = %q", screen.Clipboard)
	}
	onNativeUI(t, screen, a, func() {
		if a.cfg.RemoteEasyTierIP != draft+"1" || a.remote.state.GetUntracked().Detecting {
			t.Error("selecting diagnostics changed the draft or triggered network detection")
		}
	})
}

func TestTransferDetailsCanBeSelected(t *testing.T) {
	for _, kind := range []string{"legacy", "directory"} {
		t.Run(kind, func(t *testing.T) {
			s := sessionTransferState{Kind: kind, Status: "failed", Source: "/fixture/history/session-directory", Imported: 2, Skipped: 1, Failed: 1,
				Error: "fixture import failed\ncheck source directory permissions\nlast import diagnostic"}
			a, screen := detailsSelectionFixture(t, func(a *app) core.Node {
				a.transfer = core.NewSignal(a.cx, s)
				a.transferOpen = core.NewSignal(a.cx, true)
				return core.View{Style: ui.FillRest, Children: []core.Node{a.sessionTransferDialog()}}
			})
			for _, id := range []string{"session-transfer-source", "session-transfer-summary", "session-transfer-error", "session-transfer-help"} {
				screen.ScrollIntoView("id:" + id)
				selectDetailsText(t, a, screen, "session-transfer-text", "id:"+id)
			}
			screen.Key("mod+a")
			copied := copyAskSelection(t, screen, a, func(text string) bool { return strings.Contains(text, s.Error) })
			if !strings.Contains(copied, s.Source) || !strings.Contains(copied, a.transferSummary(s)) || !strings.Contains(copied, "~/.pi/agent/sessions") {
				t.Fatalf("transfer copy lost source, result or recovery text: %q", copied)
			}
			screen.Find("id:session-transfer-import-directory")
			if kind == "legacy" {
				screen.Find("id:legacy-migration-retry")
			}
			screen.Press("id:session-transfer-dialog >> text:关闭 >> nth=1")
			onNativeUI(t, screen, a, func() {
				if a.transferOpen.GetUntracked() || a.transfer.GetUntracked() != s {
					t.Error("closing after selection changed the transfer result or failed to close")
				}
			})
		})
	}
}
