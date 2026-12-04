//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSessionContinuationHistoryLoadReportsBadPendingWithoutLosingHistory(t *testing.T) {
	for _, problem := range []string{"missing", "malformed", "future", "request-hash", "history-hash", "binding", "source", "phase", "journal-and-pending"} {
		t.Run(problem, func(t *testing.T) {
			st, c := continuationLoadSwitchFixture(t, "sending")
			path := filepath.Join(st.dir, "session-continuations", c.Manifest.SessionID, "handoffs", c.Handoff.ID+".json")
			h := c.Handoff
			switch problem {
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "malformed", "journal-and-pending":
				if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "future":
				h.Version++
			case "request-hash":
				h.Request.Text += " tampered"
			case "history-hash":
				h.HistoryHash = strings.Repeat("0", 64)
			case "binding":
				h.Target.Profile += "-other"
			case "source":
				h.SourceSegmentID = "missing-source"
			case "phase":
				// A non-prepared phase requires a bound target, not the source.
				m := c.Manifest
				m.ActiveSegmentID = h.SourceSegmentID
				raw, err := json.Marshal(m)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(path)), "manifest.json"), raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if problem != "missing" && problem != "malformed" && problem != "journal-and-pending" {
				raw, err := json.Marshal(h)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if problem == "journal-and-pending" {
				path := projectionFile(st, c.Manifest.SessionID, c.Handoff.SourceSegmentID)
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(raw, []byte("{")...), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := continuationLoadData(t, st, c.Manifest.SessionID)
			fresh := &store{dir: st.dir}
			manifests, failures := fresh.readSessionContinuationEntries()
			if len(failures) != 0 || len(manifests) != 1 || manifests[0].SessionID != c.Manifest.SessionID {
				t.Fatalf("bad pending released the catalog's logical/native identity claim: %+v, %+v", manifests, failures)
			}
			history, err := fresh.readContinuationHistoryForLoad(t.Context(), manifests[0])
			if err == nil || !strings.Contains(err.Error(), "read pending continuation switch:") ||
				len(history) != 1 || history[0].Prompt != "keep original files" {
				t.Fatalf("bad pending silently loaded or hid readable history: %+v, %v", history, err)
			}
			if problem == "journal-and-pending" && !strings.Contains(err.Error(), "read continuation segment") {
				t.Fatalf("pending error hid the damaged journal error: %v", err)
			}
			if problem == "missing" && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("missing handoff error identity was lost: %v", err)
			}
			if problem == "future" && !errors.Is(err, errContinuationVersion) {
				t.Fatalf("future version error identity was lost: %v", err)
			}
			if after := continuationLoadData(t, st, c.Manifest.SessionID); !reflect.DeepEqual(before, after) {
				t.Fatal("history loading repaired or overwrote damaged evidence")
			}
		})
	}
}

func TestSessionContinuationHistoryLoadChecksRevisionAndCancellation(t *testing.T) {
	st, m, _ := continuationContextFixture(t)
	if history, err := st.readContinuationHistoryForLoad(t.Context(), m); err != nil || len(history) != 0 {
		t.Fatalf("ordinary empty history without pending = %+v, %v", history, err)
	}
	stale := m
	var err error
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.readContinuationHistoryForLoad(t.Context(), stale); !errors.Is(err, errContinuationConflict) {
		t.Fatalf("stale manifest was accepted: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := st.readContinuationHistoryForLoad(ctx, m); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled empty history was accepted: %v", err)
	}
	owner, err := st.lockContinuationMetadata(t.Context(), m.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if _, err := (&store{dir: st.dir}).readContinuationHistoryForLoad(t.Context(), m); !errors.Is(err, errContinuationLeaseBusy) {
		t.Fatalf("history read bypassed metadata ownership: %v", err)
	}
}
