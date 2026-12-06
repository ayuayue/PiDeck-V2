//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func continuationSwitchFixture(t *testing.T) (*store, continuationSwitch, continuationSegment) {
	t.Helper()
	st, m, draft := continuationContextFixture(t, turn{ID: "source-turn", Prompt: "keep original files", Final: "ready", Status: chat.Completed})
	h, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.prepareContinuationSwitch(context.Background(), m.Revision, h)
	if err != nil {
		t.Fatal(err)
	}
	b := h.Target
	segment := continuationSegment{ID: h.TargetSegmentID, HandoffID: h.ID, Binding: continuationNativeBinding{
		Target: b.Target, Driver: b.Driver, Preset: b.Preset, Profile: b.Profile, Cwd: b.Cwd, NativeSessionID: "real-native-target",
	}}
	return st, c, segment
}

func mustAdvanceContinuationSwitch(t *testing.T, st *store, c continuationSwitch, phase continuationHandoffPhase, nativeID string) continuationSwitch {
	t.Helper()
	var err error
	if phase == continuationSending {
		lease := mustContinuationWriter(t, st, c)
		defer lease.Close()
		c, err = st.claimContinuationSend(context.Background(), c.token(), lease, settledContinuationSource(c.Handoff.Generation))
	} else {
		c, err = st.advanceContinuationSwitch(context.Background(), c.token(), phase, nativeID)
	}
	if err != nil {
		t.Fatalf("advance to %s: %v", phase, err)
	}
	return c
}

func mustCancelContinuationSwitch(t *testing.T, st *store, c continuationSwitch) continuationSwitch {
	t.Helper()
	c, err := st.cancelContinuationSwitch(context.Background(), c.token(), continuationFixtureSenderStopped)
	if err != nil {
		t.Fatalf("cancel unsent switch: %v", err)
	}
	return c
}

func mustBindContinuationSwitch(t *testing.T, st *store, c continuationSwitch, segment continuationSegment) continuationSwitch {
	t.Helper()
	c, err := st.bindContinuationSwitch(context.Background(), c.token(), segment, context.Background().Err)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Metadata-only fixtures never start a native sender.
func continuationFixtureSenderStopped(ctx context.Context) error { return ctx.Err() }

func TestSessionContinuationSwitchPersistsBindingAndAcknowledgementAcrossRestart(t *testing.T) {
	st, prepared, segment := continuationSwitchFixture(t)
	c, err := (&store{dir: st.dir}).recoverInterruptedContinuationSwitch(context.Background(), prepared.token(), continuationFixtureSenderStopped)
	if err != nil || c.Handoff.Phase != continuationPrepared || c.Manifest.ActiveSegmentID != "s1" {
		t.Fatalf("prepared restart = %+v, %v", c, err)
	}
	c = mustBindContinuationSwitch(t, st, c, segment)
	if c.Handoff.Phase != continuationTargetReady || c.Manifest.ActiveSegmentID != segment.ID || len(c.Manifest.Segments) != 2 {
		t.Fatalf("native binding = %+v", c)
	}
	c = mustAdvanceContinuationSwitch(t, st, c, continuationSending, "")
	c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "native-turn-ack")
	c, err = (&store{dir: st.dir}).recoverInterruptedContinuationSwitch(context.Background(), c.token(), continuationFixtureSenderStopped)
	if err != nil || c.Handoff.Phase != continuationAccepted || c.Handoff.NativeTurnID != "native-turn-ack" {
		t.Fatalf("accepted restart = %+v, %v", c, err)
	}
	if _, err := st.advanceContinuationSwitch(context.Background(), c.token(), continuationCompleted, c.Handoff.NativeTurnID); !errors.Is(err, errContinuationTerminalEvidence) {
		t.Fatalf("completion with acknowledgement alone = %v; want terminal evidence error", err)
	}
	manifest, err := st.readSessionContinuation(c.Manifest.SessionID)
	if err != nil || !reflect.DeepEqual(manifest, c.Manifest) || manifest.PendingHandoffID != c.Handoff.ID ||
		manifest.ActiveSegmentID != segment.ID {
		t.Fatalf("refused completion changed the manifest: %+v, %v", manifest, err)
	}
	got, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || !reflect.DeepEqual(got, c.Handoff) || !sameContinuationHandoffPayload(got, prepared.Handoff) {
		t.Fatalf("refused completion changed the handoff: %+v, %v", got, err)
	}
	history, err := st.readContinuationHistory(context.Background(), c.Manifest)
	if err != nil || len(history) != 1 || history[0].Prompt != "keep original files" {
		t.Fatalf("switch rewrote source projection: %+v, %v", history, err)
	}
}

