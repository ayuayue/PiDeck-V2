//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/remotewire"
)

func continuationCodexTerminalFixture(t *testing.T) (*store, continuationSwitch, *continuationWriterLease, turn) {
	t.Helper()
	st, c, segment := continuationSwitchFixture(t)
	c = mustBindContinuationSwitch(t, st, c, segment)
	c = mustAdvanceContinuationSwitch(t, st, c, continuationSending, "")
	c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "native-terminal")
	lease := mustContinuationWriter(t, st, c)
	t.Cleanup(func() { lease.Close() })
	p := newContinuationCodexProjection(c)
	p.bind("native-terminal", "native-model")
	p.accept("native-terminal", acpUpdate{SessionID: segment.Binding.NativeSessionID, Kind: "agent_message_chunk", Text: "persist me"}, false)
	p.accept("native-terminal", acpUpdate{SessionID: segment.Binding.NativeSessionID}, true)
	snapshot, err := p.finish(codexPromptResult{TurnID: "native-terminal", Terminal: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return st, c, lease, snapshot
}

func TestSessionContinuationCodexProjectionCommitRepairsInterruptedMetadataWithoutDuplication(t *testing.T) {
	for _, savedRefs := range []bool{false, true} {
		t.Run(map[bool]string{false: "after-journal", true: "after-manifest"}[savedRefs], func(t *testing.T) {
			st, c, lease, snapshot := continuationCodexTerminalFixture(t)
			// Fault boundary: native completion was projected, but the accepted
			// handoff was not advanced. Only storage repair is retried here.
			if _, err := st.appendContinuationTurn(c.Manifest.SessionID, c.Handoff.TargetSegmentID, snapshot); err != nil {
				t.Fatal(err)
			}
			if savedRefs {
				c.Manifest.Segments[1].FirstTurn, c.Manifest.Segments[1].LastTurn = snapshot.ID, snapshot.ID
				var err error
				c.Manifest, err = st.saveSessionContinuation(c.Manifest)
				if err != nil {
					t.Fatal(err)
				}
			}
			lease.mu.Lock()
			got, err := st.finishContinuationCodexProjection(context.Background(), c.token(), lease, snapshot)
			lease.mu.Unlock()
			if err != nil || got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != "" {
				t.Fatalf("metadata repair failed: %+v, %v", got, err)
			}
			page, err := st.readContinuationTurns(c.Manifest.SessionID, c.Handoff.TargetSegmentID, continuationProjectionCursor{}, 2)
			if err != nil || len(page.Turns) != 1 || page.Turns[0].Model != "native-model" {
				t.Fatalf("snapshot duplicated or changed: %+v, %v", page.Turns, err)
			}
		})
	}
}

func TestSessionContinuationCodexProjectionCommitRejectsUnrelatedSnapshotAndToken(t *testing.T) {
	for _, field := range []string{"generation", "revision", "native-turn", "request", "prompt", "images", "running", "system", "wrapper", "closed-writer"} {
		t.Run(field, func(t *testing.T) {
			st, c, lease, snapshot := continuationCodexTerminalFixture(t)
			token := c.token()
			switch field {
			case "generation":
				token.Generation++
			case "revision":
				token.ManifestRevision++
			case "native-turn":
				snapshot.sourceEntryID = "another-native-turn"
			case "request":
				snapshot.ID = "another-request"
			case "prompt":
				snapshot.Prompt += "modified"
			case "images":
				snapshot.Images = append(snapshot.Images, c.Handoff.Request.Images...)
				// The context fixture can have no images.
				snapshot.Images = append(snapshot.Images, remotewire.Image{Data: []byte{1}, MimeType: "image/png"})
			case "running":
				snapshot.Status = chat.Running
			case "system":
				snapshot.System = true
			case "wrapper":
				snapshot.sourcePrompt = c.Handoff.History + c.Handoff.Request.Text
			case "closed-writer":
				lease.Close()
			}
			lease.mu.Lock()
			_, err := st.finishContinuationCodexProjection(context.Background(), token, lease, snapshot)
			lease.mu.Unlock()
			if err == nil {
				t.Fatal("unrelated terminal snapshot was committed")
			}
			path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid snapshot wrote a projection: %v", err)
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationAccepted {
				t.Fatalf("invalid snapshot changed delivery: %+v, %v", h, err)
			}
		})
	}
}

func TestSessionContinuationCodexProjectionRejectsMissingNativeAttribution(t *testing.T) {
	_, c, _, _ := continuationCodexTerminalFixture(t)
	p := newContinuationCodexProjection(c)
	p.bind("native-terminal", "")
	p.accept("", acpUpdate{SessionID: p.sid, Kind: "agent_message_chunk", Text: "unattributed"}, false)
	p.accept("native-terminal", acpUpdate{SessionID: p.sid}, true)
	if _, err := p.finish(codexPromptResult{TurnID: "native-terminal", Terminal: true}, nil); err == nil {
		t.Fatal("unattributed native text became a verified transcript")
	}
}
