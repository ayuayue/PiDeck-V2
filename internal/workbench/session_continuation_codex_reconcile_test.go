//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/remotewire"
)

// Only fixtures that never started an old sender may use this proof. It is not
// a process probe and must not be used by production recovery scheduling.
func stoppedContinuationCodexFixture(ctx context.Context) error { return ctx.Err() }

type continuationRecoveryPacket struct {
	Thread map[string]string  `json:"thread"`
	Pages  [][]map[string]any `json:"pages"`
	Mode   string             `json:"mode"`
}

func TestSessionContinuationCodexRecoveryProtocolFixture(t *testing.T) {
	path := os.Getenv("PIDECK_CODEX_RECOVERY_PACKET")
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	var packet continuationRecoveryPacket
	if err != nil || json.Unmarshal(raw, &packet) != nil {
		t.Fatal("invalid recovery fixture packet")
	}
	scanner, out := bufio.NewScanner(os.Stdin), json.NewEncoder(os.Stdout)
	threadReads := 0
	for scanner.Scan() {
		var msg struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				ThreadID, Cursor, ItemsView, SortDirection string
				IncludeTurns                               bool
			} `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			t.Fatal(err)
		}
		log, err := os.OpenFile(path+".log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = fmt.Fprintln(log, msg.Method)
		log.Close()
		if err != nil {
			t.Fatal(err)
		}
		var result any = map[string]any{}
		switch msg.Method {
		case "initialize":
		case "initialized":
			continue
		case "thread/read":
			threadReads++
			if msg.Params.ThreadID != packet.Thread["id"] || msg.Params.IncludeTurns {
				t.Fatal("invalid read request")
			}
			result = map[string]any{"thread": packet.Thread}
		case "thread/turns/list":
			if msg.Params.ThreadID != packet.Thread["id"] || msg.Params.ItemsView != "full" || msg.Params.SortDirection != "asc" {
				t.Fatal("invalid history request")
			}
			i := 0
			if msg.Params.Cursor != "" {
				i, err = strconv.Atoi(msg.Params.Cursor)
				if err != nil {
					t.Fatal(err)
				}
			}
			if packet.Mode == "disconnect" {
				return
			}
			var rows []map[string]any
			if i < len(packet.Pages) {
				rows = packet.Pages[i]
			}
			next := ""
			if i+1 < len(packet.Pages) {
				next = strconv.Itoa(i + 1)
			}
			if packet.Mode == "cursor-loop" {
				next = "1"
				rows = nil
			}
			result = map[string]any{"data": rows, "nextCursor": next}
		default:
			t.Fatalf("recovery attempted a non-read operation: %s", msg.Method)
		}
		loseProof := (packet.Mode == "proof-thread-first" && msg.Method == "thread/read" && threadReads == 1) ||
			(packet.Mode == "proof-thread-final" && msg.Method == "thread/read" && threadReads == 2) ||
			(packet.Mode == "proof-page-first" && msg.Method == "thread/turns/list" && msg.Params.Cursor == "") ||
			(packet.Mode == "proof-page-final" && msg.Method == "thread/turns/list" && msg.Params.Cursor != "")
		if loseProof {
			if err := os.WriteFile(path+".sender-active", []byte("old sender is not retired"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := out.Encode(map[string]any{"id": msg.ID, "result": result}); err != nil {
			t.Fatal(err)
		}
	}
}

func continuationCodexRecoveryFixture(t *testing.T) (*store, continuationSwitch, *continuationWriterLease, *continuationCodexPlan, string, continuationRecoveryPacket) {
	t.Helper()
	root, cwd := t.TempDir(), t.TempDir()
	path, home := filepath.Join(root, "history.json"), filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	plan, err := planContinuationCodex(cwd, os.Args[0], []string{"-test.run=^TestSessionContinuationCodexRecoveryProtocolFixture$"},
		[]string{"CODEX_HOME=" + home, "PIDECK_CODEX_RECOVERY_PACKET=" + path}, codexLaunchSettings{}, acpHooks{})
	if err != nil {
		t.Fatal(err)
	}
	st, m, draft := continuationContextFixture(t)
	draft.Target = plan.selection
	draft.Request.Images = []remotewire.Image{{Data: []byte{0, 1, 2}, MimeType: "image/png", Name: "current.png"}}
	h, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.prepareContinuationSwitch(context.Background(), m.Revision, h)
	if err != nil {
		t.Fatal(err)
	}
	binding := continuationNativeBinding{Driver: codexNativeID, Profile: plan.selection.Profile, Cwd: cwd, NativeSessionID: "recover-thread", NativePath: filepath.Join(home, "session.jsonl")}
	if err := os.WriteFile(binding.NativePath, []byte("native file stays unchanged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c = mustBindContinuationSwitch(t, st, c, continuationSegment{ID: h.TargetSegmentID, HandoffID: h.ID, Binding: binding})
	c = mustAdvanceContinuationSwitch(t, st, c, continuationSending, "")
	// A new store/lease models an owner restart after its prior sender exited.
	st = &store{dir: st.dir}
	lease := mustContinuationWriter(t, st, c)
	t.Cleanup(func() { lease.Close() })
	user := map[string]any{"id": "input", "type": "userMessage", "content": codexPromptInput(h.History+h.Request.Text, h.Request.Images)}
	native := map[string]any{"id": "recover-turn", "status": "completed", "itemsView": "full", "items": []any{
		user, map[string]any{"id": "reason", "type": "reasoning", "summary": []string{"saved thought"}},
		map[string]any{"id": "tool", "type": "commandExecution", "command": "test-command", "status": "completed", "aggregatedOutput": strings.Repeat("完整输出\n", 24000)},
		map[string]any{"id": "answer", "type": "agentMessage", "text": "native answer"},
	}}
	packet := continuationRecoveryPacket{Thread: map[string]string{"id": binding.NativeSessionID, "cwd": cwd, "path": binding.NativePath}, Pages: [][]map[string]any{nil, {native}}}
	writeContinuationRecoveryPacket(t, path, packet)
	return st, c, lease, plan, path, packet
}

func writeContinuationRecoveryPacket(t *testing.T, path string, packet continuationRecoveryPacket) {
	t.Helper()
	raw, err := json.Marshal(packet)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSessionContinuationCodexRecoveryRestoresTerminalHistoryWithoutNativeWrites(t *testing.T) {
	for _, status := range []string{"completed", "failed", "interrupted", "inProgress"} {
		t.Run(status, func(t *testing.T) {
			st, c, lease, plan, path, packet := continuationCodexRecoveryFixture(t)
			native := packet.Pages[1][0]
			native["status"] = status
			if status == "failed" {
				native["error"] = map[string]string{"message": "native failure"}
			}
			if status == "interrupted" {
				c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "recover-turn")
			}
			writeContinuationRecoveryPacket(t, path, packet)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			run, got, err := st.reconcileContinuationCodex(ctx, c.token(), lease, plan, stoppedContinuationCodexFixture)
			cleanupContinuationCodexRuntime(t, run)
			if err != nil {
				t.Fatal(err)
			}
			if got.Handoff.NativeTurnID != "recover-turn" {
				t.Fatal("lost positive native identity")
			}
			if status == "inProgress" {
				if got.Handoff.Phase != continuationAccepted || got.Manifest.PendingHandoffID == "" {
					t.Fatal("running request was completed")
				}
			} else {
				if got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != "" {
					t.Fatalf("recovery=%+v", got)
				}
				page, err := st.readContinuationTurns(c.Manifest.SessionID, c.Handoff.TargetSegmentID, continuationProjectionCursor{}, 2)
				if err != nil || len(page.Turns) != 1 {
					t.Fatalf("projection=%+v, %v", page, err)
				}
				snapshot := page.Turns[0]
				want := map[string]chat.Status{"completed": chat.Completed, "failed": chat.Failed, "interrupted": chat.Cancelled}[status]
				if snapshot.Status != want || snapshot.Final != "native answer" || snapshot.Prompt != c.Handoff.Request.Text || snapshot.sourceEntryID != "recover-turn" || snapshot.Model != "" || len(snapshot.Images) != 1 || len(snapshot.Steps[0].Tools[0].Output) < 256<<10 {
					t.Fatalf("incomplete snapshot: status=%v final=%q native=%q model=%q images=%d outputBytes=%d", snapshot.Status, snapshot.Final, snapshot.sourceEntryID, snapshot.Model, len(snapshot.Images), len(snapshot.Steps[0].Tools[0].Output))
				}
			}
			log, err := os.ReadFile(path + ".log")
			if err != nil || strings.Contains(string(log), "turn/start") || strings.Contains(string(log), "thread/resume") || strings.Contains(string(log), "thread/start") {
				t.Fatalf("native writes=%s,%v", log, err)
			}
			raw, err := os.ReadFile(packet.Thread["path"])
			if err != nil || string(raw) != "native file stays unchanged\n" {
				t.Fatal("native history was modified")
			}
			if _, _, err := st.reconcileContinuationCodex(ctx, c.token(), lease, plan, stoppedContinuationCodexFixture); err == nil {
				t.Fatal("reused stale recovery")
			}
		})
	}
}
