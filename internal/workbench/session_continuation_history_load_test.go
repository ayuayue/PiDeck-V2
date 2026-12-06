//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

const continuationLoadTestTimeout = 3 * time.Second

func continuationLoadSwitchFixture(t *testing.T, phase string) (*store, continuationSwitch) {
	t.Helper()
	st, c, segment := continuationSwitchFixture(t)
	return st, continuationLoadSwitchInPhase(t, st, c, segment, phase)
}

func continuationLoadSwitchInPhase(t *testing.T, st *store, c continuationSwitch, segment continuationSegment, phase string) continuationSwitch {
	t.Helper()
	var err error
	switch phase {
	case "prepared":
		return c
	case "bound-prepared":
		m := c.Manifest
		m.Segments = append(m.Segments, segment)
		m.ActiveSegmentID = segment.ID
		c.Manifest, err = st.saveSessionContinuation(m)
	default:
		c = mustBindContinuationSwitch(t, st, c, segment)
		if phase != "target_ready" && phase != "failed" {
			c = mustAdvanceContinuationSwitch(t, st, c, continuationSending, "")
			if phase == "delivery_unknown" {
				c = mustAdvanceContinuationSwitch(t, st, c, continuationDeliveryUnknown, "")
			} else if phase != "sending" {
				c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "native-ack")
			}
		}
		if phase == "completed" || phase == "failed" {
			h := c.Handoff
			h.Phase = continuationHandoffPhase(phase)
			c.Handoff, err = st.saveSessionHandoff(h)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Snapshot only owned session data, not coordination lock files.
func continuationLoadData(t *testing.T, st *store, id string) map[string]string {
	t.Helper()
	dir := filepath.Join(st.dir, "session-continuations", id)
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		files[path] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestSessionContinuationHistoryLoadKeepsPendingPhasesReadOnly(t *testing.T) {
	for _, phase := range []string{"prepared", "bound-prepared", "target_ready", "sending", "delivery_unknown", "accepted", "completed", "failed"} {
		t.Run(phase, func(t *testing.T) {
			st, c := continuationLoadSwitchFixture(t, phase)
			// Browsing is allowed while another owner retains all native writers.
			writer := mustContinuationWriter(t, st, c)
			defer writer.Close()
			before := continuationLoadData(t, st, c.Manifest.SessionID)
			fresh := &store{dir: st.dir}
			ctx, cancel := context.WithTimeout(t.Context(), continuationLoadTestTimeout)
			defer cancel()
			history, err := fresh.readContinuationHistoryForLoad(ctx, c.Manifest)
			if err != nil || len(history) != 1 || history[0].Prompt != "keep original files" ||
				history[0].continuationSource == nil || history[0].continuationSource.TurnID != "source-turn" {
				t.Fatalf("ordinary load lost readable source history: %+v, %v", history, err)
			}
			if after := continuationLoadData(t, st, c.Manifest.SessionID); !reflect.DeepEqual(before, after) {
				t.Fatal("history browsing recovered or rewrote a pending switch")
			}
			if other, err := fresh.acquireContinuationWriter(ctx, c.Manifest.SessionID, []continuationNativeBinding{c.Manifest.Segments[0].Binding}); !errors.Is(err, errContinuationLeaseBusy) {
				if other != nil {
					other.Close()
				}
				t.Fatalf("history load released the active writer: %v", err)
			}
		})
	}
}
