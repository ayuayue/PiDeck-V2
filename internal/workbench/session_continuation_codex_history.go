//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"time"
)

// Reads through a separately initialized connection. No resume, create, prompt,
// approval or interrupt operation is needed to inspect a persisted thread.
func readContinuationCodexTurn(ctx context.Context, client *acpClient, c continuationSwitch,
	binding continuationNativeBinding, plan *continuationCodexPlan, check func() error) (codexTurn, error) {
	if check == nil {
		return codexTurn{}, errors.New("Codex history requires sender retirement evidence")
	}
	checkThread := func() error {
		if err := check(); err != nil {
			return err
		}
		var out struct {
			Thread struct {
				ID, Cwd, Path string
			} `json:"thread"`
		}
		if err := client.callContext(ctx, "thread/read", map[string]any{
			"threadId": binding.NativeSessionID, "includeTurns": false,
		}, &out, 10*time.Second); err != nil {
			return err
		}
		if err := check(); err != nil {
			return err
		}
		if out.Thread.ID != binding.NativeSessionID || out.Thread.Cwd == "" || !samePath(out.Thread.Cwd, binding.Cwd) {
			return errors.New("Codex recovery thread identity or workspace mismatch")
		}
		if binding.NativePath != "" && (out.Thread.Path == "" || !samePath(out.Thread.Path, binding.NativePath)) {
			return errors.New("Codex recovery transcript path mismatch")
		}
		return plan.checkNativePath(out.Thread.Path)
	}
	if err := checkThread(); err != nil {
		return codexTurn{}, err
	}
	seenIDs, cursors := map[string]bool{}, map[string]bool{}
	cursor := ""
	var selected codexTurn
	for {
		if err := check(); err != nil {
			return codexTurn{}, err
		}
		var page struct {
			Data []struct {
				codexTurn
				ItemsView string `json:"itemsView"`
			} `json:"data"`
			Next string `json:"nextCursor"`
		}
		params := map[string]any{"threadId": binding.NativeSessionID, "limit": 64, "itemsView": "full", "sortDirection": "asc"}
		if cursor != "" {
			params["cursor"] = cursor
		}
		if err := client.callContext(ctx, "thread/turns/list", params, &page, 10*time.Second); err != nil {
			return codexTurn{}, err
		}
		if err := check(); err != nil {
			return codexTurn{}, err
		}
		for _, row := range page.Data {
			t := row.codexTurn
			if t.ID == "" || seenIDs[t.ID] || (row.ItemsView != "" && row.ItemsView != "full") {
				return codexTurn{}, errors.New("Codex recovery history is incomplete or has duplicate identities")
			}
			seenIDs[t.ID] = true
			if c.Handoff.NativeTurnID != "" && t.ID != c.Handoff.NativeTurnID {
				continue
			}
			if !continuationCodexRequestMatches(t, c.Handoff) {
				if t.ID == c.Handoff.NativeTurnID {
					return codexTurn{}, errors.New("Codex acknowledged turn does not match the frozen request")
				}
				continue
			}
			if selected.ID != "" {
				return codexTurn{}, errors.New("Codex recovery found multiple matching native requests")
			}
			selected = t
		}
		if page.Next == "" {
			break
		}
		if page.Next == cursor || cursors[page.Next] {
			return codexTurn{}, errors.New("Codex recovery history cursor repeated")
		}
		cursors[page.Next], cursor = true, page.Next
	}
	if selected.ID == "" {
		return codexTurn{}, errors.New("Codex recovery has no verified native request; delivery must not be retried")
	}
	if err := checkThread(); err != nil {
		return codexTurn{}, err
	}
	return selected, nil
}

func continuationCodexRequestMatches(t codexTurn, h continuationHandoff) bool {
	type part struct {
		Type string `json:"type"`
		Text string `json:"text"`
		URL  string `json:"url"`
	}
	raw, err := json.Marshal(codexPromptInput(h.History+h.Request.Text, h.Request.Images))
	if err != nil {
		return false
	}
	var expected, actual []part
	if json.Unmarshal(raw, &expected) != nil {
		return false
	}
	users := 0
	for _, item := range t.Items {
		if item.Type == "userMessage" {
			users++
			if json.Unmarshal(item.Content, &actual) != nil {
				return false
			}
		}
	}
	return users == 1 && reflect.DeepEqual(expected, actual)
}

func continuationCodexHistoryProjection(c continuationSwitch, native codexTurn) (turn, error) {
	p := newContinuationCodexProjection(c)
	// The protocol history does not establish the model used by this turn.
	p.bind(native.ID, "")
	for _, item := range native.Items {
		u := acpUpdate{SessionID: p.sid}
		switch item.Type {
		case "userMessage":
			continue
		case "agentMessage":
			u.Kind, u.Text = "agent_message_chunk", item.Text
		case "reasoning":
			u.Kind, u.Text = "agent_thought_chunk", strings.Join(item.Summary, "\n")
		case "commandExecution", "fileChange", "mcpToolCall", "dynamicToolCall":
			switch item.Status {
			case "completed", "success", "failed", "declined", "cancelled":
			default:
				return turn{}, errors.New("Codex terminal history contains an unfinished or unknown tool status")
			}
			u = codexToolUpdate(p.sid, item, true)
			if item.Status == "cancelled" {
				u.Status = "cancelled"
			}
		default:
			return turn{}, fmt.Errorf("unsupported Codex recovery history item %q", item.Type)
		}
		p.accept(native.ID, u, false)
	}
	result := codexPromptResult{TurnID: native.ID, Terminal: true}
	var nativeErr error
	switch native.Status {
	case "completed":
	case "interrupted":
		result.Stop = "cancelled"
	case "failed":
		nativeErr = errors.New("Codex turn failed")
		if native.Error != nil && native.Error.Message != "" {
			nativeErr = errors.New(native.Error.Message)
		}
	default:
		return turn{}, errors.New("Codex recovery turn has no native terminal status")
	}
	p.accept(native.ID, acpUpdate{SessionID: p.sid}, true)
	return p.finish(result, nativeErr)
}

// Prefer a snapshot already durably frozen by the original event owner. Native
// history can omit model/streaming layout details; recovery must not rewrite
// those facts or create a second turn after an interrupted metadata commit.
func (st *store) continuationCodexRecoverySnapshot(c continuationSwitch, recovered turn) (turn, error) {
	root, err := st.continuationRoot(false)
	if err != nil {
		return turn{}, err
	}
	_, err = root.Stat(continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
	root.Close()
	if errors.Is(err, os.ErrNotExist) {
		if c.Handoff.Phase == continuationCompleted {
			return turn{}, errors.New("Codex completed handoff is missing its frozen snapshot")
		}
		return recovered, nil
	}
	if err != nil {
		return turn{}, err
	}
	page, err := st.readContinuationTurns(c.Manifest.SessionID, c.Handoff.TargetSegmentID, continuationProjectionCursor{}, 2)
	if err != nil {
		return turn{}, err
	}
	if len(page.Turns) != 1 || page.More {
		return turn{}, errors.New("Codex recovery target projection is not a single frozen request")
	}
	previous := page.Turns[0]
	if previous.ID != recovered.ID || previous.sourceEntryID != recovered.sourceEntryID || previous.Status != recovered.Status {
		return turn{}, errors.New("Codex recovery conflicts with its frozen native snapshot")
	}
	return previous, nil
}
