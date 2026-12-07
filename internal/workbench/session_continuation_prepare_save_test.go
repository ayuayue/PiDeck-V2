//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSessionContinuationPrepareSaveReturnsDurableState(t *testing.T) {
	for _, mode := range []string{"handoff-oversize", "manifest-revision", "unchanged"} {
		t.Run(mode, func(t *testing.T) {
			st, m, draft := continuationContextFixture(t)
			if mode == "manifest-revision" {
				// Keep the manifest readable while exhausting its next save.
				m.Revision = ^uint64(0)
				root, err := st.continuationRoot(false)
				if err != nil {
					t.Fatal(err)
				}
				err = writeContinuationRecord(root, filepath.Join(m.SessionID, "manifest.json"), m)
				closeErr := root.Close()
				if err != nil || closeErr != nil {
					t.Fatalf("seed manifest revision boundary: %v, %v", err, closeErr)
				}
			} else if mode == "handoff-oversize" {
				draft.Target.Profile = strings.Repeat("x", continuationRecordBytes)
			}
			h, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
			if err != nil {
				t.Fatal(err)
			}
			manifestPath := filepath.Join(st.dir, "session-continuations", m.SessionID, "manifest.json")
			handoffPath := filepath.Join(st.dir, "session-continuations", m.SessionID, "handoffs", h.ID+".json")
			manifestBytes, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			got, prepareErr := st.prepareContinuationSwitch(context.Background(), m.Revision, h)
			want := continuationSwitch{Manifest: m}
			if mode != "handoff-oversize" {
				want.Handoff = h
				want.Handoff.Revision++
			}
			if mode == "unchanged" {
				want.Manifest.PendingHandoffID = h.ID
				want.Manifest.Revision++
				if prepareErr != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("valid preparation was not durable: pending=%q revision=%d err=%v", got.Manifest.PendingHandoffID, got.Manifest.Revision, prepareErr)
				}
				assertContinuationSwitchUnchanged(t, &store{dir: st.dir}, got)
				return
			}
			wantError := "session continuation metadata exceeds size limit"
			if mode == "manifest-revision" {
				wantError = "continuation revision exhausted"
			}
			if prepareErr == nil || prepareErr.Error() != wantError {
				t.Fatalf("preparation did not reach its save rejection boundary: %v", prepareErr)
			}
			fresh := &store{dir: st.dir}
			stored, err := fresh.readSessionContinuation(m.SessionID)
			if err != nil || !reflect.DeepEqual(stored, m) {
				t.Fatalf("failed preparation changed the manifest: %v", err)
			}
			afterManifest, err := os.ReadFile(manifestPath)
			if err != nil || !bytes.Equal(afterManifest, manifestBytes) {
				t.Fatalf("failed preparation changed the manifest bytes: %v", err)
			}
			storedHandoff, readErr := fresh.readSessionHandoff(m.SessionID, h.ID)
			if mode == "handoff-oversize" {
				if !errors.Is(readErr, os.ErrNotExist) {
					t.Fatalf("rejected first save published a handoff: %v", readErr)
				}
			} else if readErr != nil || !reflect.DeepEqual(storedHandoff, want.Handoff) {
				t.Fatalf("failed publication lost its durable unreferenced handoff: %v", readErr)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("failed preparation returned an unsaved state: pending=%q want=%q handoff=%q want=%q manifestRevision=%d want=%d",
					got.Manifest.PendingHandoffID, want.Manifest.PendingHandoffID, got.Handoff.ID, want.Handoff.ID, got.Manifest.Revision, want.Manifest.Revision)
			}
			// This metadata-only fixture has no native sender. An unpublished
			// handoff cannot become a pending switch through recovery.
			if _, err := fresh.recoverInterruptedContinuationSwitch(context.Background(), got.token(), continuationFixtureSenderStopped); err == nil {
				t.Fatal("failed publication granted a recoverable switch")
			}
			if mode == "manifest-revision" {
				handoffBytes, err := os.ReadFile(handoffPath)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := fresh.prepareContinuationSwitch(context.Background(), m.Revision, h); !errors.Is(err, errContinuationConflict) {
					t.Fatalf("preparation overwrote an existing unreferenced handoff: %v", err)
				}
				afterHandoff, err := os.ReadFile(handoffPath)
				if err != nil || !bytes.Equal(afterHandoff, handoffBytes) {
					t.Fatalf("rejected preparation changed the durable handoff: %v", err)
				}
			}
		})
	}
}
