//go:build !js && !android && !ios

package workbench

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestLocalFileDragOnlyExposesAbsolutePaths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("text"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := localFileDrag("relative.txt").DragFiles; got != nil {
		t.Fatal("relative path can be dragged out")
	}
	screen := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{TestID: "file", Desktop: localFileDrag(path),
			Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}}
	}, nsgotest.Size(400, 300))
	if got := screen.DragFilesOut("id:file", core.DragCopied); !reflect.DeepEqual(got, []string{path}) {
		t.Fatalf("dragged files = %v, want %q", got, path)
	}
}

func TestNativeFileCopyMenu(t *testing.T) {
	a, screen := startTrayTestApp(t)
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("text"), 0o644); err != nil {
		t.Fatal(err)
	}
	item := a.copyFileItem(path)
	if item.Disabled() {
		t.Fatal("absolute local file copy is disabled")
	}
	screen.Post(item.OnSelect)
	screen.WaitUntil(5*time.Second, func() bool { return len(screen.ClipboardFiles) == 1 })
	file, err := core.FileFromURL(screen.ClipboardFiles[0])
	if err != nil {
		t.Fatal(err)
	}
	if file.Path != path {
		t.Fatalf("clipboard file path = %q, want %q", file.Path, path)
	}
}

func TestTrayCloseRequiresVisibleTray(t *testing.T) {
	var a *app
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = &app{cx: cx, cfg: config{CloseToTray: true}}
		a.attachMainWindow()
		return core.View{TestID: "main"}
	}, nsgotest.Size(400, 300), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	if !screen.CloseWindow() {
		t.Fatal("window should close normally when tray is unavailable")
	}
}
