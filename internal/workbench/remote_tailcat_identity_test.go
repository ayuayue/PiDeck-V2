//go:build !js && !android && !ios

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
)

const fixtureTailcatKey = `{"Private":"privkey:fixture","Public":{"RegionID":1,"PresharedKey":"fixture"}}`

func TestTailcatIdentityReusesSavedKey(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tailcat")
	if err := privateTailcatDirectory(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "identity.private.json")
	if err := os.WriteFile(path, []byte(fixtureTailcatKey), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := tailcatIdentity(context.Background(), "not-an-executable", dir)
		if err != nil || got != path {
			t.Fatalf("saved identity = %q, %v", got, err)
		}
	}
	data, _ := os.ReadFile(path)
	if string(data) != fixtureTailcatKey {
		t.Fatal("saved identity changed")
	}
}

func TestTailcatIdentityRejectsWithoutReplacing(t *testing.T) {
	for _, data := range []string{"", "broken", `{}`, `{"Private":"key","Public":{"RegionID":-1,"PresharedKey":"psk"}}`, `{"Private":"key","Public":{"RegionID":1}}`} {
		t.Run(data, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "identity.private.json")
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := tailcatIdentity(context.Background(), "not-an-executable", dir); err != errTailcatIdentity {
				t.Fatalf("error = %v", err)
			}
			got, _ := os.ReadFile(path)
			if string(got) != data {
				t.Fatal("invalid identity was replaced")
			}
		})
	}
}

func TestTailcatConfigMigration(t *testing.T) {
	old := config{Version: 9, RemoteTailcat: true}
	if !migrateConfig(&old, []byte(`{"version":9}`)) || old.RemoteTailcat || old.Version != configVersion {
		t.Fatal("old config enabled a tunnel")
	}
	current := config{Version: configVersion, RemoteTailcat: true}
	migrateConfig(&current, nil)
	if !current.RemoteTailcat {
		t.Fatal("current config lost enabled state")
	}
}

func TestTailcatResetRevokesPairingAndKeepsStopped(t *testing.T) {
	a, screen := startRotationApp(t)
	dir := filepath.Join(a.dataDir, "tailcat")
	if err := privateTailcatDirectory(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "identity.private.json")
	if err := os.WriteFile(path, []byte(fixtureTailcatKey), 0600); err != nil {
		t.Fatal(err)
	}
	old := a.remote.currentToken()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	screen.Post(func() {
		a.remote.tailcat.run = &tailcatRun{cancel: cancel, done: done}
		a.remote.tailcat.view.Set(tailcatView{checked: true, phase: tailcatListening, address: fixtureTailcatAddress, port: 8787})
		a.remote.resetTailcat()
	})
	screen.Settle()
	if ctx.Err() == nil {
		t.Fatal("reset did not cancel serving")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("reset deleted the key before the process exited")
	}
	close(done)
	// Simulate the worker's already queued completion before the reset callback.
	screen.Post(func() {
		a.remote.tailcat.run = nil
		v := a.remote.tailcat.view.GetUntracked()
		v.phase = tailcatIdle
		a.remote.tailcat.view.Set(v)
	})
	screen.WaitUntil(5*time.Second, func() bool { return !a.remote.tailcat.view.GetUntracked().resetting })
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("identity remains: %v", err)
	}
	if a.remote.remoteTokenAccepted(old) || a.remote.currentToken() == old {
		t.Fatal("old HTTP credential survived reset")
	}
	if a.remote.tailcat.run != nil || a.cfg.RemoteTailcat {
		t.Fatal("reset enabled a stopped tunnel")
	}
}

func TestTailcatEnableAndPendingRestore(t *testing.T) {
	a, screen := startRotationApp(t)
	screen.Post(func() { a.remote.setTailcatEnabled(true) })
	screen.Settle()
	if !a.cfg.RemoteTailcat || !a.st.config().RemoteTailcat {
		t.Fatal("enabled state not saved")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	screen.Post(func() {
		a.remote.state.Update(func(v remoteView) remoteView { v.Running = true; return v })
		a.remote.tailcat.run = &tailcatRun{cancel: cancel}
		v := a.remote.tailcat.view.GetUntracked()
		v.phase = tailcatStopping
		a.remote.tailcat.view.Set(v)
		a.remote.restoreTailcat()
	})
	screen.Settle()
	if !a.remote.tailcat.restart {
		t.Fatal("restart while stopping was lost")
	}
	screen.Post(func() { a.remote.setTailcatEnabled(false) })
	screen.Settle()
	if a.cfg.RemoteTailcat || a.st.config().RemoteTailcat || a.remote.tailcat.restart || ctx.Err() == nil {
		t.Fatal("stop did not clear restoration and cancel")
	}
}

func TestTailcatQRWithdrawnOnStopAndTokenChange(t *testing.T) {
	a, screen := startRotationApp(t)
	link, _ := remotewire.TailcatLink(remotewire.TailcatPairing{Address: fixtureTailcatAddress, Port: 8787, Token: "fixture"})
	for _, action := range []func(){a.remote.stopTailcat, func() { a.remote.setToken("replacement") }, func() { a.remote.issueToken() }} {
		screen.Post(func() { a.showQR(link); action() })
		screen.Settle()
		if a.qrOpen.GetUntracked() {
			t.Fatal("obsolete Tailcat QR remained open")
		}
	}
}

func TestTailcatPairingUsesCurrentCredential(t *testing.T) {
	screen, a, _ := relayProbeFixture(t, "")
	screen.Post(func() {
		a.remote.mu.Lock()
		a.remote.token = "fixture!+/="
		a.remote.mu.Unlock()
		a.remote.tailcat.view.Set(tailcatView{checked: true, path: "tailcat", phase: tailcatListening, address: fixtureTailcatAddress, port: 8787})
	})
	screen.Settle()
	screen.ScrollIntoView("id:remote-tailcat-pair")
	screen.Press("id:remote-tailcat-pair")
	p, err := remotewire.ParseTailcatLink(screen.Clipboard)
	if err != nil || p.Address != fixtureTailcatAddress || p.Port != 8787 || p.Token != "fixture!+/=" {
		t.Fatalf("pairing = %+v, %v", p, err)
	}
	screen.Post(func() {
		a.qrOpen = core.NewSignal(a.cx, false)
		a.qrLink = core.NewSignal(a.cx, "")
	})
	screen.Settle()
	screen.Press("id:remote-tailcat-qr")
	if !a.qrOpen.GetUntracked() || a.qrLink.GetUntracked() != screen.Clipboard || len(a.qrPNG) == 0 {
		t.Fatal("desktop QR did not show the same current-credential pairing link")
	}
}
