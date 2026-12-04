//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
)

// A fresh target has exactly one user request. Neither an RPC request ID nor a
// public event identifies that persisted entry. Extensions may rewrite input;
// only the frozen text and every image, in order, establish positive receipt.
func continuationPiNativeReceipt(ctx context.Context, binding continuationNativeBinding, h continuationHandoff) (string, error) {
	branch, before, err := readContinuationPiBranch(ctx, binding)
	if err != nil {
		return "", err
	}
	entryID, err := continuationPiReceiptEntry(branch, h)
	if err != nil {
		return "", err
	}
	if err := checkContinuationPiFile(ctx, binding.NativePath, before); err != nil {
		return "", err
	}
	return entryID, nil
}

func continuationPiReceiptEntry(branch []continuationPiEntry, h continuationHandoff) (string, error) {
	entryID := ""
	for _, entry := range branch {
		if entry.Type != "message" {
			continue
		}
		var message piMessage
		if json.Unmarshal(entry.Message, &message) != nil || message.Role == "" {
			return "", errors.New("pi receipt history has an invalid message")
		}
		if message.Role != "user" {
			continue
		}
		if entryID != "" || !continuationPiRequestMatches(message, h) {
			return "", errors.New("pi native request is ambiguous or differs from frozen input")
		}
		entryID = entry.ID
	}
	if entryID == "" {
		return "", errors.New("pi history has no native user acknowledgement")
	}
	return entryID, nil
}

func continuationPiRequestMatches(message piMessage, h continuationHandoff) bool {
	if validateContinuationPiContent(message) != nil {
		return false
	}
	blocks := message.blocks()
	if len(blocks) != 1+len(h.Request.Images) || blocks[0].Type != "text" || blocks[0].Text != h.History+h.Request.Text {
		return false
	}
	for i, image := range h.Request.Images {
		block := blocks[i+1]
		mime := image.MimeType
		if mime == "" {
			mime = "image/png"
		}
		data, err := base64.StdEncoding.DecodeString(block.Data)
		if block.Type != "image" || block.MimeType != mime || err != nil || !bytes.Equal(data, image.Data) {
			return false
		}
	}
	return true
}
