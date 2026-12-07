//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSessionContinuationAcknowledgementSaveReturnsDurableState(t *testing.T) {
	for _, phase := range []continuationHandoffPhase{continuationSending, continuationDeliveryUnknown} {
		for _, mode := range []string{"missing-id", "oversize-record", "unchanged"} {
			t.Run(string(phase)+"/"+mode, func(t *testing.T) {
				st, before, segment := continuationSwitchFixture(t)
				before = mustBindContinuationSwitch(t, st, before, segment)
				before = mustAdvanceContinuationSwitch(t, st, before, continuationSending, "")
				if phase == continuationDeliveryUnknown {
					before = mustAdvanceContinuationSwitch(t, st, before, continuationDeliveryUnknown, "")
				}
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
				entryID := "verified-native-entry"
				switch mode {
				case "missing-id":
					entryID = ""
				case "oversize-record":
					// Rejected by the actual record writer, after phase validation.
					entryID = strings.Repeat("x", continuationRecordBytes)
				}
				got, saveErr := st.advanceContinuationSwitch(context.Background(), before.token(), continuationAccepted, entryID)
				if mode == "unchanged" {
					if saveErr != nil || got.Handoff.Phase != continuationAccepted || got.Handoff.NativeTurnID != entryID ||
						got.Handoff.Revision != before.Handoff.Revision+1 || !reflect.DeepEqual(got.Manifest, before.Manifest) {
						t.Fatalf("valid acknowledgement was not durable: phase=%s revision=%d err=%v", got.Handoff.Phase, got.Handoff.Revision, saveErr)
					}
					assertContinuationSwitchUnchanged(t, st, got)
					return
				}
				wantError := "accepted handoff lacks native turn acknowledgement"
				if mode == "oversize-record" {
					wantError = "session continuation metadata exceeds size limit"
				}
				if saveErr == nil || saveErr.Error() != wantError {
					t.Fatalf("acknowledgement did not reach its rejection boundary: %v", saveErr)
				}
				assertContinuationSwitchUnchanged(t, st, before)
				for path, want := range map[string][]byte{manifestPath: manifestBytes, handoffPath: handoffBytes} {
					after, err := os.ReadFile(path)
					if err != nil || !bytes.Equal(after, want) {
						t.Fatalf("rejected acknowledgement changed durable bytes: %s, %v", path, err)
					}
				}
				if !reflect.DeepEqual(got, before) {
					t.Fatalf("rejected acknowledgement returned an unsaved state: phase=%s want=%s revision=%d want=%d nativeIDBytes=%d",
						got.Handoff.Phase, before.Handoff.Phase, got.Handoff.Revision, before.Handoff.Revision, len(got.Handoff.NativeTurnID))
				}
				// No native sender exists in this metadata-only fixture. Recovery
				// must remain unconfirmed until separate positive receipt evidence.
				fresh := &store{dir: st.dir}
				recovered, err := fresh.recoverInterruptedContinuationSwitch(context.Background(), got.token(), continuationFixtureSenderStopped)
				if err != nil || recovered.Handoff.Phase != continuationDeliveryUnknown || recovered.Handoff.NativeTurnID != "" ||
					!reflect.DeepEqual(recovered.Manifest, before.Manifest) {
					t.Fatalf("rejected acknowledgement became confirmed on recovery: phase=%s err=%v", recovered.Handoff.Phase, err)
				}
				accepted, err := fresh.advanceContinuationSwitch(context.Background(), recovered.token(), continuationAccepted, "verified-native-entry")
				if err != nil || accepted.Handoff.Phase != continuationAccepted || accepted.Handoff.NativeTurnID != "verified-native-entry" {
					t.Fatalf("explicit positive receipt could not reconcile: phase=%s err=%v", accepted.Handoff.Phase, err)
				}
				assertContinuationSwitchUnchanged(t, fresh, accepted)
			})
		}
	}
}
