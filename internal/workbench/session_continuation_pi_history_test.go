//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionContinuationPiHistoryRetainsEveryNativeImage(t *testing.T) {
	user, result := continuationPiTestMessage("user", "图片任务"), continuationPiTestMessage("toolResult", "结果")
	var blocks []map[string]any
	for i := 0; i < transcriptImagesPerMessage+2; i++ {
		blocks = append(blocks, map[string]any{"type": "image", "data": "AAEC", "mimeType": "image/png"})
	}
	user["content"] = append([]map[string]any{{"type": "text", "text": "图片任务"}}, blocks...)
	result["content"] = append([]map[string]any{{"type": "text", "text": "结果"}}, blocks...)
	result["toolCallId"], result["toolName"] = "call1", "read"
	call := continuationPiTestMessage("assistant", "")
	call["content"] = []map[string]any{{"type": "toolCall", "id": "call1", "name": "read", "arguments": map[string]any{}}}
	st, binding, _ := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", user), continuationPiTestEntry("a1", "u1", call),
		continuationPiTestEntry("r1", "a1", result), continuationPiTestEntry("a2", "r1", continuationPiTestMessage("assistant", "完成")))
	lease := continuationPiImportLease(t, st, "logical", binding)
	m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	history, err := (&store{dir: st.dir}).readContinuationHistory(context.Background(), m)
	if err != nil || len(history) != 1 || len(history[0].Images) != len(blocks) || len(history[0].Steps) != 1 || len(history[0].Steps[0].Tools) != 1 || len(history[0].Steps[0].Tools[0].Images) != len(blocks) {
		t.Fatalf("native image count changed: %v", err)
	}
	for _, image := range append(history[0].Images, history[0].Steps[0].Tools[0].Images...) {
		if !bytes.Equal(image.Data, []byte{0, 1, 2}) || image.MimeType != "image/png" {
			t.Fatal("native image bytes were replaced with a preview placeholder")
		}
	}
}

func TestSessionContinuationPiHistoryRejectsAmbiguousToolAndContentState(t *testing.T) {
	for _, scenario := range []string{"reused tool identity", "unknown stop reason", "null user content"} {
		t.Run(scenario, func(t *testing.T) {
			user := continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "任务"))
			call := continuationPiTestMessage("assistant", "")
			call["content"] = []map[string]any{{"type": "toolCall", "id": "call1", "name": "read", "arguments": map[string]any{}}}
			result := continuationPiTestMessage("toolResult", "结果")
			result["toolCallId"] = "call1"
			reply := continuationPiTestMessage("assistant", "完成")
			entries := []map[string]any{user, continuationPiTestEntry("a1", "u1", call),
				continuationPiTestEntry("r1", "a1", result), continuationPiTestEntry("a2", "r1", reply)}
			switch scenario {
			case "reused tool identity":
				entries = append(entries, continuationPiTestEntry("a3", "a2", call), continuationPiTestEntry("r2", "a3", result), continuationPiTestEntry("a4", "r2", reply))
			case "unknown stop reason":
				reply["stopReason"] = "future-stop"
			case "null user content":
				user["message"] = map[string]any{"role": "user", "content": nil}
			}
			_, binding, _ := continuationPiImportFixture(t, entries...)
			if _, _, err := readContinuationPiHistory(context.Background(), binding); err == nil {
				t.Fatal("ambiguous native history was accepted")
			}
		})
	}
}

type continuationPiChangeOnStage struct {
	context.Context
	dir, nativePath string
	changed         bool
	err             error
}

func (ctx *continuationPiChangeOnStage) Err() error {
	if ctx.changed || ctx.err != nil {
		return ctx.err
	}
	entries, _ := os.ReadDir(filepath.Join(ctx.dir, "session-continuation-staging"))
	for _, entry := range entries {
		if _, err := os.Stat(filepath.Join(ctx.dir, "session-continuation-staging", entry.Name(), "logical", "manifest.json")); err != nil {
			continue
		}
		file, err := os.OpenFile(ctx.nativePath, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			ctx.err = err
			return err
		}
		_, writeErr := file.WriteString("\n")
		ctx.err = errors.Join(writeErr, file.Close())
		ctx.changed = true
		break
	}
	return ctx.err
}

func TestSessionContinuationPiAdoptRechecksNativeBeforePublishing(t *testing.T) {
	st, binding, _ := continuationPiImportFixture(t)
	lease := continuationPiImportLease(t, st, "logical", binding)
	ctx := &continuationPiChangeOnStage{Context: context.Background(), dir: st.dir, nativePath: binding.NativePath}
	if _, _, err := st.adoptContinuationPi(ctx, "logical", "s1", binding, lease); !errors.Is(err, errContinuationSourceChanged) {
		t.Fatalf("source mutation was not rejected: %v", err)
	}
	if !ctx.changed || ctx.err != nil {
		t.Fatalf("source-change injection failed: %v", ctx.err)
	}
	manifests, failed := st.readSessionContinuationEntries()
	if len(manifests) != 0 || len(failed) != 0 {
		t.Fatal("stale conversion was published")
	}
	assertContinuationPiStagingEmpty(t, st)
}
