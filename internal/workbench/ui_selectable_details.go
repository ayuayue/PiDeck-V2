//go:build !js && !android && !ios

package workbench

import "github.com/nsgo-dev/nsgo/core"

// selectableDetails keeps native copy shortcuts with the selected read-only text,
// even when a nearby input had focus before the user started selecting.
func selectableDetails(view core.View) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		var selected string
		var unbind func()
		view.Selectable = true
		view.OnTextSelection = func(selection core.TextSelection) {
			if selected == selection.Text {
				return
			}
			selected = selection.Text
			if selected == "" {
				if unbind != nil {
					unbind()
					unbind = nil
				}
				return
			}
			if unbind == nil {
				unbind = cx.OnKeySequenceWith([]string{"mod+c"}, core.KeyOptions{When: core.KeyNotEditing}, func() { cx.SetClipboard(selected) })
			}
			// Windows routes copy shortcuts to a focused input before selected text.
			if focused := core.FocusedRef(cx); focused != nil {
				focused.Blur()
			}
		}
		return view
	})
}
