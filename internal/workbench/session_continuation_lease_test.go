//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func continuationLeaseTestBinding() continuationNativeBinding {
	return continuationNativeBinding{Driver: "pi", Profile: "test-home", Cwd: "/project", NativeSessionID: "native"}
}

func TestSessionContinuationLeaseRejectsSameNativeAcrossAliases(t *testing.T) {
	for _, variant := range []string{"same logical", "other logical", "preset alias", "other cwd", "same native file"} {
		t.Run(variant, func(t *testing.T) {
			st := &store{dir: t.TempDir()}
			binding := continuationLeaseTestBinding()
			binding.NativePath = filepath.Join(t.TempDir(), "native.jsonl")
			if err := os.WriteFile(binding.NativePath, []byte("native"), 0o600); err != nil {
				t.Fatal(err)
			}
			lease, err := st.acquireContinuationWriter(context.Background(), "logical", []continuationNativeBinding{binding})
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Close()
			sessionID := "other"
			switch variant {
			case "same logical":
				sessionID = "logical"
				binding.NativeSessionID = "different"
				binding.NativePath = ""
			case "preset alias":
				binding.Preset = "another-preset"
			case "other cwd":
				binding.Cwd = "/another-project"
			case "same native file":
				binding.Profile, binding.NativeSessionID = "other-alias-home", "other-alias-id"
			}
			other := &store{dir: st.dir}
			if got, err := other.acquireContinuationWriter(context.Background(), sessionID, []continuationNativeBinding{binding}); !errors.Is(err, errContinuationLeaseBusy) {
				if got != nil {
					got.Close()
				}
				t.Fatalf("duplicate native writer = %v", err)
			}
			lease.Close()
			got, err := other.acquireContinuationWriter(context.Background(), sessionID, []continuationNativeBinding{binding})
			if err != nil {
				t.Fatalf("released writer still blocks: %v", err)
			}
			got.Close()
		})
	}
}

func TestSessionContinuationLeasePartialAcquisitionReleasesItsOwnLocks(t *testing.T) {
	st := &store{dir: t.TempDir()}
	a, b := continuationLeaseTestBinding(), continuationLeaseTestBinding()
	b.NativeSessionID = "independent"
	owner, err := st.acquireContinuationWriter(context.Background(), "logical", []continuationNativeBinding{a})
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if _, err := st.acquireContinuationWriter(context.Background(), "logical", []continuationNativeBinding{b}); !errors.Is(err, errContinuationLeaseBusy) {
		t.Fatalf("duplicate logical writer = %v", err)
	}
	independent, err := st.acquireContinuationWriter(context.Background(), "another", []continuationNativeBinding{b})
	if err != nil {
		t.Fatalf("failed acquisition leaked native lock: %v", err)
	}
	independent.Close()
	if _, err := st.acquireContinuationWriter(context.Background(), "yet-another", []continuationNativeBinding{a}); !errors.Is(err, errContinuationLeaseBusy) {
		t.Fatalf("failed acquisition released another owner's lock: %v", err)
	}
}

func TestSessionContinuationLeaseRejectsInvalidOrCancelledIdentity(t *testing.T) {
	for _, problem := range []string{"session", "no bindings", "remote", "profile", "cwd", "native id", "driver", "cancelled"} {
		t.Run(problem, func(t *testing.T) {
			st := &store{dir: t.TempDir()}
			id, binding := "logical", continuationLeaseTestBinding()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch problem {
			case "session":
				id = "../escape"
			case "remote":
				binding.Target = "remote"
			case "profile":
				binding.Profile = ""
			case "cwd":
				binding.Cwd = ""
			case "native id":
				binding.NativeSessionID = ""
			case "driver":
				binding.Driver = ""
			case "cancelled":
				cancel()
			}
			bindings := []continuationNativeBinding{binding}
			if problem == "no bindings" {
				bindings = nil
			}
			lease, err := st.acquireContinuationWriter(ctx, id, bindings)
			if err == nil {
				lease.Close()
				t.Fatal("invalid writer acquired")
			}
			entries, err := os.ReadDir(st.dir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("rejected input changed store: %v, %v", entries, err)
			}
		})
	}
}

