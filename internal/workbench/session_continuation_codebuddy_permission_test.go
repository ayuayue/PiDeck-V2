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

func continuationCodeBuddyPermissionFixture(t *testing.T, scan *bufio.Scanner, prompt []byte, mode, commands string) {
	t.Helper()
	var sent struct {
		Params struct {
			SessionID string `json:"sessionId"`
		} `json:"params"`
	}
	if json.Unmarshal(prompt, &sent) != nil {
		t.Fatal("invalid permission fixture prompt")
	}
	record := continuationPermissionFrame(999)
	record["params"].(map[string]any)["sessionId"] = sent.Params.SessionID
	raw, _ := json.Marshal(record)
	fmt.Fprintln(os.Stdout, string(raw))
	if !scan.Scan() {
		os.Exit(3)
	}
	var response struct {
		ID     int `json:"id"`
		Result struct {
			Outcome struct {
				Outcome  string `json:"outcome"`
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		} `json:"result"`
	}
	if json.Unmarshal(scan.Bytes(), &response) != nil || response.ID != 999 {
		os.Exit(3)
	}
	want := strings.TrimPrefix(mode, "projection-permission-")
	if want == "cancel" {
		if response.Result.Outcome.Outcome != "cancelled" || response.Result.Outcome.OptionID != "" {
			os.Exit(3)
		}
	} else {
		choice := "yes"
		if want == "reject" {
			choice = "no"
		}
		if response.Result.Outcome.Outcome != "selected" || response.Result.Outcome.OptionID != choice {
			os.Exit(3)
		}
	}
	if os.WriteFile(filepath.Join(filepath.Dir(commands), "permission.json"), append(scan.Bytes(), '\n'), 0600) != nil {
		os.Exit(3)
	}
}

func TestSessionContinuationCodeBuddyPermissionPreservesReceiptAndProjection(t *testing.T) {
	for _, mode := range []string{"allow", "reject", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, _, commands := continuationCodeBuddySendFixture(t, "projection-permission-"+mode)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			calls := 0
			got, err := run.sendWithPermission(ctx, c.token(), settledContinuationSource(c.Handoff.Generation), func(_ context.Context, req acpPermission) (string, error) {
				calls++
				if req.SessionID != run.binding.NativeSessionID || req.ToolID != "tool-1" {
					return "", fmt.Errorf("wrong permission identity: %+v", req)
				}
				// A fresh reader must already observe the durable sending intent.
				h, err := (&store{dir: st.dir}).readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
				if err != nil || h.Phase != continuationSending {
					return "", fmt.Errorf("permission before sending: %s, %v", h.Phase, err)
				}
				switch mode {
				case "reject":
					return "no", nil
				case "cancel":
					return "", nil
				default:
					return "yes", nil
				}
			})
			if err != nil || got.Handoff.Phase != continuationAccepted || calls != 1 {
				t.Fatalf("permission send = %+v, %v, calls %d", got.Handoff, err, calls)
			}
			completed, err := run.complete(ctx, got.token())
			if err != nil {
				t.Fatal(err)
			}
			history, err := st.readContinuationHistory(ctx, completed.Manifest)
			if err != nil || len(history) == 0 {
				t.Fatalf("permission lost ordinary history: %+v, %v", history, err)
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Count(string(log), "session/prompt\n") != 1 {
				t.Fatalf("permission replayed prompt: %q, %v", log, err)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(commands), "permission.json")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
