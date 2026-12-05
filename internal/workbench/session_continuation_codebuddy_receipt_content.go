//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"example.com/pideck/internal/remotewire"
)

type continuationCodeBuddyContent struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	BlobID   string `json:"blob_id"`
	Mime     string `json:"mime"`
	Size     int64  `json:"size"`
	BlobPath string `json:"blob_path"`
}

// Compare complete known native encodings, never strip arbitrary user markup.
// The ACP adapter may add one clipboard path per image; those exact paths must
// stay in this home and contain the same frozen bytes, as must every blob ref.
func checkContinuationCodeBuddyRequest(ctx context.Context, binding continuationNativeBinding, raw json.RawMessage, h continuationHandoff) error {
	var blocks []continuationCodeBuddyContent
	if json.Unmarshal(raw, &blocks) != nil || len(blocks) == 0 || blocks[0].Type != "input_text" {
		return errors.New("CodeBuddy native request has unsupported content")
	}
	home := filepath.Dir(filepath.Dir(filepath.Dir(binding.NativePath)))
	images, paths := 0, []string{}
	for _, block := range blocks[1:] {
		switch block.Type {
		case "image_blob_ref":
			if images >= len(h.Request.Images) {
				return errors.New("CodeBuddy receipt has extra images")
			}
			image := h.Request.Images[images]
			mime := image.MimeType
			if mime == "" {
				mime = "image/png"
			}
			id := continuationContentHash(image.Data)
			if block.BlobID != id || block.Mime != mime || block.Size != int64(len(image.Data)) {
				return errors.New("CodeBuddy image identity differs from frozen input")
			}
			ext := map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp",
				"image/svg+xml": "svg", "image/bmp": "bmp", "image/tiff": "tiff"}[mime]
			if ext == "" {
				ext = "bin"
			}
			expected := filepath.Join(home, "blobs", id[:2], id+"."+ext)
			if !filepath.IsAbs(block.BlobPath) || !samePath(block.BlobPath, expected) {
				return errors.New("CodeBuddy image reference escaped its native scope")
			}
			if err := checkContinuationCodeBuddyImage(ctx, home, expected, image); err != nil {
				return err
			}
			images++
		case "input_text":
			path, ok := continuationCodeBuddyImagePath(block.Text)
			if !ok {
				return errors.New("CodeBuddy receipt contains additional user text")
			}
			paths = append(paths, path)
		default:
			return errors.New("CodeBuddy receipt contains an unknown content block")
		}
	}
	if images != len(h.Request.Images) {
		return errors.New("CodeBuddy receipt is missing frozen images")
	}
	expected, actual := h.History+h.Request.Text, blocks[0].Text
	if actual != expected {
		prefix := "<user_query>" + expected
		if !strings.HasPrefix(actual, prefix) || !strings.HasSuffix(actual, "</user_query>") {
			return errors.New("CodeBuddy native text differs from frozen input")
		}
		suffix := strings.TrimSuffix(strings.TrimPrefix(actual, prefix), "</user_query>")
		for suffix != "" {
			if len(paths) >= len(h.Request.Images) || !strings.HasPrefix(suffix, " <image_local_path>") {
				return errors.New("CodeBuddy wrapped text contains unverified additions")
			}
			end := strings.Index(suffix, "</image_local_path>")
			if end < 0 {
				return errors.New("CodeBuddy wrapped image path is incomplete")
			}
			end += len("</image_local_path>")
			path, ok := continuationCodeBuddyImagePath(suffix[1:end])
			if !ok {
				return errors.New("CodeBuddy wrapped image path is invalid")
			}
			paths = append(paths, path)
			suffix = suffix[end:]
		}
	}
	if len(paths) != 0 && len(paths) != len(h.Request.Images) {
		return errors.New("CodeBuddy receipt has an incomplete image path list")
	}
	for i, path := range paths {
		if !samePath(filepath.Dir(path), filepath.Join(home, "clipboard-images")) {
			return errors.New("CodeBuddy clipboard path is outside the prepared home")
		}
		if err := checkContinuationCodeBuddyImage(ctx, home, path, h.Request.Images[i]); err != nil {
			return err
		}
	}
	return nil
}

func continuationCodeBuddyImagePath(text string) (string, bool) {
	if !strings.HasPrefix(text, "<image_local_path>") || !strings.HasSuffix(text, "</image_local_path>") {
		return "", false
	}
	path := strings.TrimSuffix(strings.TrimPrefix(text, "<image_local_path>"), "</image_local_path>")
	return path, filepath.IsAbs(path) && !strings.ContainsAny(path, "<>\r\n\x00")
}

func checkContinuationCodeBuddyImage(ctx context.Context, home, path string, image remotewire.Image) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	resolved, err := continuationScopePath(path)
	if err != nil || !samePath(path, resolved) {
		return errors.New("CodeBuddy image path was redirected")
	}
	rel, err := filepath.Rel(home, path)
	if err != nil || !filepath.IsLocal(rel) {
		return errors.New("CodeBuddy image escaped the prepared home")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(image.Data)) {
		return errors.New("CodeBuddy image is missing or has an unexpected size")
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return errContinuationSourceChanged
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(len(image.Data))+1))
	if err != nil || !bytes.Equal(data, image.Data) {
		return errors.New("CodeBuddy native image bytes differ from frozen input")
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, after) || !info.ModTime().Equal(after.ModTime()) || info.Size() != after.Size() {
		return errContinuationSourceChanged
	}
	return ctx.Err()
}