func TestSessionContinuationSwitchUnknownNeverBecomesSendable(t *testing.T) {
	st, c, segment := continuationSwitchFixture(t)
	c = mustBindContinuationSwitch(t, st, c, segment)
	c = mustAdvanceContinuationSwitch(t, st, c, continuationSending, "")
	old := c.token()
	var err error
	c, err = (&store{dir: st.dir}).recoverInterruptedContinuationSwitch(context.Background(), c.token(), continuationFixtureSenderStopped)
	if err != nil || c.Handoff.Phase != continuationDeliveryUnknown || c.Manifest.ActiveSegmentID != segment.ID {
		t.Fatalf("sending restart = %+v, %v", c, err)
	}
	for _, phase := range []continuationHandoffPhase{continuationSending, continuationTargetReady, continuationFailed, continuationCompleted} {
		if _, err := st.advanceContinuationSwitch(context.Background(), c.token(), phase, ""); err == nil {
			t.Fatalf("unknown delivery advanced to %s", phase)
		}
	}
	if _, err := st.advanceContinuationSwitch(context.Background(), old, continuationAccepted, "ack"); !errors.Is(err, errContinuationConflict) {
		t.Fatalf("late callback = %v; want stale token", err)
	}
	again, err := st.recoverInterruptedContinuationSwitch(context.Background(), c.token(), continuationFixtureSenderStopped)
	if err != nil || again.token() != c.token() {
		t.Fatalf("unknown recovery was not stable: %+v, %v", again, err)
	}
	if _, err := st.advanceContinuationSwitch(context.Background(), c.token(), continuationAccepted, ""); err == nil {
		t.Fatal("accepted without a native acknowledgement")
	}
	c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "reconciled-native-turn")
	h := c.Handoff
	h.Phase, h.NativeTurnID = continuationCompleted, "other-turn"
	if _, err := st.saveSessionHandoff(h); err == nil {
		t.Fatal("storage allowed the native acknowledgement to change")
	}
}

func TestSessionContinuationSwitchCancelCannotUseGenericAdvance(t *testing.T) {
	for _, bound := range []bool{false, true} {
		t.Run(map[bool]string{false: "prepared", true: "target ready"}[bound], func(t *testing.T) {
			st, c, segment := continuationSwitchFixture(t)
			if bound {
				c = mustBindContinuationSwitch(t, st, c, segment)
			}
			if _, err := st.advanceContinuationSwitch(context.Background(), c.token(), continuationFailed, ""); !errors.Is(err, errContinuationPhase) {
				t.Fatalf("generic phase advance cancelled a switch without target retirement evidence: %v", err)
			}
			assertContinuationSwitchUnchanged(t, st, c)
		})
	}
}

func TestSessionContinuationSwitchCancelRequiresTargetRetirement(t *testing.T) {
	for _, bound := range []bool{false, true} {
		t.Run(map[bool]string{false: "prepared", true: "target ready"}[bound], func(t *testing.T) {
			st, c, segment := continuationSwitchFixture(t)
			if bound {
				c = mustBindContinuationSwitch(t, st, c, segment)
			}
			if _, err := st.cancelContinuationSwitch(context.Background(), c.token(), nil); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("missing target proof = %v", err)
			}
			assertContinuationSwitchUnchanged(t, st, c)
			refused := errors.New("target startup is still in flight")
			if _, err := st.cancelContinuationSwitch(context.Background(), c.token(), func(context.Context) error { return refused }); !errors.Is(err, refused) {
				t.Fatalf("refused target proof = %v", err)
			}
			assertContinuationSwitchUnchanged(t, st, c)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if _, err := st.cancelContinuationSwitch(ctx, c.token(), func(context.Context) error { cancel(); return nil }); !errors.Is(err, context.Canceled) {
				t.Fatalf("context cancelled during proof = %v", err)
			}
			assertContinuationSwitchUnchanged(t, st, c)
			staleManifest, staleHandoff := c.token(), c.token()
			staleManifest.ManifestRevision++
			staleHandoff.HandoffRevision++
			for _, stale := range []continuationSwitchToken{staleManifest, staleHandoff} {
				if _, err := st.cancelContinuationSwitch(context.Background(), stale, func(context.Context) error {
					t.Fatal("stale cancellation token reached target proof")
					return nil
				}); !errors.Is(err, errContinuationConflict) {
					t.Fatalf("stale cancellation token = %v", err)
				}
				assertContinuationSwitchUnchanged(t, st, c)
			}
		})
	}
}

