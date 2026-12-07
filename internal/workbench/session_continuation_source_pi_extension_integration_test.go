//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"example.com/pideck/extensions"
)

// This runs only the bundled adapter in an isolated, offline pi process. No
// model prompt is sent; an inspection must leave the native transcript intact.
func TestSessionContinuationPiExtensionAgainstPi(t *testing.T) {
	requirePi(t)
	configDir, dataDir, project, sessions := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", configDir)
	t.Setenv("PIDECK_V2_PI_CONFIG", configDir)
	path := writeBundledExtension(dataDir, "pi-deck-continuation.ts", extensions.Continuation)
	piPath, err := resolvePiExecutable("pi")
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := localTarget.command(piPath, project, sessions, "", "", []string{
		"--mode", "rpc", "--offline", "--no-extensions", "--no-skills", "--no-prompt-templates", "--no-mcp", "-e", path,
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := startPiCommand(cmd, hooks{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.stop)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, c.stop)
	defer stop()

	var native struct {
		SessionID    string `json:"sessionId"`
		SessionFile  string `json:"sessionFile"`
		MessageCount int    `json:"messageCount"`
	}
	if err := c.callReserved(ctx, map[string]any{"type": "get_state"}, &native, 5*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	if native.MessageCount != 0 {
		t.Fatalf("isolated pi has %d messages before inspection", native.MessageCount)
	}
	c.mu.Lock()
	available := c.continuationAvailable
	c.mu.Unlock()
	if !available {
		t.Fatal("bundled extension did not advertise its public inspection command")
	}
	before, beforeErr := os.ReadFile(native.SessionFile)
	if beforeErr != nil && !errors.Is(beforeErr, os.ErrNotExist) {
		t.Fatal(beforeErr)
	}
	r, err := c.reserveContinuationPi(1, native.SessionID, native.SessionFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.release)
	for i := 0; i < 2; i++ {
		state, err := r.inspect(ctx)
		if err != nil || state.Generation != 1 || !state.Loaded || state.Running || state.PendingRequests || state.BackgroundKnown {
			t.Fatalf("real extension inspection = %+v, err = %v", state, err)
		}
		if !errors.Is(state.check(1), errContinuationSourceBusy) {
			t.Fatal("foreground inspection allowed a backend switch")
		}
	}
	r.release()
	var messages struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if err := c.callReserved(ctx, map[string]any{"type": "get_messages"}, &messages, 5*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	if len(messages.Messages) != 0 {
		t.Fatalf("extension inspection created %d transcript messages", len(messages.Messages))
	}
	after, afterErr := os.ReadFile(native.SessionFile)
	if afterErr != nil && !errors.Is(afterErr, os.ErrNotExist) {
		t.Fatal(afterErr)
	}
	if !bytes.Equal(before, after) || errors.Is(beforeErr, os.ErrNotExist) != errors.Is(afterErr, os.ErrNotExist) {
		t.Fatal("extension inspection changed the native session file")
	}
}
