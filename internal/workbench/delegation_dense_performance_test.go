//go:build !js && !android && !ios

package workbench

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

// This separate dense-v1 fixture leaves the sparse loaded-transcript v1 intact.
// Every turn owns one task with a long result and a valid quoted agent ID.
func denseDelegationFixture(count int, background bool) []turn {
	turns := make([]turn, count)
	result := strings.Repeat("completed task result\n", 64)
	for i := range turns {
		output := result + fmt.Sprintf("Agent ID: worker-%06d\n", i)
		if background {
			output = "Agent started in background.\n" + output
		}
		turns[i] = turn{ID: fmt.Sprintf("source-%06d", i), Steps: []turnStep{{Tools: []toolRun{{
			CallID: fmt.Sprintf("call-%06d", i), Name: "Agent", Action: "子代理",
			Detail: "dense fixture task", Output: output, Status: chat.Completed,
		}}}}}
	}
	return turns
}

func TestDenseDelegationFixture(t *testing.T) {
	for _, background := range []bool{false, true} {
		t.Run(fmt.Sprintf("background=%v", background), func(t *testing.T) {
			turns := denseDelegationFixture(500, background)
			hash := remotePerformanceHash(t, turns)
			t.Logf("fixture=dense-v1 background=%v turns=500 sha256=%s", background, hash)
			wantHash := "c0b8148b3d38f409eec1b1520bdcd57b8282baedfddd821373f1eca927e49a18"
			if background {
				wantHash = "b17cb01f12d99bdb3593c96e9934b30bc13dd6bcd595c801922eb501de433448"
			}
			if hash != wantHash {
				t.Fatalf("dense-v1 fixture changed: want sha256=%s", wantHash)
			}
			// A quoted ID on a foreground result does not turn it into a receipt.
			turns = append(turns, turn{ID: "notice", Prompt: "[acp_delegate FAILED] runId `worker-000000`"})
			entries := snapshotRemoteTranscript(turns, 0).delegations(nil)
			if len(entries) != 500 {
				t.Fatalf("got %d tasks, want 500", len(entries))
			}
			for i, entry := range entries {
				state := "completed"
				if background {
					state = "background"
					if i == 0 {
						state = "failed"
					}
				}
				if entry.ID != fmt.Sprintf("call-%06d", i) || entry.Turn != i ||
					entry.Name != "dense fixture task" || entry.State != state {
					t.Fatalf("task %d = %+v; want original ID/navigation/name and state %s", i, entry, state)
				}
			}
		})
	}
}

func TestDelegationOutputIDsPreserveNonBackgroundState(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status chat.Status
		error  bool
		want   string
	}{
		{"completed", chat.Completed, false, "completed"},
		{"running", chat.Running, false, "running"},
		{"waiting", chat.Waiting, false, "waiting"},
		{"failed", chat.Failed, false, "failed"},
		{"cancelled", chat.Cancelled, false, "stopped"},
		{"error", chat.Completed, true, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turns := []turn{{ID: "source", Steps: []turnStep{{Tools: []toolRun{{
				CallID: "task", Name: "Agent", Action: "子代理", Output: "quoted runId `worker-1`",
				Status: tc.status, IsError: tc.error,
			}}}}}, {ID: "notice", Prompt: "[acp_delegate completed] runId `worker-1`"}}
			entries := remoteDelegations(turns, nil)
			if len(entries) != 1 || entries[0].State != tc.want || entries[0].Turn != 0 {
				t.Fatalf("tasks = %+v; want state %s at source 0", entries, tc.want)
			}
		})
	}
}

func BenchmarkDenseDelegationProjection(b *testing.B) {
	for _, count := range []int{500, 5_000} {
		for _, background := range []bool{false, true} {
			b.Run(fmt.Sprintf("turns=%d/background=%v", count, background), func(b *testing.B) {
				snapshot := snapshotRemoteTranscript(denseDelegationFixture(count, background), 0)
				if entries := snapshot.delegations(nil); len(entries) != count {
					b.Fatalf("got %d tasks, want %d", len(entries), count)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					remotePerformanceSink = snapshot.delegations(nil)
				}
			})
		}
	}
}
