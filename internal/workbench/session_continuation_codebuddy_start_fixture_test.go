//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The absolute test executable is the entire provider; never resolve a CLI
// through PATH, install a package, or read the user's native session storage.
func TestSessionContinuationCodeBuddyStartupProtocolFixture(t *testing.T) {
	mode := os.Getenv("PIDECK_CODEBUDDY_START_FIXTURE")
	if mode == "" {
		return
	}
	cwd, _ := os.Getwd()
	commands := os.Getenv("PIDECK_CODEBUDDY_COMMANDS")
	log, err := os.OpenFile(commands, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		os.Exit(3)
	}
	defer log.Close()
	scan := bufio.NewScanner(os.Stdin)
	for scan.Scan() {
		var request struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Cwd        string `json:"cwd"`
				MCPServers []any  `json:"mcpServers"`
			} `json:"params"`
		}
		if json.Unmarshal(scan.Bytes(), &request) != nil {
			os.Exit(3)
		}
		fmt.Fprintln(log, request.Method)
		var result any
		switch request.Method {
		case "initialize":
			if mode == "initialize-hang" {
				continue
			}
			version := 1
			if mode == "wrong-version" {
				version = 99
			}
			result = map[string]any{"protocolVersion": version, "agentCapabilities": map[string]any{
				"loadSession": mode != "no-load", "promptCapabilities": map[string]bool{"image": mode != "no-image"}}}
		case "session/new":
			if request.Params.Cwd != cwd || request.Params.MCPServers == nil || len(request.Params.MCPServers) != 0 {
				os.Exit(3)
			}
			if mode == "new-hang" {
				continue
			}
			if mode == "disconnect" {
				os.Exit(0)
			}
			id := "new-codebuddy-native"
			switch mode {
			case "empty-id":
				id = ""
			case "traversal-id":
				id = "../escaped"
			case "subagent-id":
				id = "agent-child"
			}
			if mode != "missing-file" && id == "new-codebuddy-native" {
				home := os.Getenv("CODEBUDDY_CONFIG_DIR")
				if mode == "other-home" {
					home = home + "-other"
				}
				dir := filepath.Join(home, "projects", continuationCodeBuddyProject(cwd))
				if os.MkdirAll(dir, 0700) != nil {
					os.Exit(3)
				}
				content := []byte{}
				switch mode {
				case "metadata", "wrong-meta-id", "wrong-meta-cwd":
					metaID, metaCwd := id, cwd
					if mode == "wrong-meta-id" {
						metaID = "foreign"
					}
					if mode == "wrong-meta-cwd" {
						metaCwd = filepath.Dir(cwd)
					}
					content, _ = json.Marshal(map[string]any{"type": "session-meta", "sessionId": metaID, "cwd": metaCwd, "id": "meta-1", "meta": map[string]any{}})
					content = append(content, '\n')
				case "history":
					content = []byte("{\"type\":\"user\",\"sessionId\":\"new-codebuddy-native\"}\n")
				case "partial":
					content = []byte("{\"type\":")
				case "malformed":
					content = []byte("bad-json\n")
				case "oversized":
					content = make([]byte, (1<<20)+1)
				}
				path := filepath.Join(dir, id+".jsonl")
				if mode == "directory-file" {
					if os.Mkdir(path, 0700) != nil {
						os.Exit(3)
					}
				} else if mode != "existing-file" {
					if os.WriteFile(path, content, 0600) != nil {
						os.Exit(3)
					}
				}
			}
			result = map[string]any{"sessionId": id}
		case "session/prompt":
			promptFrame := append([]byte(nil), scan.Bytes()...)
			if mode != "prompt" {
				os.Exit(3)
			}
			var claim struct{ Store, Session, Handoff string }
			raw, readErr := os.ReadFile(filepath.Join(filepath.Dir(commands), "claim.json"))
			if readErr != nil || json.Unmarshal(raw, &claim) != nil {
				os.Exit(3)
			}
			st, storeErr := newStore(claim.Store)
			if storeErr != nil {
				os.Exit(3)
			}
			h, handoffErr := st.readSessionHandoff(claim.Session, claim.Handoff)
			if handoffErr != nil || h.Phase != continuationSending {
				os.Exit(3)
			}
			if os.WriteFile(filepath.Join(filepath.Dir(commands), "prompt.json"), append(scan.Bytes(), '\n'), 0600) != nil {
				os.Exit(3)
			}
			if sendMode := os.Getenv("PIDECK_CODEBUDDY_SEND_FIXTURE"); sendMode != "" {
				if sendMode == "ack-save-failed" {
					held, err := st.lockContinuationMetadata(context.Background(), h.SessionID)
					if err != nil {
						t.Fatal(err)
					}
					defer held.Close()
				}
				switch sendMode {
				case "disconnect":
					os.Exit(0)
				case "hang":
					continue
				case "permission":
					fmt.Fprintln(os.Stdout, `{"jsonrpc":"2.0","id":999,"method":"session/request_permission","params":{}}`)
				}
				if strings.HasPrefix(sendMode, "projection-permission-") {
					continuationCodeBuddyPermissionFixture(t, scan, promptFrame, sendMode, commands)
				}
				continuationCodeBuddySendNativeFixture(t, sendMode, promptFrame)
			}
			stopReason := "end_turn"
			if stop := os.Getenv("PIDECK_CODEBUDDY_SEND_FIXTURE"); strings.HasPrefix(stop, "projection-stop-") {
				stopReason = strings.TrimPrefix(stop, "projection-stop-")
			}
			if os.Getenv("PIDECK_CODEBUDDY_SEND_FIXTURE") == "unknown-stop" {
				stopReason = "future-stop-reason"
			} else if os.Getenv("PIDECK_CODEBUDDY_SEND_FIXTURE") == "projection-cancelled" {
				stopReason = "cancelled"
			}
			result = map[string]any{"stopReason": stopReason}
		default:
			os.Exit(3)
		}
		response, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
		fmt.Fprintln(os.Stdout, string(response))
	}
	os.Exit(0)
}

