//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSessionContinuationClaimSaveReturnsDurableState(t *testing.T) {
	for _, exhausted := range []bool{true, false} {
		name := map[bool]string{true: "revision-exhausted", false: "unchanged"}[exhausted]
		t.Run(name, func(t *testing.T) {
			st, before, segment := continuationSwitchFixture(t)
			before = mustBindContinuationSwitch(t, st, before, segment)
			lease := mustContinuationWriter(t, st, before)
			ctx := context.Background()
			if exhausted {
				// A readable record reaches the real save guard after native admission.
				before.Handoff.Revision = ^uint64(0)
				root, err := st.continuationRoot(false)
				if err != nil {
					t.Fatal(err)
				}
				err = writeContinuationRecord(root, filepath.Join(before.Manifest.SessionID, "handoffs", before.Handoff.ID+".json"), before.Handoff)
				closeErr := root.Close()
				if err != nil || closeErr != nil {
					t.Fatalf("seed revision boundary: %v, %v", err, closeErr)
				}
			}
			assertContinuationSwitchUnchanged(t, st, before)
			manifestPath := filepath.Join(st.dir, "session-continuations", before.Manifest.SessionID, "manifest.json")
			handoffPath := filepath.Join(st.dir, "session-continuations", before.Manifest.SessionID, "handoffs", before.Handoff.ID+".json")
			manifestBytes, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			handoffBytes, err := os.ReadFile(handoffPath)
			if err != nil {
				t.Fatal(err)
			}
			inspected := false
			got, claimErr := st.claimContinuationSend(ctx, before.token(), lease, func(ctx context.Context) (continuationSourceState, error) {
				inspected = true
				return settledContinuationSource(before.Handoff.Generation)(ctx)
			})
			if !inspected {
				t.Fatal("claim did not reach the admitted save boundary")
			}
			want := before
			if exhausted {
				if claimErr == nil || claimErr.Error() != "handoff revision exhausted" {
					t.Fatalf("claim did not reach the save guard: %v", claimErr)
				}
			} else {
				want.Handoff.Phase = continuationSending
				want.Handoff.Revision++
				if claimErr != nil {
					t.Fatalf("valid claim failed: %v", claimErr)
				}
			}
			fresh := &store{dir: st.dir}
			assertContinuationSwitchUnchanged(t, fresh, want)
			afterManifest, err := os.ReadFile(manifestPath)
			if err != nil || !bytes.Equal(afterManifest, manifestBytes) {
				t.Fatalf("claim changed the manifest: %v", err)
			}
			afterHandoff, err := os.ReadFile(handoffPath)
			if err != nil || bytes.Equal(afterHandoff, handoffBytes) != exhausted {
				t.Fatalf("claim lost the handoff save boundary: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("claim returned an unsaved state: phase=%s want=%s revision=%d err=%v", got.Handoff.Phase, want.Handoff.Phase, got.Handoff.Revision, claimErr)
			}
			if exhausted {
				// Reopening metadata does not replace the original writer or source proof.
				if _, err := fresh.claimContinuationSend(ctx, got.token(), nil, settledContinuationSource(got.Handoff.Generation)); err == nil {
					t.Fatal("failed save bypassed the native writer")
				}
				if _, err := fresh.claimContinuationSend(ctx, got.token(), lease, func(context.Context) (continuationSourceState, error) {
					return continuationSourceState{}, errContinuationSourceBusy
				}); !errors.Is(err, errContinuationSourceBusy) {
					t.Fatalf("failed save bypassed current source inspection: %v", err)
				}
				again, err := fresh.claimContinuationSend(ctx, got.token(), lease, settledContinuationSource(got.Handoff.Generation))
				if err == nil || err.Error() != "handoff revision exhausted" || !reflect.DeepEqual(again, got) {
					t.Fatalf("reopened claim lost its durable state: phase=%s err=%v", again.Handoff.Phase, err)
				}
			} else {
				if _, err := fresh.claimContinuationSend(ctx, before.token(), lease, settledContinuationSource(before.Handoff.Generation)); !errors.Is(err, errContinuationConflict) {
					t.Fatalf("saved claim did not fence the old token: %v", err)
				}
				if _, err := fresh.claimContinuationSend(ctx, got.token(), lease, settledContinuationSource(got.Handoff.Generation)); !errors.Is(err, errContinuationPhase) {
					t.Fatalf("saved claim was granted twice: %v", err)
				}
			}
			assertContinuationSwitchUnchanged(t, fresh, want)
		})
	}
}