func TestSessionContinuationSwitchCancelRejectsPossibleDelivery(t *testing.T) {
	st, c, segment := continuationSwitchFixture(t)
	c = mustBindContinuationSwitch(t, st, c, segment)
	for _, phase := range []continuationHandoffPhase{continuationSending, continuationDeliveryUnknown, continuationAccepted} {
		nativeID := ""
		if phase == continuationAccepted {
			nativeID = "native-receipt"
		}
		c = mustAdvanceContinuationSwitch(t, st, c, phase, nativeID)
		if _, err := st.cancelContinuationSwitch(context.Background(), c.token(), func(context.Context) error {
			t.Fatal("delivery may already have occurred; no target proof should be requested")
			return nil
		}); !errors.Is(err, errContinuationPhase) {
			t.Fatalf("cancel during %s = %v", phase, err)
		}
		assertContinuationSwitchUnchanged(t, st, c)
	}
}

func assertContinuationSwitchUnchanged(t *testing.T, st *store, c continuationSwitch) {
	t.Helper()
	m, err := st.readSessionContinuation(c.Manifest.SessionID)
	if err != nil || !reflect.DeepEqual(m, c.Manifest) {
		t.Fatalf("manifest changed: %+v, %v", m, err)
	}
	h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || !reflect.DeepEqual(h, c.Handoff) {
		t.Fatalf("handoff changed: %+v, %v", h, err)
	}
}

