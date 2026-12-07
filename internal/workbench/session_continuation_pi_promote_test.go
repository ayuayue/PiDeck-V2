//go:build !js && !android && !ios

package workbench

import (
	"context"
	"testing"
)

func TestSessionContinuationPiPromoteRequiresDurableCompletion(t *testing.T) {
	_, accepted, run, _ := continuationPiProjectionFixture(t, "stop")
	if err := run.promote(accepted); err == nil {
		t.Fatal("accepted target became writable before projection completed")
	}
	forged := accepted
	forged.Handoff.Phase = continuationCompleted
	forged.Manifest.PendingHandoffID = ""
	forged.Manifest.ActiveSegmentID = forged.Handoff.TargetSegmentID
	if err := run.promote(forged); err == nil {
		t.Fatal("caller-fabricated completion unlocked native input")
	}
	completed, err := run.complete(context.Background(), accepted.token())
	if err != nil {
		t.Fatal(err)
	}
	run.client.mu.Lock()
	p := run.client.continuationPrompt
	p.verified = false
	run.client.mu.Unlock()
	if err := run.promote(completed); err == nil {
		t.Fatal("unverified target became writable")
	}
	run.client.mu.Lock()
	p.verified = true
	run.client.pending["outstanding"] = make(chan response, 1)
	run.client.mu.Unlock()
	if err := run.promote(completed); err == nil {
		t.Fatal("outstanding native request was ignored")
	}
	run.client.mu.Lock()
	delete(run.client.pending, "outstanding")
	run.client.mu.Unlock()
	if err := run.promote(completed); err != nil {
		t.Fatal(err)
	}
	run.client.mu.Lock()
	defer run.client.mu.Unlock()
	if run.client.continuationPrompt != nil || run.client.continuationSource != nil {
		t.Fatal("completed target retained its one-shot native input fence")
	}
	if err := run.client.checkContinuationCall(nil, map[string]any{"type": "get_state"}); err != nil {
		t.Fatal("ordinary target calls remained blocked", err)
	}
}

func TestSessionContinuationPiPromoteRejectsRetiredRuntime(t *testing.T) {
	_, accepted, run, _ := continuationPiProjectionFixture(t, "stop")
	completed, err := run.complete(context.Background(), accepted.token())
	if err != nil {
		t.Fatal(err)
	}
	run.stop(context.Background())
	if err := run.promote(completed); err == nil {
		t.Fatal("retired native runtime became writable")
	}
}
