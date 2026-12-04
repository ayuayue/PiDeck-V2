//go:build !js && !android && !ios

package workbench

import (
	"reflect"
	"testing"

	"example.com/pideck/internal/remotewire"
)

func TestSessionContinuationPiHandoffDisplayMappingRejectsConflicts(t *testing.T) {
	for _, mode := range []string{"wrong-phase", "missing-native-id", "missing-user", "changed-text", "changed-image", "changed-mime", "missing-image", "duplicate-native-user", "logical-id-collision", "system-only"} {
		t.Run(mode, func(t *testing.T) {
			h := handoffFixture("mapping")
			h.Phase, h.NativeTurnID = continuationCompleted, "native-user"
			h.Request.Images = []remotewire.Image{{Name: "original.png", Data: []byte{1, 2, 3}}}
			native := []turn{{ID: "native-user", sourceEntryID: "native-user", Prompt: h.History + h.Request.Text,
				Images: []remotewire.Image{{MimeType: "image/png", Data: []byte{1, 2, 3}}}}}
			switch mode {
			case "wrong-phase":
				h.Phase = continuationDeliveryUnknown
			case "missing-native-id":
				h.NativeTurnID = ""
			case "missing-user":
				native[0].sourceEntryID = "another"
			case "changed-text":
				native[0].Prompt = "changed"
			case "changed-image":
				native[0].Images[0].Data = []byte{9}
			case "changed-mime":
				native[0].Images[0].MimeType = "image/jpeg"
			case "missing-image":
				native[0].Images = nil
			case "duplicate-native-user":
				native = append(native, native[0])
			case "logical-id-collision":
				native = append(native, turn{ID: h.Request.TurnID, sourceEntryID: "another", Prompt: "other"})
			case "system-only":
				native[0].System = true
			}
			if _, err := continuationPiHandoffTurns(h, native); err == nil {
				t.Fatal("conflicting native request was mapped to the logical request")
			}
		})
	}
}

func TestSessionContinuationPiHandoffDisplayMappingOwnsOriginalAttachments(t *testing.T) {
	h := handoffFixture("mapping")
	h.Phase, h.NativeTurnID = continuationCompleted, "native-user"
	h.Request.Images = []remotewire.Image{{Name: "original.png", Data: []byte{1, 2, 3}}}
	native := []turn{{ID: "native-user", sourceEntryID: "native-user", Prompt: h.History + h.Request.Text,
		Images: []remotewire.Image{{MimeType: "image/png", Data: []byte{1, 2, 3}}}}}
	mapped, err := continuationPiHandoffTurns(h, native)
	if err != nil || !reflect.DeepEqual(mapped[0].Images, h.Request.Images) || mapped[0].ID != h.Request.TurnID {
		t.Fatalf("original request mapping = %+v, %v", mapped, err)
	}
	mapped[0].Images[0].Data[0] = 9
	if native[0].Prompt != h.History+h.Request.Text || native[0].ID != "native-user" || native[0].Images[0].Data[0] != 1 || h.Request.Images[0].Data[0] != 1 {
		t.Fatal("mapping changed native history or shared the frozen attachment storage")
	}
}
