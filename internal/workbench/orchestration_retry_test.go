//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/orchestration"
)

func TestDelegationRetryUsesFreshSessionAndFrozenWorktree(t *testing.T) {
	t.Setenv("PIDECK_FAKE_ACP", "1")
	t.Setenv("PIDECK_FAKE_ACP_UI", "1")
	t.Setenv("PIDECK_FAKE_ACP_PERMISSION", "0")
	a, screen, parent, _, _ := orchestrationFixture(t)
	repo := parent.WS
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init")
	git("config", "user.name", "PiDeck Test")
	git("config", "user.email", "test@example.invalid")
	if err := os.WriteFile(filepath.Join(repo, "source.txt"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "source.txt")
	git("commit", "-m", "base")
	base := git("rev-parse", "HEAD")
	if err := os.MkdirAll(a.acpDir(), 0700); err != nil {
		t.Fatal(err)
	}
	preset, err := json.Marshal(map[string]any{"presets": []acpPreset{{ID: "retry-test", Name: "Retry Test", Command: os.Args[0], Args: []string{"-test.run=^TestFakeACPAgent$"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.acpDir(), "retry-test.json"), preset, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	screen.Post(func() { parent.turns.Set([]turn{{ID: "retry-turn", Start: start, Status: chat.Running}}) })
	screen.Settle()
	scope := orchestration.Scope{Owner: parent.ID, Grant: "retry-turn", Project: repo, Deadline: start.Add(time.Hour)}
	config, err := orchestration.Resolve(scope, orchestration.Request{RequestID: "first", Prompt: "Review source.txt", Selection: orchestration.Selection{Backend: "acp", Instance: "retry-test", Model: "opus"}}, nil, orchestration.Selection{})
	if err != nil {
		t.Fatal(err)
	}
	previous := orchestration.Task{ID: "0123456789abcdef0123456789abcdef", Revision: 1, Scope: scope, Hash: orchestration.RequestHash(scope, config), State: orchestration.Failed,
		Configuration: config, Attempt: &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: "abcdef0123456789abcdef0123456789", Number: 1, Fence: 1},
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(), Deadline: scope.Deadline, Stopped: true, Error: "prior stopped execution", Output: "old evidence"}
	previous.Workspace, previous.BaseCommit, err = prepareDelegationWorkspace(ctx, a.dataDir, previous)
	if err != nil {
		t.Fatal(err)
	}
	previous.SessionID = "delegate-" + previous.ID
	if _, _, err := store.Create(ctx, previous, 4, 32); err != nil {
		t.Fatal(err)
	}
	previous, err = store.Get(ctx, parent.ID, previous.ID)
	if err != nil {
		t.Fatal(err)
	}
	var oldWorker *session
	var before int
	screen.Post(func() {
		oldWorker = a.blankSession(previous.SessionID, a.workspaceOf(repo), "Old execution")
		oldWorker.WS, oldWorker.Parent = previous.Workspace, parent.ID
		before = len(a.byID)
	})
	screen.Settle()
	// A changed caller HEAD must not change the retry input or the old worktree.
	if err := os.WriteFile(filepath.Join(repo, "source.txt"), []byte("new caller commit"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "source.txt")
	git("commit", "-m", "later")
	request := delegationRetryInput{ID: previous.ID, RequestID: "retry-1", Expected: *previous.Attempt}
	second := decodeRetryTask(t, callRetryMCP(t, a, screen, ctx, parent, request))
	var final orchestration.Task
	screen.WaitUntil(15*time.Second, func() bool {
		final, err = e.Status(ctx, parent.ID, previous.ID)
		return err != nil || final.State.Terminal()
	})
	if err != nil || final.State != orchestration.Completed || !final.Stopped || !final.Configuration.Confirmed || final.Configuration.Effective.Model != "opus" || !strings.Contains(final.Output, "hello") {
		t.Fatalf("retry failed: %+v %v", final, err)
	}
	if final.SessionID == previous.SessionID || final.Workspace == previous.Workspace || final.InputCommit != base || final.BaseCommit != base || *final.Attempt != *second.Attempt || !reflect.DeepEqual(final.Configuration.Resolved, previous.Configuration.Resolved) {
		t.Fatalf("retry reused execution or changed frozen input: %+v", final)
	}
	for _, path := range []string{previous.Workspace, final.Workspace} {
		content, err := os.ReadFile(filepath.Join(path, "source.txt"))
		if err != nil || string(content) != "original" {
			t.Fatalf("worktree lost original input: %q %v", content, err)
		}
	}
	if got := decodeRetryTask(t, callRetryMCP(t, a, screen, ctx, parent, request)); got.State != final.State || got.SessionID != final.SessionID {
		t.Fatalf("duplicate retry changed execution: %+v", got)
	}
	rebound := request
	rebound.Expected = *final.Attempt
	if result := callRetryMCP(t, a, screen, ctx, parent, rebound); !result.IsError {
		t.Fatal("retry request rebound to a different execution")
	}
	rebound.RequestID = "third-attempt"
	if result := callRetryMCP(t, a, screen, ctx, parent, rebound); !result.IsError {
		t.Fatal("third execution admitted")
	}
	screen.Post(func() { parent.turns.Set([]turn{{ID: scope.Grant, Start: start, Status: chat.Completed}}) })
	screen.Settle()
	if result := callRetryMCP(t, a, screen, ctx, parent, request); !result.IsError {
		t.Fatal("ended parent turn authorized another retry call")
	}
	screen.Post(func() {
		worker := a.byID[final.SessionID]
		if a.byID[previous.SessionID] != oldWorker || len(oldWorker.turns.GetUntracked()) != 0 || worker == nil || worker == oldWorker || worker.orchestrationID != previous.ID || len(a.byID) != before+1 {
			t.Error("retry reused old session or launched duplicate worker")
		}
		if delegationTaskID(final.SessionID) != previous.ID {
			t.Error("retry archive lost host ownership")
		}
	})
	screen.Settle()
	history, err := e.Attempts(ctx, parent.ID, previous.ID, 0, 10)
	if err != nil || len(history) != 2 || !reflect.DeepEqual(history[0].Task, previous) || !reflect.DeepEqual(history[1].Task, final) {
		t.Fatalf("retry replaced old evidence: %+v %v", history, err)
	}
}

func TestDelegationRetryIdentityRejectsMalformedPaths(t *testing.T) {
	const taskID = "0123456789abcdef0123456789abcdef"
	const attemptID = "abcdef0123456789abcdef0123456789"
	for _, id := range []string{"delegate-" + taskID, "delegate-" + taskID + "-" + attemptID} {
		if got := delegationTaskID(id); got != taskID {
			t.Fatalf("archive ownership lost: %s %s", id, got)
		}
	}
	for _, id := range []string{"delegate-" + taskID + "-", "delegate-" + taskID + "-../" + attemptID, "delegate-" + taskID + "-" + attemptID + "-extra"} {
		if got := delegationTaskID(id); got != "" {
			t.Fatalf("malformed archive accepted: %s", id)
		}
	}
	task := orchestration.Task{ID: taskID, InputCommit: strings.Repeat("a", 40), Attempt: &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: attemptID, Number: 2, Fence: 2}}
	if _, err := delegationExecutionID(task); err == nil {
		t.Fatal("second execution without retry receipt was accepted")
	}
	task.Retry = &orchestration.RetryRequest{RequestID: "retry", Expected: orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: taskID, Number: 1, Fence: 1}}
	if got, err := delegationExecutionID(task); err != nil || got != taskID+"-"+attemptID {
		t.Fatalf("valid execution identity rejected: %s %v", got, err)
	}
	task.Attempt.ID = "../../outside"
	if _, _, err := prepareDelegationWorkspace(context.Background(), t.TempDir(), task); err == nil {
		t.Fatal("malformed retry reached Git or filesystem preparation")
	}
}
