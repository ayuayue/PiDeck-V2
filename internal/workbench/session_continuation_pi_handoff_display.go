//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"errors"
	"slices"
)

// The first native user message includes the handoff wrapper. Its application
// display keeps the original request identity and attachments instead. Apply
// this same mapping on every native reread, not only on the initial commit.
func continuationPiHandoffTurns(h continuationHandoff, native []turn) ([]turn, error) {
	if (h.Phase != continuationAccepted && h.Phase != continuationCompleted) || h.NativeTurnID == "" {
		return nil, errContinuationPhase
	}
	result := slices.Clone(native)
	found := false
	seen := map[string]bool{}
	for i := range result {
		t := &result[i]
		if !t.System && t.sourceEntryID == h.NativeTurnID {
			if found || t.Prompt != h.History+h.Request.Text || len(t.Images) != len(h.Request.Images) {
				return nil, errors.New("pi display request differs from the accepted handoff")
			}
			for j, image := range h.Request.Images {
				mime := image.MimeType
				if mime == "" {
					mime = "image/png"
				}
				if t.Images[j].MimeType != mime || !bytes.Equal(t.Images[j].Data, image.Data) {
					return nil, errors.New("pi display attachments differ from the accepted handoff")
				}
			}
			t.ID, t.Prompt, t.sourcePrompt = h.Request.TurnID, h.Request.Text, ""
			t.Images = slices.Clone(h.Request.Images)
			for j := range t.Images {
				t.Images[j].Data = slices.Clone(t.Images[j].Data)
			}
			found = true
		}
		if seen[t.ID] {
			return nil, errors.New("pi handoff display identity collides with native history")
		}
		seen[t.ID] = true
	}
	if !found {
		return nil, errors.New("pi display history lost the accepted native request")
	}
	return result, nil
}
