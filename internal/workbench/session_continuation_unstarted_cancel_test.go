//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestSessionContinuationCancelUnstartedPreservesNativeSourceAndReservations(t *testing.T) {
	f := newContinuationPiPrepareFixture(t, nil)
	c, _, err := f.prepare(settledContinuationSource(7))
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(f.binding.NativePath)
	if err != nil {
		t.Fatal(err)
	}
	reads := f.reads.Load()
	ctx := context.Background()
	next, err := f.st.cancelUnstartedContinuationSwitch(ctx, c.token(), f.lease)
	if err != nil || next.Handoff.Phase != continuationFailed || next.Manifest.PendingHandoffID != "" ||
		next.Manifest.ActiveSegmentID != c.Handoff.SourceSegmentID || !reflect.DeepEqual(next.Manifest.Segments, c.Manifest.Segments) ||
		!reflect.DeepEqual(next.Handoff.Request, c.Handoff.Request) || next.Handoff.History != c.Handoff.History {
		t.Fatalf("cancel fresh native preparation: %+v, %v", next, err)
	}
	m, err := (&store{dir: f.st.dir}).readSessionContinuation(c.Manifest.SessionID)
	if err != nil || !reflect.DeepEqual(m, next.Manifest) {
		t.Fatalf("ordinary reload did not retain cancellation: %v", err)
	}
	if after, err := os.ReadFile(f.binding.NativePath); err != nil || !bytes.Equal(after, before) || f.reads.Load() != reads {
		t.Fatalf("cancellation touched native source: %v", err)
	}
	if err := f.wire.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("cancellation released source input: %v", err)
	}
	if other, err := f.st.acquireContinuationWriter(ctx, c.Manifest.SessionID, []continuationNativeBinding{f.binding}); !errors.Is(err, errContinuationLeaseBusy) {
		if other != nil {
			_ = other.Close()
		}
		t.Fatalf("cancellation released writer: %v", err)
	}
	if _, err := f.st.cancelUnstartedContinuationSwitch(ctx, c.token(), f.lease); err == nil {
		t.Fatal("reused a cancelled receipt")
	}
	f.m, f.draft.ID, f.draft.TargetSegmentID = next.Manifest, "h2", "s3"
	f.draft.Request.TurnID = "next-turn"
	fresh, _, err := f.prepare(settledContinuationSource(7))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.cancelUnstartedContinuationSwitch(ctx, c.token(), f.lease); err == nil {
		t.Fatal("old callback cancelled the next preparation")
	}
	if _, err := f.st.cancelUnstartedContinuationSwitch(ctx, fresh.token(), f.lease); err != nil {
		t.Fatalf("fresh explicit preparation could not be cancelled: %v", err)
	}
}

func TestSessionContinuationCancelUnstartedRejectsUnownedEvidence(t *testing.T) {
	for _, action := range []string{"foreign", "stale", "generation", "locked", "closed", "reacquired", "cancelled", "nil-writer"} {
		t.Run(action, func(t *testing.T) {
			f := newContinuationPiPrepareFixture(t, nil)
			c, _, err := f.prepare(settledContinuationSource(7))
			if err != nil {
				t.Fatal(err)
			}
			token, lease := c.token(), f.lease
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch action {
			case "foreign":
				token.HandoffID = "other-handoff"
			case "stale":
				token.ManifestRevision++
			case "generation":
				token.Generation++
			case "locked":
				lease.mu.Lock()
				defer lease.mu.Unlock()
			case "closed", "reacquired":
				if err := lease.Close(); err != nil {
					t.Fatal(err)
				}
				if action == "reacquired" {
					lease, err = (&store{dir: f.st.dir}).acquireContinuationWriter(ctx, c.Manifest.SessionID, []continuationNativeBinding{f.binding})
					if err != nil {
						t.Fatal(err)
					}
					defer lease.Close()
				}
			case "cancelled":
				cancel()
			case "nil-writer":
				lease = nil
			}
			if _, err := f.st.cancelUnstartedContinuationSwitch(ctx, token, lease); err == nil {
				t.Fatal("cancelled using missing, stale or unowned evidence")
			}
			assertContinuationSwitchUnchanged(t, f.st, c)
		})
	}
}

func TestSessionContinuationCancelUnstartedDoesNotInferReceiptFromUnusedPlan(t *testing.T) {
	st, c, lease, plan, _, launch, commands := continuationPiStartFixture(t, "empty")
	if plan.used {
		t.Fatal("fixture plan was used")
	}
	if _, err := (&store{dir: st.dir}).cancelUnstartedContinuationSwitch(context.Background(), c.token(), lease); err == nil {
		t.Fatal("an unused plan or reopened store recreated native preparation evidence")
	}
	assertContinuationSwitchUnchanged(t, st, c)
	for _, path := range []string{launch, commands} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cancellation launched native target: %v", err)
		}
	}
}