func TestSessionContinuationSwitchCancelUnsentPreservesNativeFiles(t *testing.T) {
	for _, bound := range []bool{false, true} {
		t.Run(map[bool]string{false: "before create", true: "after bind"}[bound], func(t *testing.T) {
			st, c, segment := continuationSwitchFixture(t)
			path := filepath.Join(t.TempDir(), "native.jsonl")
			if err := os.WriteFile(path, []byte("native bytes\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			segment.Binding.NativePath = path
			if bound {
				c = mustBindContinuationSwitch(t, st, c, segment)
			}
			old := c.token()
			c = mustCancelContinuationSwitch(t, st, c)
			if c.Manifest.ActiveSegmentID != c.Handoff.SourceSegmentID || c.Manifest.PendingHandoffID != "" ||
				(bound && len(c.Manifest.Segments) != 2) || c.Handoff.Request.Text == "" {
				t.Fatalf("cancel lost source, unused target or request: %+v", c)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "native bytes\n" {
				t.Fatalf("cancel changed native file: %q, %v", data, err)
			}
			if _, err := st.bindContinuationSwitch(context.Background(), old, segment, context.Background().Err); err == nil {
				t.Fatal("cancelled transaction accepted an old native-create callback")
			}
		})
	}
}

func TestSessionContinuationSwitchOnlyOneConcurrentSenderClaimsToken(t *testing.T) {
	st, c, segment := continuationSwitchFixture(t)
	c = mustBindContinuationSwitch(t, st, c, segment)
	lease := mustContinuationWriter(t, st, c)
	defer lease.Close()
	const count = 8
	var wg sync.WaitGroup
	errs := make(chan error, count)
	for range count {
		wg.Go(func() {
			_, err := st.claimContinuationSend(context.Background(), c.token(), lease, settledContinuationSource(c.Handoff.Generation))
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	accepted := 0
	for err := range errs {
		if err == nil {
			accepted++
		} else if !errors.Is(err, errContinuationConflict) {
			t.Fatal(err)
		}
	}
	if accepted != 1 {
		t.Fatalf("send permits = %d, want 1", accepted)
	}
}

func TestSessionContinuationSwitchNewTransactionFencesPriorTargetCallbacks(t *testing.T) {
	st, c, lease, snapshot := continuationCodexTerminalFixture(t)
	old := c.token()
	lease.mu.Lock()
	c, err := st.finishContinuationCodexProjection(context.Background(), c.token(), lease, snapshot)
	lease.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	lease.Close()
	draft := handoffFixture(c.Manifest.SessionID)
	draft.ID, draft.SourceSegmentID, draft.TargetSegmentID = "h2", c.Handoff.TargetSegmentID, "s3"
	draft.Generation = 2
	draft.Request.TurnID = "turn-5"
	draft.Target = continuationBackendSelection{Driver: "pi", Profile: "default-profile", Cwd: c.Manifest.Workspace}
	draft.History, draft.HistoryBytes, draft.Sources = "", 0, nil
	h, err := st.buildSessionHandoff(context.Background(), c.Manifest.SessionID, c.Manifest.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	c, err = st.prepareContinuationSwitch(context.Background(), c.Manifest.Revision, h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.advanceContinuationSwitch(context.Background(), old, continuationSending, ""); !errors.Is(err, errContinuationConflict) {
		t.Fatalf("prior target callback affected new switch: %v", err)
	}
	b := draft.Target
	newPi := continuationSegment{ID: "s3", HandoffID: "h2", Binding: continuationNativeBinding{
		Driver: b.Driver, Profile: b.Profile, Cwd: b.Cwd, NativeSessionID: "new-pi-native-id",
	}}
	c = mustBindContinuationSwitch(t, st, c, newPi)
	if c.Manifest.ActiveSegmentID != "s3" || len(c.Manifest.Segments) != 3 || c.Manifest.SessionID != h.SessionID {
		t.Fatalf("logical identity or segment sequence changed: %+v", c)
	}
}

func TestSessionContinuationSwitchRejectsStaleTokensAndWrongNativeScope(t *testing.T) {
	st, c, segment := continuationSwitchFixture(t)
	for _, mutate := range []func(*continuationSwitchToken){
		func(t *continuationSwitchToken) { t.Generation++ },
		func(t *continuationSwitchToken) { t.HandoffRevision++ },
		func(t *continuationSwitchToken) { t.ManifestRevision++ },
		func(t *continuationSwitchToken) { t.HandoffID = "another-handoff" },
	} {
		token := c.token()
		mutate(&token)
		if _, err := st.bindContinuationSwitch(context.Background(), token, segment, context.Background().Err); !errors.Is(err, errContinuationConflict) {
			t.Fatalf("stale token accepted: %+v, %v", token, err)
		}
	}
	for _, mutate := range []func(*continuationSegment){
		func(s *continuationSegment) { s.Binding.Profile = "other-account" },
		func(s *continuationSegment) { s.Binding.Cwd = "/other-project" },
		func(s *continuationSegment) { s.Binding.Driver = "other-driver" },
		func(s *continuationSegment) { s.Binding.Target = "other-host" },
		func(s *continuationSegment) { s.HandoffID = "other-handoff" },
		func(s *continuationSegment) { s.Binding.NativeSessionID = "" },
		func(s *continuationSegment) { s.FirstTurn = "already-sent" },
	} {
		wrong := segment
		mutate(&wrong)
		if _, err := st.bindContinuationSwitch(context.Background(), c.token(), wrong, context.Background().Err); err == nil {
			t.Fatalf("wrong target accepted: %+v", wrong)
		}
	}
	if _, err := st.advanceContinuationSwitch(context.Background(), c.token(), continuationSending, ""); !errors.Is(err, errContinuationPhase) {
		t.Fatalf("unbound send = %v", err)
	}
	if _, err := st.advanceContinuationSwitch(context.Background(), c.token(), continuationTargetReady, ""); !errors.Is(err, errContinuationPhase) {
		t.Fatalf("bypassed binding = %v", err)
	}
	mustBindContinuationSwitch(t, st, c, segment)
}
