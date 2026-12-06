//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func mustContinuationWriter(t *testing.T, st *store, c continuationSwitch) *continuationWriterLease {
	t.Helper()
	var bindings []continuationNativeBinding
	for _, segment := range c.Manifest.Segments {
		if segment.ID == c.Handoff.SourceSegmentID || segment.ID == c.Handoff.TargetSegmentID {
			bindings = append(bindings, segment.Binding)
		}
	}
	lease, err := st.acquireContinuationWriter(context.Background(), c.Manifest.SessionID, bindings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lease.Close() })
	return lease
}

func settledContinuationSource(generation uint64) func(context.Context) (continuationSourceState, error) {
	return func(context.Context) (continuationSourceState, error) {
		return continuationSourceState{Generation: generation, Loaded: true, BackgroundKnown: true}, nil
	}
}

func TestSessionContinuationWriterRequiresCurrentSettledSource(t *testing.T) {
	for name, change := range map[string]func(*continuationSourceState){
		"old inspection":               func(s *continuationSourceState) { s.Generation++ },
		"unloaded":                     func(s *continuationSourceState) { s.Loaded = false },
		"running":                      func(s *continuationSourceState) { s.Running = true },
		"queued or approval":           func(s *continuationSourceState) { s.PendingRequests = true },
		"stopping":                     func(s *continuationSourceState) { s.Stopping = true },
		"deleting":                     func(s *continuationSourceState) { s.Deleting = true },
		"worker":                       func(s *continuationSourceState) { s.Worker = true },
		"unknown background":           func(s *continuationSourceState) { s.BackgroundKnown = false },
		"child still running":          func(s *continuationSourceState) { s.BackgroundTasks = 1 },
		"unknown child count":          func(s *continuationSourceState) { s.BackgroundTasks = -1 },
		"completion awaiting delivery": func(s *continuationSourceState) { s.PendingNotices = 1 },
		"auto continuation":            func(s *continuationSourceState) { s.AutomaticContinuation = true },
	} {
		t.Run(name, func(t *testing.T) {
			st, c, target := continuationSwitchFixture(t)
			c = mustBindContinuationSwitch(t, st, c, target)
			lease := mustContinuationWriter(t, st, c)
			inspect := func(ctx context.Context) (continuationSourceState, error) {
				state, _ := settledContinuationSource(c.Handoff.Generation)(ctx)
				change(&state)
				return state, nil
			}
			if _, err := st.claimContinuationSend(context.Background(), c.token(), lease, inspect); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("unsettled source granted sending: %v", err)
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || !reflect.DeepEqual(h, c.Handoff) {
				t.Fatalf("refused switch changed durable handoff: %+v, %v", h, err)
			}
		})
	}
}

func TestSessionContinuationWriterFencesLeaseAndInspectionFailures(t *testing.T) {
	for _, problem := range []string{"nil lease", "closed", "wrong session", "wrong store", "source only", "wrong profile", "nil inspection", "inspection failed", "cancelled inspection", "direct sending"} {
		t.Run(problem, func(t *testing.T) {
			st, c, target := continuationSwitchFixture(t)
			c = mustBindContinuationSwitch(t, st, c, target)
			owner := st
			sessionID := c.Manifest.SessionID
			bindings := []continuationNativeBinding{c.Manifest.Segments[0].Binding, target.Binding}
			switch problem {
			case "wrong session":
				sessionID = "another-session"
			case "wrong store":
				owner = &store{dir: t.TempDir()}
			case "source only":
				bindings = bindings[:1]
			case "wrong profile":
				bindings[1].Profile = "other-home"
			}
			lease, err := owner.acquireContinuationWriter(context.Background(), sessionID, bindings)
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			inspect := settledContinuationSource(c.Handoff.Generation)
			switch problem {
			case "nil lease":
				lease.Close()
				lease = nil
			case "closed":
				lease.Close()
			case "nil inspection":
				inspect = nil
			case "inspection failed":
				inspect = func(context.Context) (continuationSourceState, error) {
					return continuationSourceState{}, errors.New("native probe failed")
				}
			case "cancelled inspection":
				inspect = func(ctx context.Context) (continuationSourceState, error) {
					cancel()
					return settledContinuationSource(c.Handoff.Generation)(ctx)
				}
			}
			if problem == "direct sending" {
				_, err = st.advanceContinuationSwitch(ctx, c.token(), continuationSending, "")
			} else {
				_, err = st.claimContinuationSend(ctx, c.token(), lease, inspect)
			}
			if err == nil {
				t.Fatal("invalid writer or inspection granted a send")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || !reflect.DeepEqual(h, c.Handoff) {
				t.Fatalf("refusal changed handoff: %+v, %v", h, err)
			}
		})
	}
}

func TestSessionContinuationWriterRecoveryCannotInterruptLiveOwner(t *testing.T) {
	st, c, target := continuationSwitchFixture(t)
	c = mustBindContinuationSwitch(t, st, c, target)
	lease := mustContinuationWriter(t, st, c)
	var err error
	c, err = st.claimContinuationSend(context.Background(), c.token(), lease, settledContinuationSource(c.Handoff.Generation))
	if err != nil {
		t.Fatal(err)
	}
	other := &store{dir: st.dir}
	proveExit := func(context.Context) error {
		t.Fatal("exit proof requested while the runtime lock was held")
		return nil
	}
	if _, err := other.recoverInterruptedContinuationSwitch(context.Background(), c.token(), proveExit); !errors.Is(err, errContinuationLeaseBusy) {
		t.Fatalf("recovery interfered with live sender: %v", err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := other.recoverInterruptedContinuationSwitch(context.Background(), c.token(), continuationFixtureSenderStopped)
	if err != nil || recovered.Handoff.Phase != continuationDeliveryUnknown {
		t.Fatalf("released sender recovery = %+v, %v", recovered, err)
	}
}
