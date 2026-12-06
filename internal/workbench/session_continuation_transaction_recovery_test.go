//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSessionContinuationSwitchRecoveryDoesNotAssumeSenderStopped(t *testing.T) {
	rejected := errors.New("sender exit not established")
	for _, scenario := range []struct {
		name  string
		want  error
		calls int
	}{
		{name: "missing proof", want: errContinuationSourceBusy},
		{name: "unproven exit", want: rejected, calls: 1},
		{name: "cancelled during proof", want: context.Canceled, calls: 1},
		{name: "stale handoff revision", want: errContinuationConflict},
		{name: "stale manifest revision", want: errContinuationConflict},
		{name: "other handoff", want: errContinuationConflict},
		{name: "other generation", want: errContinuationConflict},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			st, c, segment := continuationSwitchFixture(t)
			c = mustBindContinuationSwitch(t, st, c, segment)
			c = mustAdvanceContinuationSwitch(t, st, c, continuationSending, "")
			token := c.token()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			proveExit := func(context.Context) error {
				calls++
				if scenario.name == "cancelled during proof" {
					cancel()
					return nil
				}
				return rejected
			}
			switch scenario.name {
			case "missing proof":
				proveExit = nil
			case "stale handoff revision":
				token.HandoffRevision--
			case "stale manifest revision":
				token.ManifestRevision--
			case "other handoff":
				token.HandoffID = "older-handoff"
			case "other generation":
				token.Generation++
			}
			_, err := (&store{dir: st.dir}).recoverInterruptedContinuationSwitch(ctx, token, proveExit)
			if !errors.Is(err, scenario.want) || calls != scenario.calls {
				t.Fatalf("recovery = %v, proof called %d times; want %v, %d calls", err, calls, scenario.want, scenario.calls)
			}
			m, err := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || !reflect.DeepEqual(m, c.Manifest) {
				t.Fatalf("refused recovery changed manifest: %+v, %v", m, err)
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || !reflect.DeepEqual(h, c.Handoff) {
				t.Fatalf("refused recovery changed handoff: %+v, %v", h, err)
			}
		})
	}
}

func TestSessionContinuationSwitchRecoversInterruptedMetadataCommit(t *testing.T) {
	for _, phase := range []continuationHandoffPhase{continuationPrepared, continuationFailed} {
		t.Run(string(phase), func(t *testing.T) {
			st, c, segment := continuationSwitchFixture(t)
			var err error
			if phase == continuationPrepared {
				// Crash after native binding, before the target_ready record.
				m := c.Manifest
				m.Segments = append(m.Segments, segment)
				m.ActiveSegmentID = segment.ID
				c.Manifest, err = st.saveSessionContinuation(m)
			} else {
				c = mustBindContinuationSwitch(t, st, c, segment)
				// Crash after persisting failure, before clearing pending and restoring the source.
				h := c.Handoff
				h.Phase = phase
				c.Handoff, err = st.saveSessionHandoff(h)
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := (&store{dir: st.dir}).recoverInterruptedContinuationSwitch(context.Background(), c.token(), continuationFixtureSenderStopped)
			if err != nil {
				t.Fatal(err)
			}
			switch phase {
			case continuationPrepared:
				if got.Handoff.Phase != continuationTargetReady || got.Manifest.ActiveSegmentID != segment.ID || got.Manifest.PendingHandoffID != c.Handoff.ID {
					t.Fatalf("bound prepared recovery = %+v", got)
				}
				// Reopening the same transaction cannot create another native target.
				if _, err := st.bindContinuationSwitch(context.Background(), got.token(), segment, context.Background().Err); err == nil {
					t.Fatal("recovered target was recreated")
				}
			case continuationFailed:
				if got.Manifest.ActiveSegmentID != c.Handoff.SourceSegmentID || got.Manifest.PendingHandoffID != "" {
					t.Fatalf("failed cleanup = %+v", got)
				}
			}
			if len(got.Manifest.Segments) != 2 || !sameContinuationHandoffPayload(got.Handoff, c.Handoff) {
				t.Fatal("recovery discarded a native binding or frozen request")
			}
		})
	}
}

func TestSessionContinuationSwitchCompletedRecoveryRequiresNativeProjection(t *testing.T) {
	st, c, segment := continuationSwitchFixture(t)
	c = mustBindContinuationSwitch(t, st, c, segment)
	c = mustAdvanceContinuationSwitch(t, st, c, continuationSending, "")
	c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "ack")
	// Simulate a completed record with a pending manifest but no terminal journal.
	h := c.Handoff
	h.Phase = continuationCompleted
	var err error
	c.Handoff, err = st.saveSessionHandoff(h)
	if err != nil {
		t.Fatal(err)
	}

	reopened := &store{dir: st.dir}
	if _, err := reopened.recoverInterruptedContinuationSwitch(context.Background(), c.token(), continuationFixtureSenderStopped); !errors.Is(err, errContinuationTerminalEvidence) {
		t.Fatalf("recovery with sender exit alone = %v; want terminal evidence error", err)
	}
	m, err := reopened.readSessionContinuation(c.Manifest.SessionID)
	if err != nil || !reflect.DeepEqual(m, c.Manifest) || m.PendingHandoffID != h.ID {
		t.Fatalf("refused recovery changed manifest: %+v, %v", m, err)
	}
	got, err := reopened.readSessionHandoff(c.Manifest.SessionID, h.ID)
	if err != nil || !reflect.DeepEqual(got, c.Handoff) {
		t.Fatalf("refused recovery changed handoff: %+v, %v", got, err)
	}
}

