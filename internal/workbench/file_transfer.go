//go:build !js && !android && !ios

package workbench

import (
	"path/filepath"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// Only live local file rows supply paths; remote and historical rows do not.
func localFileDrag(path string) core.DesktopViewProps {
	if !filepath.IsAbs(path) {
		return core.DesktopViewProps{}
	}
	return core.DesktopViewProps{DragFiles: func() []string { return []string{path} }}
}

func (a *app) copyFileItem(path string) base.MenuItem {
	item := a.menuRow(a.cx, lucide.Copy, "复制文件", "", false, func() {
		a.cx.WriteClipboardFiles([]string{path}, func(err error) {
			if err != nil {
				a.toast(ui.ToastError, "复制文件失败", err.Error())
				return
			}
			a.toast(ui.ToastSuccess, "已复制", filepath.Base(path))
		})
	})
	item.Disabled = func() bool { return !filepath.IsAbs(path) }
	item.TestID = "file-copy-native"
	return item
}