func continuationCodeBuddyStartFixture(t *testing.T, mode string, change ...func(*continuationHandoff)) (*store, continuationSwitch, *continuationWriterLease, *continuationCodeBuddyPlan, continuationSourceFiles, string) {
	t.Helper()
	root, cwd := t.TempDir(), t.TempDir()
	commands := filepath.Join(root, "commands.txt")
	plan, err := planContinuationCodeBuddy(cwd, os.Args[0], []string{"-test.run=^TestSessionContinuationCodeBuddyStartupProtocolFixture$"},
		[]string{"CODEBUDDY_CONFIG_DIR=" + filepath.Join(root, "home"), "PIDECK_CODEBUDDY_START_FIXTURE=" + mode, "PIDECK_CODEBUDDY_COMMANDS=" + commands})
	if err != nil {
		t.Fatal(err)
	}
	st, m, draft := continuationContextFixture(t)
	m.Segments[0].Binding.NativePath = filepath.Join(root, "source.jsonl")
	if err := os.WriteFile(m.Segments[0].Binding.NativePath, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	source, err := captureContinuationSource(context.Background(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	draft.Target = plan.selection
	for _, fn := range change {
		fn(&draft)
	}
	h, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.prepareContinuationSwitch(context.Background(), m.Revision, h)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := st.acquireContinuationWriter(context.Background(), m.SessionID, []continuationNativeBinding{m.Segments[0].Binding})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	return st, c, lease, plan, source, commands
}

func cleanupContinuationCodeBuddyRuntime(t *testing.T, run *continuationCodeBuddyRuntime) {
	t.Helper()
	if run == nil {
		return
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := run.stop(ctx); err != nil {
			t.Error(err)
		}
	})
}
