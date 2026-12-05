//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"example.com/pideck/internal/remotewire"
)

// Native file substitute: images are complete synthetic bytes, not a model test.
func continuationCodeBuddyToolImages(t *testing.T, binding continuationNativeBinding, mode string) []remotewire.Image {
	t.Helper()
	home := filepath.Dir(filepath.Dir(filepath.Dir(binding.NativePath)))
	images := []remotewire.Image{{Data: []byte{9, 8, 7}, MimeType: "image/png", Name: "screen.png"},
		{Data: []byte{6, 5, 4}, MimeType: "image/jpeg", Name: "detail.jpg"}}
	if mode == "large" {
		images[0].Data = bytes.Repeat([]byte{9, 8, 7}, 100000)
	}
	blocks := []map[string]any{{"type": "text", "text": "before\n"}}
	for i, image := range images {
		id, ext := continuationContentHash(image.Data), ".png"
		if i == 1 {
			ext = ".jpg"
		}
		path := filepath.Join(home, "blobs", id[:2], id+ext)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, image.Data, 0600); err != nil {
			t.Fatal(err)
		}
		blocks = append(blocks, map[string]any{"type": "image_blob_ref", "blob_id": id, "mime": image.MimeType,
			"size": len(image.Data), "blob_path": path, "original_filename": image.Name, "source": "tool"},
			map[string]any{"type": "text", "text": "\nafter\n"})
	}
	rewriteContinuationCodeBuddyProjection(t, binding.NativePath, func(rows []map[string]any) []map[string]any {
		var content any = blocks
		encoded, _ := json.Marshal(blocks)
		if mode == "serialized" || mode == "mirrored" {
			content = string(encoded)
		}
		rows[4]["providerData"] = map[string]any{"toolResult": map[string]any{"title": "Images", "content": content}}
		if mode == "output" || mode == "output-string" || mode == "mirrored" || mode == "mirrored-array" {
			rows[4]["output"] = map[string]any{"type": "text", "text": string(encoded)}
			if mode == "output-string" {
				rows[4]["output"] = string(encoded)
			}
			if mode == "output" || mode == "output-string" {
				delete(rows[4], "providerData")
			}
		}
		return rows
	})
	return images
}

func TestSessionContinuationCodeBuddyProjectionToolImagesReopen(t *testing.T) {
	for _, mode := range []string{"array", "serialized", "output", "output-string", "mirrored", "mirrored-array", "large"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, commands := continuationCodeBuddyProjectionFixture(t, "projection-normal")
			want := continuationCodeBuddyToolImages(t, run.binding, mode)
			native, _ := os.ReadFile(run.binding.NativePath)
			done, err := run.complete(context.Background(), c.token())
			if err != nil {
				t.Fatal("native tool images blocked complete history", err)
			}
			// Reopen without access to the native blobs: the journal owns copies.
			home := filepath.Dir(filepath.Dir(filepath.Dir(run.binding.NativePath)))
			if err := os.RemoveAll(filepath.Join(home, "blobs")); err != nil {
				t.Fatal(err)
			}
			history, err := (&store{dir: st.dir}).readContinuationHistory(context.Background(), done.Manifest)
			if err != nil || len(history) != 1 {
				t.Fatal("image projection cannot reopen", err)
			}
			tool := history[0].Steps[2].Tools[0]
			if !reflect.DeepEqual(tool.Images, want) || !strings.Contains(tool.Output, "before\n") || !strings.Contains(tool.Output, "\nafter\n") ||
				!strings.Contains(tool.Output, "[CodeBuddy tool image 1]") || !strings.Contains(tool.Output, "[CodeBuddy tool image 2]") {
				t.Fatal("tool image order, metadata, bytes or surrounding text lost")
			}
			after, _ := os.ReadFile(run.binding.NativePath)
			log, _ := os.ReadFile(commands)
			if !bytes.Equal(native, after) || strings.Count(string(log), "session/prompt\n") != 1 {
				t.Fatal("tool image projection changed native data or replayed input")
			}
			if mode == "large" {
				path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
				raw, _ := os.ReadFile(path)
				var record continuationProjectionRecord
				if json.Unmarshal(raw, &record) != nil || !record.External {
					t.Fatal("large tool image did not use blob-backed projection")
				}
			}
		})
	}
}