func TestSessionContinuationLeaseMetadataFenceCoversAllWrites(t *testing.T) {
	st, c, target := continuationSwitchFixture(t)
	lock, err := st.lockContinuationMetadata(context.Background(), c.Manifest.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	other := &store{dir: st.dir}
	checks := map[string]func() error{
		"manifest": func() error { _, err := other.saveSessionContinuation(c.Manifest); return err },
		"handoff":  func() error { _, err := other.saveSessionHandoff(c.Handoff); return err },
		"projection": func() error {
			_, err := other.appendContinuationTurn(c.Manifest.SessionID, "s1", turn{ID: "another", Status: chat.Completed})
			return err
		},
		"bind": func() error {
			_, err := other.bindContinuationSwitch(context.Background(), c.token(), target, context.Background().Err)
			return err
		},
		"advance": func() error {
			_, err := other.advanceContinuationSwitch(context.Background(), c.token(), continuationFailed, "")
			return err
		},
		"cancel": func() error {
			_, err := other.cancelContinuationSwitch(context.Background(), c.token(), func(context.Context) error {
				t.Error("cancellation checked retirement without the metadata lock")
				return nil
			})
			return err
		},
		"recover": func() error {
			_, err := other.recoverInterruptedContinuationSwitch(context.Background(), c.token(), continuationFixtureSenderStopped)
			return err
		},
		"prepare": func() error {
			h := c.Handoff
			h.ID, h.Revision = "another", 0
			_, err := other.prepareContinuationSwitch(context.Background(), c.Manifest.Revision, h)
			return err
		},
	}
	for name, operation := range checks {
		t.Run(name, func(t *testing.T) {
			if err := operation(); !errors.Is(err, errContinuationLeaseBusy) {
				t.Fatalf("write bypassed kernel lock: %v", err)
			}
		})
	}
	m, err := other.readSessionContinuation(c.Manifest.SessionID)
	if err != nil || m.Revision != c.Manifest.Revision {
		t.Fatalf("busy writer affected read or changed revision: %+v, %v", m, err)
	}
	lock.Close()
	if _, err := other.bindContinuationSwitch(context.Background(), c.token(), target, context.Background().Err); err != nil {
		t.Fatalf("released metadata lock still blocks: %v", err)
	}
}

func TestSessionContinuationLeaseIndependentStoresCannotLoseCASUpdates(t *testing.T) {
	st := &store{dir: t.TempDir()}
	m, err := st.saveSessionContinuation(continuationFixture("logical"))
	if err != nil {
		t.Fatal(err)
	}
	const writers = 8
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for range writers {
		wg.Go(func() { _, err := (&store{dir: st.dir}).saveSessionContinuation(m); errs <- err })
	}
	wg.Wait()
	close(errs)
	accepted := 0
	for err := range errs {
		if err == nil {
			accepted++
		} else if !errors.Is(err, errContinuationLeaseBusy) && !errors.Is(err, errContinuationConflict) {
			t.Fatal(err)
		}
	}
	if accepted != 1 {
		t.Fatalf("cross-store CAS successes = %d, want 1", accepted)
	}
	got, err := st.readSessionContinuation(m.SessionID)
	if err != nil || got.Revision != m.Revision+1 {
		t.Fatalf("cross-store revision = %d, %v", got.Revision, err)
	}
}

func TestSessionContinuationLeaseCaseAliasesShareOwnership(t *testing.T) {
	for _, kind := range []string{"metadata", "logical", "native"} {
		t.Run(kind, func(t *testing.T) {
			st := &store{dir: t.TempDir()}
			ctx := context.Background()
			if kind == "metadata" {
				lock, err := st.lockContinuationMetadata(ctx, "Logical")
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
				if _, err := (&store{dir: st.dir}).saveSessionContinuation(continuationFixture("logical")); !errors.Is(err, errContinuationLeaseBusy) {
					t.Fatalf("case alias bypassed metadata lock: %v", err)
				}
				return
			}
			binding := continuationLeaseTestBinding()
			lease, err := st.acquireContinuationWriter(ctx, "Logical", []continuationNativeBinding{binding})
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Close()
			id := "logical"
			if kind == "logical" {
				binding.NativeSessionID = "independent-native"
			} else {
				id = "independent-logical"
				binding.Driver, binding.Profile, binding.NativeSessionID = "PI", "TEST-HOME", "NATIVE"
			}
			other, err := (&store{dir: st.dir}).acquireContinuationWriter(ctx, id, []continuationNativeBinding{binding})
			if other != nil {
				other.Close()
			}
			if !errors.Is(err, errContinuationLeaseBusy) {
				t.Fatalf("case alias bypassed native ownership: %v", err)
			}
		})
	}
}
