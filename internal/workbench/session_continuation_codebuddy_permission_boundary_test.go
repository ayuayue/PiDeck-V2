//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionContinuationCodeBuddyPermissionRetirementCannotApproveLate(t *testing.T) {
	st, c, run, _, commands := continuationCodeBuddySendFixture(t, "projection-permission-allow")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	arrived, release, returned := make(chan acpPermission, 1), make(chan struct{}), make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	type result struct {
		c   continuationSwitch
		err error
	}
	done := make(chan result, 1)
	go func() {
		got, err := run.sendWithPermission(ctx, c.token(), settledContinuationSource(c.Handoff.Generation), func(_ context.Context, req acpPermission) (string, error) {
			arrived <- req
			<-release
			close(returned)
			return "yes", nil
		})
		done <- result{got, err}
	}()
	var req acpPermission
	select {
	case req = <-arrived:
	case <-time.After(2 * time.Second):
		t.Fatal("native permission did not arrive")
	}
	if err := run.retire(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got.err == nil || got.c.Handoff.Phase != continuationDeliveryUnknown {
			t.Fatalf("retirement confirmed native delivery: %+v, %v", got.c.Handoff, got.err)
		}
	case <-ctx.Done():
		t.Fatal("retirement did not drain sender")
	}
	if err := run.senderStopped(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-req.Done:
	default:
		t.Fatal("retired permission remained live")
	}
	close(release)
	select {
	case <-returned:
	case <-ctx.Done():
		t.Fatal("late permission handler did not return")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(commands), "permission.json")); !os.IsNotExist(err) {
		t.Fatalf("late approval reached process: %v", err)
	}
	h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || h.Phase != continuationDeliveryUnknown {
		t.Fatalf("late approval changed durable delivery: %+v, %v", h, err)
	}
	if _, err := st.acquireContinuationWriter(ctx, c.Manifest.SessionID, []continuationNativeBinding{run.binding}); !errors.Is(err, errContinuationLeaseBusy) {
		t.Fatalf("permission failure released writer: %v", err)
	}
	log, err := os.ReadFile(commands)
	if err != nil || strings.Count(string(log), "session/prompt\n") != 1 {
		t.Fatalf("permission failure replayed: %q, %v", log, err)
	}
}
