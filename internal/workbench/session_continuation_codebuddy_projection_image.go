//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"example.com/pideck/internal/remotewire"
)

type continuationCodeBuddyImageAsset struct {
	home, path string
	image      remotewire.Image
}

// Assets retain the exact expected bytes until both sides of journal Sync have
// been checked. The saved turn contains independent data, never a native URL.
func checkContinuationCodeBuddyAssets(ctx context.Context, assets []continuationCodeBuddyImageAsset) error {
	for _, asset := range assets {
		if err := checkContinuationCodeBuddyImage(ctx, asset.home, asset.path, asset.image); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func continuationCodeBuddyToolContent(ctx context.Context, binding continuationNativeBinding, raw json.RawMessage,
	images *[]remotewire.Image, assets *[]continuationCodeBuddyImageAsset) (string, error) {
	var text string
	if json.Unmarshal(raw, &text) == nil && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		encoded := strings.TrimSpace(text)
		if !strings.HasPrefix(encoded, "[") || !json.Valid([]byte(encoded)) {
			return text, nil
		}
		raw = json.RawMessage(encoded)
	}
	var blocks []json.RawMessage
	if json.Unmarshal(raw, &blocks) != nil || blocks == nil {
		return "", errors.New("CodeBuddy tool content is not a supported block sequence")
	}
	var out strings.Builder
	for _, rawBlock := range blocks {
		var block struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(rawBlock, &block) != nil {
			return "", errors.New("CodeBuddy tool content has an invalid block")
		}
		switch block.Type {
		case "text":
			var value struct {
				Type string  `json:"type"`
				Text *string `json:"text"`
			}
			decoder := json.NewDecoder(bytes.NewReader(rawBlock))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&value) != nil || value.Text == nil {
				return "", errors.New("CodeBuddy tool content has an incomplete text block")
			}
			out.WriteString(*value.Text)
		case "image_blob_ref":
			asset, err := readContinuationCodeBuddyToolImage(ctx, binding, rawBlock, *assets)
			if err != nil {
				return "", err
			}
			*assets = append(*assets, asset)
			*images = append(*images, asset.image)
			// Keep native metadata and block position alongside the image index.
			fmt.Fprintf(&out, "[CodeBuddy tool image %d]\n%s", len(*images), rawBlock)
		default:
			return "", errors.New("CodeBuddy tool content contains an unsupported block")
		}
	}
	return out.String(), nil
}

func readContinuationCodeBuddyToolImage(ctx context.Context, binding continuationNativeBinding, raw json.RawMessage,
	assets []continuationCodeBuddyImageAsset) (continuationCodeBuddyImageAsset, error) {
	var ref struct {
		Type   string `json:"type"`
		BlobID string `json:"blob_id"`
		Mime   string `json:"mime"`
		Size   *int64 `json:"size"`
		Path   string `json:"blob_path"`
		Name   string `json:"original_filename"`
		Source string `json:"source"`
	}
	var asset continuationCodeBuddyImageAsset
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&ref) != nil || ref.Size == nil || *ref.Size <= 0 || *ref.Size > continuationRecordBytes {
		return asset, errors.New("CodeBuddy tool image has an invalid identity or size")
	}
	remaining := int64(continuationRecordBytes)
	for _, saved := range assets {
		remaining -= int64(len(saved.image.Data))
	}
	if *ref.Size > remaining {
		return asset, errors.New("CodeBuddy tool images exceed the projection byte budget")
	}
	id, err := hex.DecodeString(ref.BlobID)
	if err != nil || len(id) != 32 || ref.BlobID != strings.ToLower(ref.BlobID) {
		return asset, errors.New("CodeBuddy tool image has an invalid content hash")
	}
	ext := map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp",
		"image/svg+xml": "svg", "image/bmp": "bmp", "image/tiff": "tiff"}[ref.Mime]
	if ext == "" {
		return asset, errors.New("CodeBuddy tool image has an unsupported MIME type")
	}
	asset.home = filepath.Dir(filepath.Dir(filepath.Dir(binding.NativePath)))
	asset.path = filepath.Join(asset.home, "blobs", ref.BlobID[:2], ref.BlobID+"."+ext)
	resolved, err := continuationScopePath(asset.path)
	if err != nil || !samePath(resolved, asset.path) || !filepath.IsAbs(ref.Path) || !samePath(ref.Path, asset.path) {
		return asset, errors.New("CodeBuddy tool image escaped its native blob scope")
	}
	if err := ctx.Err(); err != nil {
		return asset, err
	}
	info, err := os.Lstat(asset.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != *ref.Size {
		return asset, errors.New("CodeBuddy tool image is missing or has an unexpected size")
	}
	file, err := os.Open(asset.path)
	if err != nil {
		return asset, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return asset, errContinuationSourceChanged
	}
	data, err := io.ReadAll(io.LimitReader(file, *ref.Size+1))
	if err != nil || int64(len(data)) != *ref.Size || continuationContentHash(data) != ref.BlobID {
		return asset, errors.New("CodeBuddy tool image bytes differ from their content identity")
	}
	asset.image = remotewire.Image{Data: data, MimeType: ref.Mime, Name: ref.Name}
	if err := checkContinuationCodeBuddyImage(ctx, asset.home, asset.path, asset.image); err != nil {
		return continuationCodeBuddyImageAsset{}, err
	}
	return asset, nil
}
