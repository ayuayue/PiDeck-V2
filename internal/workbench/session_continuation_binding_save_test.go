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

func TestSessionContinuationBindingSaveReturnsDurableState(t *testing.T) {
	for _, mode := range []string{"manifest-invalid", "manifest-oversize", "ready-revision", "unchanged"} {
		t.Run(mode, func(t *testing.T) {
			st, before, segment := continuationSwitchFixture(t)
			if mode == "ready-revision" {
				// A readable record may have no revision left for its next save.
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
			requested := segment
			switch mode {
			case "manifest-invalid":
				requested.Binding.NativeSessionID = ""
			case "manifest-oversize":
				requested.Binding.NativeSessionID = strings.Repeat("x", continuationRecordBytes)
			}
			got, bindErr := st.bindContinuationSwitch(context.Background(), before.token(), requested, context.Background().Err)
			want := before
			if mode == "ready-revision" || mode == "unchanged" {
				want.Manifest.Segments = append(append([]continuationSegment(nil), before.Manifest.Segments...), segment)
				want.Manifest.ActiveSegmentID = segment.ID
				want.Manifest.Revision++
			}
			if mode == "unchanged" {
				want.Handoff.Phase = continuationTargetReady
				want.Handoff.Revision++
				if bindErr != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("valid binding was not durable: active=%s phase=%s err=%v", got.Manifest.ActiveSegmentID, got.Handoff.Phase, bindErr)
				}
				assertContinuationSwitchUnchanged(t, st, got)
				return
			}
			wantError := "incomplete native binding"
			switch mode {
			case "manifest-oversize":
				wantError = "session continuation metadata exceeds size limit"
			case "ready-revision":
				wantError = "handoff revision exhausted"
			}
			if bindErr == nil || bindErr.Error() != wantError {
				t.Fatalf("binding did not reach its rejection boundary: %v", bindErr)
			}
			fresh := &store{dir: st.dir}
			assertContinuationSwitchUnchanged(t, fresh, want)
			afterHandoff, err := os.ReadFile(handoffPath)
			if err != nil || !bytes.Equal(afterHandoff, handoffBytes) {
				t.Fatalf("failed binding changed the handoff bytes: %v", err)
			}
			afterManifest, err := os.ReadFile(manifestPath)
			if err != nil || bytes.Equal(afterManifest, manifestBytes) == (mode == "ready-revision") {
				t.Fatalf("failed binding did not retain exactly its completed manifest write: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("failed binding returned an unsaved state: active=%s want=%s phase=%s want=%s manifestRevision=%d want=%d",
					got.Manifest.ActiveSegmentID, want.Manifest.ActiveSegmentID, got.Handoff.Phase, want.Handoff.Phase, got.Manifest.Revision, want.Manifest.Revision)
			}
			if mode == "ready-revision" {
				if _, err := fresh.bindContinuationSwitch(context.Background(), before.token(), segment, context.Background().Err); !errors.Is(err, errContinuationConflict) {
					t.Fatalf("old binding token was not fenced after the manifest write: %v", err)
				}
				lease := mustContinuationWriter(t, fresh, got)
				defer lease.Close()
				if _, err := fresh.claimContinuationSend(context.Background(), got.token(), lease, settledContinuationSource(got.Handoff.Generation)); err == nil {
					t.Fatal("partially saved binding granted send permission")
				}
				assertContinuationSwitchUnchanged(t, fresh, got)
				return
			}
			// This metadata-only fixture has no native sender. A corrected
			// binding can use the unchanged token without creating any session.
			retried, err := fresh.bindContinuationSwitch(context.Background(), got.token(), segment, context.Background().Err)
			if err != nil || retried.Handoff.Phase != continuationTargetReady || retried.Manifest.ActiveSegmentID != segment.ID {
				t.Fatalf("failed save corrupted the original binding token: phase=%s err=%v", retried.Handoff.Phase, err)
			}
			assertContinuationSwitchUnchanged(t, fresh, retried)
		})
	}
}
