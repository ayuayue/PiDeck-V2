//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"example.com/pideck/internal/remotewire"
)

func TestSessionContinuationCodeBuddyProjectionToolImagesRejectInvalidAssets(t *testing.T) {
	for _, mode := range []string{"missing", "corrupt", "size", "missing-size", "negative", "oversize", "hash", "uppercase-hash",
		"mime", "wrong-extension", "outside", "relative", "unknown-field", "directory", "unknown-block", "inline-image"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, _ := continuationCodeBuddyProjectionFixture(t, "projection-normal")
			continuationCodeBuddyToolImages(t, run.binding, "array")
			rewriteContinuationCodeBuddyProjection(t, run.binding.NativePath, func(rows []map[string]any) []map[string]any {
				fields := rows[4]["providerData"].(map[string]any)["toolResult"].(map[string]any)
				blocks := fields["content"].([]any)
				ref := blocks[1].(map[string]any)
				path := ref["blob_path"].(string)
				switch mode {
				case "missing":
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				case "corrupt":
					if err := os.WriteFile(path, []byte{9, 8, 0}, 0600); err != nil {
						t.Fatal(err)
					}
				case "size":
					ref["size"] = 4
				case "missing-size":
					delete(ref, "size")
				case "negative":
					ref["size"] = -1
				case "oversize":
					ref["size"] = continuationRecordBytes + 1
				case "hash":
					ref["blob_id"] = "../bad"
				case "uppercase-hash":
					ref["blob_id"] = "ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789ABCDEF0123456789"
				case "mime":
					ref["mime"] = "text/plain"
				case "wrong-extension":
					ref["mime"] = "image/jpeg"
				case "outside":
					ref["blob_path"] = filepath.Join(t.TempDir(), filepath.Base(path))
				case "relative":
					ref["blob_path"] = filepath.Base(path)
				case "unknown-field":
					ref["future"] = "not projected"
				case "directory":
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(path, 0700); err != nil {
						t.Fatal(err)
					}
				case "unknown-block":
					blocks[3] = map[string]any{"type": "future", "data": "must not drop"}
				case "inline-image":
					blocks[3] = map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AAAA"}}
				}
				return rows
			})
			native, _ := os.ReadFile(run.binding.NativePath)
			if _, err := run.complete(context.Background(), c.token()); err == nil {
				t.Fatal("invalid native tool attachment was accepted")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationAccepted {
				t.Fatal("image error lost accepted receipt", err)
			}
			m, err := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || m.PendingHandoffID != c.Handoff.ID || m.Segments[1].FirstTurn != "" {
				t.Fatal("image error published references", err)
			}
			path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("invalid images were journaled")
			}
			after, _ := os.ReadFile(run.binding.NativePath)
			if !bytes.Equal(native, after) {
				t.Fatal("invalid native evidence was modified")
			}
		})
	}
}

func TestSessionContinuationCodeBuddyProjectionToolImagesHonorBudgetAndCancel(t *testing.T) {
	for _, mode := range []string{"budget", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			_, _, run, _ := continuationCodeBuddyProjectionFixture(t, "projection-normal")
			continuationCodeBuddyToolImages(t, run.binding, "array")
			var raw map[string]json.RawMessage
			lines, _ := os.ReadFile(run.binding.NativePath)
			if err := json.Unmarshal(bytes.Split(lines, []byte("\n"))[4], &raw); err != nil {
				t.Fatal(err)
			}
			var data struct {
				ToolResult struct {
					Content []json.RawMessage `json:"content"`
				} `json:"toolResult"`
			}
			if err := json.Unmarshal(raw["providerData"], &data); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var assets []continuationCodeBuddyImageAsset
			if mode == "budget" {
				assets = []continuationCodeBuddyImageAsset{{image: remotewire.Image{Data: make([]byte, continuationRecordBytes)}}}
			} else {
				cancel()
			}
			if _, err := readContinuationCodeBuddyToolImage(ctx, run.binding, data.ToolResult.Content[1], assets); err == nil {
				t.Fatal("cancelled or over-budget image read succeeded")
			}
		})
	}
}