func TestSessionContinuationCancelUnstartedLaunchAdmissionGuardsReceipt(t *testing.T) {
	for _, driver := range []string{"pi", "codebuddy", "codex"} {
		for _, stage := range []string{"preflight", "launch"} {
			t.Run(driver+"/"+stage, func(t *testing.T) {
				f := newContinuationPiPrepareFixture(t, nil)
				var c continuationSwitch
				var source continuationSourceFiles
				var cmd *exec.Cmd
				var used func() bool
				var start func(func(context.Context) (continuationSourceState, error)) (bool, error)
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				switch driver {
				case "pi":
					_, _, _, plan, _, _, _ := continuationPiStartFixture(t, "empty")
					f.draft.Target, cmd, used = plan.selection, plan.command, func() bool { return plan.used }
					start = func(inspect func(context.Context) (continuationSourceState, error)) (bool, error) {
						run, _, err := f.st.startContinuationPi(ctx, c.token(), f.lease, plan, source, inspect)
						cleanupContinuationPiRuntime(t, run)
						return run != nil, err
					}
				case "codebuddy":
					_, _, _, plan, _, _ := continuationCodeBuddyStartFixture(t, "empty")
					f.draft.Target, cmd, used = plan.selection, plan.command, func() bool { return plan.used }
					start = func(inspect func(context.Context) (continuationSourceState, error)) (bool, error) {
						run, _, err := f.st.startContinuationCodeBuddy(ctx, c.token(), f.lease, plan, source, inspect)
						cleanupContinuationCodeBuddyRuntime(t, run)
						return run != nil, err
					}
				case "codex":
					_, _, _, plan, _, _, _ := continuationCodexStartFixture(t, "completed", acpHooks{})
					f.draft.Target, cmd, used = plan.selection, plan.command, func() bool { return plan.used }
					start = func(inspect func(context.Context) (continuationSourceState, error)) (bool, error) {
						run, _, err := f.st.startContinuationCodex(ctx, c.token(), f.lease, plan, source, inspect)
						cleanupContinuationCodexRuntime(t, run)
						return run != nil, err
					}
				}
				f.draft.Request.Images = nil
				var err error
				c, source, err = f.prepare(settledContinuationSource(7))
				if err != nil {
					t.Fatal(err)
				}
				inspect := settledContinuationSource(7)
				if stage == "preflight" {
					inspect = func(context.Context) (continuationSourceState, error) { return continuationSourceState{}, nil }
				} else {
					// Fail transport setup without changing the frozen command or starting a child.
					cmd.Stdin = bytes.NewReader(nil)
				}
				if hasRun, err := start(inspect); err == nil || hasRun || used() != (stage == "launch") {
					t.Fatalf("startup boundary: used=%v runtime=%v err=%v", used(), hasRun, err)
				}
				_, err = f.st.cancelUnstartedContinuationSwitch(ctx, c.token(), f.lease)
				if stage == "preflight" || driver != "codex" {
					if err != nil {
						t.Fatalf("failure before launch admission consumed receipt: %v", err)
					}
				} else {
					if err == nil {
						t.Fatal("missing runtime handle was treated as proof no launch was attempted")
					}
					assertContinuationSwitchUnchanged(t, f.st, c)
				}
			})
		}
	}
}

func TestSessionContinuationCancelUnstartedCannotReplaceFailedRuntimeProof(t *testing.T) {
	f := newContinuationPiPrepareFixture(t, nil)
	_, _, _, plan, _, _, _ := continuationPiStartFixture(t, "wrong-id")
	f.draft.Target, f.draft.Request.Images = plan.selection, nil
	c, source, err := f.prepare(settledContinuationSource(7))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	run, got, err := f.st.startContinuationPi(ctx, c.token(), f.lease, plan, source, settledContinuationSource(7))
	cleanupContinuationPiRuntime(t, run)
	if err == nil || run == nil || got.token() != c.token() {
		t.Fatalf("expected real failed unbound startup: %v", err)
	}
	if _, err := f.st.cancelUnstartedContinuationSwitch(ctx, c.token(), f.lease); err == nil {
		t.Fatal("an unbound target was treated as never started")
	}
	assertContinuationSwitchUnchanged(t, f.st, c)
	if _, err := run.cancelUnsent(ctx, c.token()); err != nil {
		t.Fatalf("actual retired runtime proof was no longer usable: %v", err)
	}
}

func TestSessionContinuationCancelUnstartedDoesNotRaceAcceptedStartup(t *testing.T) {
	f := newContinuationPiPrepareFixture(t, nil)
	_, _, _, plan, _, _, _ := continuationPiStartFixture(t, "empty")
	f.draft.Target, f.draft.Request.Images = plan.selection, nil
	c, source, err := f.prepare(settledContinuationSource(7))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	var run *continuationPiRuntime
	var ready continuationSwitch
	var startErr error
	go func() {
		defer close(done)
		first := true
		inspect := func(ctx context.Context) (continuationSourceState, error) {
			if first {
				first = false
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
					return continuationSourceState{}, ctx.Err()
				}
			}
			return settledContinuationSource(7)(ctx)
		}
		run, ready, startErr = f.st.startContinuationPi(ctx, c.token(), f.lease, plan, source, inspect)
	}()
	t.Cleanup(func() {
		unblock()
		cancel()
		select {
		case <-done:
			cleanupContinuationPiRuntime(t, run)
		case <-time.After(10 * time.Second):
			t.Error("startup did not leave the controlled inspection")
		}
	})
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := f.st.cancelUnstartedContinuationSwitch(ctx, c.token(), f.lease); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("cancel raced admitted startup: %v", err)
	}
	unblock()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if startErr != nil || run == nil || ready.Handoff.Phase != continuationTargetReady {
		t.Fatalf("cancellation damaged startup: %v", startErr)
	}
	if _, err := f.st.cancelUnstartedContinuationSwitch(ctx, ready.token(), f.lease); err == nil {
		t.Fatal("bound startup retained unstarted permission")
	}
	assertContinuationSwitchUnchanged(t, f.st, ready)
	if _, err := run.cancelUnsent(ctx, ready.token()); err != nil {
		t.Fatalf("normal unsent cancellation lost its runtime proof: %v", err)
	}
}
