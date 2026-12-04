//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionContinuationWriterAddsNewNativeBindingWithoutDroppingSource(t *testing.T) {
	st, c, target := continuationSwitchFixture(t)
	ctx := context.Background()
	source := c.Manifest.Segments[0].Binding
	lease, err := st.acquireContinuationWriter(ctx, c.Manifest.SessionID, []continuationNativeBinding{source})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	if err := lease.addBinding(ctx, st, target.Binding); err != nil {
		t.Fatal(err)
	}
	// Case-folded native keys are intentionally conservative on all platforms.
	alias := target.Binding
	alias.Profile, alias.NativeSessionID = strings.ToUpper(alias.Profile), strings.ToUpper(alias.NativeSessionID)
	if err := lease.addBinding(ctx, st, alias); err != nil {
		t.Fatal(err)
	}
	ready := mustBindContinuationSwitch(t, st, c, target)
	lease.mu.Lock()
	err = lease.validate(st, ready)
	lease.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for _, binding := range []continuationNativeBinding{source, target.Binding} {
		other, err := (&store{dir: st.dir}).acquireContinuationWriter(ctx, "other", []continuationNativeBinding{binding})
		if other != nil {
			other.Close()
		}
		if !errors.Is(err, errContinuationLeaseBusy) {
			t.Fatalf("writer no longer owns source/target: %v", err)
		}
	}
}

func TestSessionContinuationWriterFailedExtensionReleasesOnlyNewLocks(t *testing.T) {
	st, c, target := continuationSwitchFixture(t)
	ctx := context.Background()
	lease, err := st.acquireContinuationWriter(ctx, c.Manifest.SessionID, []continuationNativeBinding{c.Manifest.Segments[0].Binding})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	// native-path sorts before native. Contention on the latter must release
	// the path just acquired while preserving source/logical ownership.
	blocker, err := st.acquireContinuationWriter(ctx, "blocker", []continuationNativeBinding{target.Binding})
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	target.Binding.NativePath = filepath.Join(t.TempDir(), "new-rollout.jsonl")
	if err := lease.addBinding(ctx, st, target.Binding); !errors.Is(err, errContinuationLeaseBusy) {
		t.Fatalf("extension = %v", err)
	}
	other := target.Binding
	other.NativeSessionID = "different"
	pathOwner, err := st.acquireContinuationWriter(ctx, "path-owner", []continuationNativeBinding{other})
	if err != nil {
		t.Fatalf("partial extension leaked path lock: %v", err)
	}
	pathOwner.Close()
	if len(lease.bindings) != 1 {
		t.Fatal("failed extension published a binding")
	}
	if err := lease.addBinding(ctx, &store{dir: t.TempDir()}, other); err == nil {
		t.Fatal("foreign root accepted")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := lease.addBinding(cancelled, st, other); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel = %v", err)
	}
	lease.Close()
	if err := lease.addBinding(ctx, st, other); err == nil {
		t.Fatal("closed lease extended")
	}
}