func TestSessionContinuationSwitchPrepareRejectsStalePendingOrTamperedContext(t *testing.T) {
	for _, problem := range []string{"revision", "pending", "source", "target", "request hash", "history hash", "budget", "orphan"} {
		t.Run(problem, func(t *testing.T) {
			st, m, draft := continuationContextFixture(t)
			h, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
			if err != nil {
				t.Fatal(err)
			}
			revision := m.Revision
			switch problem {
			case "revision":
				revision++
			case "pending":
				if _, err := st.prepareContinuationSwitch(context.Background(), revision, h); err != nil {
					t.Fatal(err)
				}
			case "source":
				h.SourceSegmentID = "absent"
			case "target":
				h.TargetSegmentID = m.ActiveSegmentID
			case "request hash":
				h.Request.Text += " changed after budgeting"
			case "history hash":
				h.History += " changed"
				h.HistoryBytes = len(h.History)
			case "budget":
				h.BudgetBytes = continuationHistoryBudget + 1
			case "orphan":
				// First write succeeded; the manifest pointer never published.
				if _, err := st.saveSessionHandoff(h); err != nil {
					t.Fatal(err)
				}
			}
			before, err := st.readSessionContinuation(m.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.prepareContinuationSwitch(context.Background(), revision, h); err == nil {
				t.Fatal("invalid preparation succeeded")
			}
			after, err := st.readSessionContinuation(m.SessionID)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("failed preparation changed manifest: %+v, %v", after, err)
			}
		})
	}
}

func TestSessionContinuationSwitchCancellationDoesNotMutateDurableState(t *testing.T) {
	st, c, segment := continuationSwitchFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := st.bindContinuationSwitch(ctx, c.token(), segment, ctx.Err); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled bind = %v", err)
	}
	if _, err := st.advanceContinuationSwitch(ctx, c.token(), continuationFailed, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled advance = %v", err)
	}
	if _, err := st.cancelContinuationSwitch(ctx, c.token(), continuationFixtureSenderStopped); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled cancellation = %v", err)
	}
	if _, err := st.recoverInterruptedContinuationSwitch(ctx, c.token(), continuationFixtureSenderStopped); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled recovery = %v", err)
	}
	fresh := c.Handoff
	fresh.Revision = 0
	if _, err := st.prepareContinuationSwitch(ctx, c.Manifest.Revision, fresh); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preparation = %v", err)
	}
	m, err := st.readSessionContinuation(c.Manifest.SessionID)
	if err != nil || !reflect.DeepEqual(m, c.Manifest) {
		t.Fatalf("cancelled operation changed manifest: %+v, %v", m, err)
	}
	h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || !reflect.DeepEqual(h, c.Handoff) {
		t.Fatalf("cancelled operation changed handoff: %+v, %v", h, err)
	}
}

