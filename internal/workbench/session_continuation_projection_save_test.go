//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func continuationProjectionSaveFixture(t *testing.T, driver string) (*store, continuationSwitch, func(continuationSwitchToken) (continuationSwitch, error), []string) {
	t.Helper()
	ctx := context.Background()
	switch driver {
	case "pi":
		st, c, run, commands := continuationPiProjectionFixture(t, "stop")
		return st, c, func(token continuationSwitchToken) (continuationSwitch, error) {
			run.store = &store{dir: st.dir}
			return run.complete(ctx, token)
		}, []string{c.Manifest.Segments[0].Binding.NativePath, run.binding.NativePath, commands}
	case "codebuddy":
		st, c, run, commands := continuationCodeBuddyProjectionFixture(t, "projection-normal")
		return st, c, func(token continuationSwitchToken) (continuationSwitch, error) {
			run.store = &store{dir: st.dir}
			return run.complete(ctx, token)
		}, []string{c.Manifest.Segments[0].Binding.NativePath, run.binding.NativePath, commands}
	case "codex":
		// This storage fixture supplies an attributed event snapshot; it
		// does not start a native process or establish process-exit proof.
		st, c, lease, snapshot := continuationCodexTerminalFixture(t)
		return st, c, func(token continuationSwitchToken) (continuationSwitch, error) {
			lease.mu.Lock()
			defer lease.mu.Unlock()
			return (&store{dir: st.dir}).finishContinuationCodexProjection(ctx, token, lease, snapshot)
		}, nil
	default:
		t.Fatalf("unknown projection driver %q", driver)
		return nil, continuationSwitch{}, nil, nil
	}
}

func TestSessionContinuationProjectionSaveReturnsDurableState(t *testing.T) {
	for _, driver := range []string{"pi", "codex", "codebuddy"} {
		for _, stage := range []string{"manifest-revision", "handoff-revision", "unchanged"} {
			t.Run(driver+"/"+stage, func(t *testing.T) {
				st, before, project, nativePaths := continuationProjectionSaveFixture(t, driver)
				if stage != "unchanged" {
					root, err := st.continuationRoot(false)
					if err != nil {
						t.Fatal(err)
					}
					if stage == "manifest-revision" {
						before.Manifest.Revision = ^uint64(0)
						err = writeContinuationRecord(root, filepath.Join(before.Manifest.SessionID, "manifest.json"), before.Manifest)
					} else {
						before.Handoff.Revision = ^uint64(0)
						err = writeContinuationRecord(root, filepath.Join(before.Manifest.SessionID, "handoffs", before.Handoff.ID+".json"), before.Handoff)
					}
					closeErr := root.Close()
					if err != nil || closeErr != nil {
						t.Fatalf("seed projection save boundary: %v, %v", err, closeErr)
					}
				}
				assertContinuationSwitchUnchanged(t, st, before)
				readFile := func(path string) []byte {
					t.Helper()
					data, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					return data
				}
				manifestPath := filepath.Join(st.dir, "session-continuations", before.Manifest.SessionID, "manifest.json")
				handoffPath := filepath.Join(st.dir, "session-continuations", before.Manifest.SessionID, "handoffs", before.Handoff.ID+".json")
				manifestBytes, handoffBytes := readFile(manifestPath), readFile(handoffPath)
				nativeBytes := make(map[string][]byte, len(nativePaths))
				for _, path := range nativePaths {
					nativeBytes[path] = readFile(path)
				}
				defer func() {
					for path, data := range nativeBytes {
						if !bytes.Equal(readFile(path), data) {
							t.Errorf("projection save changed native history or sent another command: %s", path)
						}
					}
				}()
				got, projectErr := project(before.token())
				fresh := &store{dir: st.dir}
				m, err := fresh.readSessionContinuation(before.Manifest.SessionID)
				if err != nil {
					t.Fatal(err)
				}
				h, err := fresh.readSessionHandoff(before.Manifest.SessionID, before.Handoff.ID)
				if err != nil {
					t.Fatal(err)
				}
				durable := continuationSwitch{Manifest: m, Handoff: h}
				if stage == "unchanged" {
					if projectErr != nil || m.PendingHandoffID != "" || h.Phase != continuationCompleted ||
						m.Revision != before.Manifest.Revision+2 || h.Revision != before.Handoff.Revision+1 {
						t.Fatalf("normal projection did not finish its durable writes: phase=%s pending=%q err=%v", h.Phase, m.PendingHandoffID, projectErr)
					}
				} else {
					wantError := "continuation revision exhausted"
					if stage == "handoff-revision" {
						wantError = "handoff revision exhausted"
					}
					if projectErr == nil || projectErr.Error() != wantError {
						t.Fatalf("projection did not reach the real save rejection: %v", projectErr)
					}
					if m.PendingHandoffID != before.Handoff.ID || !reflect.DeepEqual(h, before.Handoff) || !bytes.Equal(readFile(handoffPath), handoffBytes) {
						t.Fatal("rejected projection changed delivery or cleared pending")
					}
					if stage == "manifest-revision" {
						if !reflect.DeepEqual(m, before.Manifest) || !bytes.Equal(readFile(manifestPath), manifestBytes) {
							t.Fatal("rejected reference save changed the durable manifest")
						}
					} else if m.Revision != before.Manifest.Revision+1 || m.Segments[1].FirstTurn != before.Handoff.Request.TurnID || m.Segments[1].LastTurn != before.Handoff.Request.TurnID {
						t.Fatal("failed completion lost the already-saved target references")
					}
				}
				if !reflect.DeepEqual(got, durable) {
					t.Fatalf("projection returned an unsaved state: phase=%s want=%s first=%q want=%q pending=%q err=%v",
						got.Handoff.Phase, durable.Handoff.Phase, got.Manifest.Segments[1].FirstTurn, durable.Manifest.Segments[1].FirstTurn, got.Manifest.PendingHandoffID, projectErr)
				}
				journalPath := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(before.Manifest.SessionID, before.Handoff.TargetSegmentID))
				journal := readFile(journalPath)
				page, err := fresh.readContinuationTurns(before.Manifest.SessionID, before.Handoff.TargetSegmentID, continuationProjectionCursor{}, 2)
				if err != nil || len(page.Turns) != 1 || page.Turns[0].ID != before.Handoff.Request.TurnID {
					t.Fatalf("projection lost or duplicated the terminal journal: %v", err)
				}
				if stage != "unchanged" {
					// Reopen storage and retry only the frozen projection. A
					// failed save does not permit replaying native input.
					manifestBytes = readFile(manifestPath)
					retried, err := project(got.token())
					if err == nil || err.Error() != projectErr.Error() || !reflect.DeepEqual(retried, durable) ||
						!bytes.Equal(readFile(manifestPath), manifestBytes) || !bytes.Equal(readFile(handoffPath), handoffBytes) ||
						!bytes.Equal(readFile(journalPath), journal) {
						t.Fatalf("explicit storage retry changed the durable boundary: %v", err)
					}
					assertContinuationSwitchUnchanged(t, fresh, durable)
				}
			})
		}
	}
}
