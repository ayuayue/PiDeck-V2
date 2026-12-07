//go:build !js && !android && !ios

package workbench

import (
	"testing"
	"time"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestHintReplacesIconButtonTooltip keeps one bubble on a hinted icon
// button: the kit's own bubble opens half a second after the pointer rests,
// so it used to surface around the app's card as a dark rim once the card had
// already shown.
func TestHintReplacesIconButtonTooltip(t *testing.T) {
	const label = "重新读取会话"
	tip := apptext.T(label)
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(viewkit.Theme())
		return core.View{Style: core.Style{Padding: core.All(60)}, Children: []core.Node{
			hint(label, ui.IconButton{Icon: lucide.ListRestart, Label: label, TestID: "reload", Size: 28, IconSize: 14,
				OnPress: func() {}}),
		}}
	}, nsgotest.Size(400, 240), nsgotest.Idiom(core.IdiomDesktop))
	screen.Hover("id:reload")
	screen.Advance(300 * time.Millisecond)
	if got := len(screen.Query("text:" + tip)); got != 1 {
		t.Fatalf("hint shows %d bubbles, want 1", got)
	}
	// The kit's bubble came half a second after the pointer rested; wait past
	// it to be sure it never shows.
	screen.Advance(600 * time.Millisecond)
	if got := len(screen.Query("text:" + tip)); got != 1 {
		t.Fatalf("second tooltip appeared after the hint: %d", got)
	}
	screen.HoverOut()
	screen.WaitForGone("text:"+tip, 5*time.Second)
}