func TestSessionContinuationSwitchPrepareChecksCancellationAtWrites(t *testing.T) {
	for _, tc := range []struct {
		name  string
		check int
	}{
		{name: "before saving handoff", check: 1},
		{name: "before publishing pending pointer", check: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, m, draft := continuationContextFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			h, err := st.buildSessionHandoff(ctx, m.SessionID, m.Revision, draft, continuationContextBudget{})
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			_, err = st.prepareContinuationSwitchWithCheck(ctx, m.Revision, h, func() error {
				calls++
				if calls == tc.check {
					cancel()
				}
				return nil
			})
			if !errors.Is(err, context.Canceled) || calls != tc.check {
				t.Fatalf("preparation after cancellation = %v, checks = %d; want context.Canceled after %d checks", err, calls, tc.check)
			}
			stored, err := (&store{dir: st.dir}).readSessionContinuation(m.SessionID)
			if err != nil || !reflect.DeepEqual(stored, m) {
				t.Fatalf("cancelled preparation changed manifest: %+v, %v", stored, err)
			}
			saved, err := st.readSessionHandoff(m.SessionID, h.ID)
			if tc.check == 1 {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("first cancelled check left a handoff: %+v, %v", saved, err)
				}
			} else if err != nil || saved.Revision != 1 || saved.Phase != continuationPrepared || !sameContinuationHandoffPayload(saved, h) {
				t.Fatalf("second cancelled check did not preserve the unreferenced handoff: %+v, %v", saved, err)
			}
		})
	}
}

func TestSessionContinuationSwitchRecoveryRejectsCorruptFrozenRequest(t *testing.T) {
	st, c, _ := continuationSwitchFixture(t)
	path := filepath.Join(st.dir, "session-continuations", c.Manifest.SessionID, "handoffs", c.Handoff.ID+".json")
	root, err := st.continuationRoot(false)
	if err != nil {
		t.Fatal(err)
	}
	h := c.Handoff
	h.Request.Text = "different persisted text with unchanged hash"
	if err := writeContinuationRecord(root, filepath.Join(h.SessionID, "handoffs", h.ID+".json"), h); err != nil {
		root.Close()
		t.Fatal(err)
	}
	root.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.recoverInterruptedContinuationSwitch(context.Background(), c.token(), continuationFixtureSenderStopped); err == nil {
		t.Fatal("recovery accepted altered frozen request")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("recovery overwrote corrupted evidence")
	}
}

func TestSessionContinuationSwitchCannotForgetOrRedirectUnresolvedDelivery(t *testing.T) {
	st, c, segment := continuationSwitchFixture(t)
	c = mustBindContinuationSwitch(t, st, c, segment)
	c = mustAdvanceContinuationSwitch(t, st, c, continuationSending, "")
	c = mustAdvanceContinuationSwitch(t, st, c, continuationDeliveryUnknown, "")
	for _, change := range []func(*sessionContinuation){
		func(m *sessionContinuation) { m.PendingHandoffID = "" },
		func(m *sessionContinuation) { m.ActiveSegmentID = c.Handoff.SourceSegmentID },
	} {
		m := c.Manifest
		change(&m)
		if _, err := st.saveSessionContinuation(m); err == nil {
			t.Fatal("unresolved delivery was forgotten or redirected through raw metadata save")
		}
	}
	m, err := st.readSessionContinuation(c.Manifest.SessionID)
	if err != nil || !reflect.DeepEqual(m, c.Manifest) {
		t.Fatalf("failed update changed manifest: %+v, %v", m, err)
	}
	// An updated but otherwise unchanged revision fences delayed callbacks.
	if _, err := st.saveSessionContinuation(m); err != nil {
		t.Fatal(err)
	}
	if _, err := st.advanceContinuationSwitch(context.Background(), c.token(), continuationAccepted, "ack"); !errors.Is(err, errContinuationConflict) {
		t.Fatalf("stale metadata callback = %v", err)
	}
}

func TestSessionContinuationHandoffStorageRejectsSkippingAndReopeningPhases(t *testing.T) {
	st := &store{dir: t.TempDir()}
	h, err := st.saveSessionHandoff(handoffFixture("state-test"))
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []continuationHandoffPhase{continuationSending, continuationAccepted, continuationCompleted, continuationDeliveryUnknown} {
		next := h
		next.Phase = phase
		if phase == continuationAccepted || phase == continuationCompleted {
			next.NativeTurnID = "ack"
		}
		if _, err := st.saveSessionHandoff(next); !errors.Is(err, errContinuationPhase) {
			t.Fatalf("prepared skipped to %s: %v", phase, err)
		}
	}
	h.Phase = continuationFailed
	h, err = st.saveSessionHandoff(h)
	if err != nil {
		t.Fatal(err)
	}
	h.Phase = continuationPrepared
	if _, err := st.saveSessionHandoff(h); !errors.Is(err, errContinuationPhase) {
		t.Fatalf("terminal phase reopened: %v", err)
	}
	fresh := handoffFixture("fresh-state-test")
	fresh.Phase, fresh.NativeTurnID = continuationAccepted, "ack"
	if _, err := st.saveSessionHandoff(fresh); !errors.Is(err, errContinuationPhase) {
		t.Fatalf("created already-accepted record: %v", err)
	}
}
