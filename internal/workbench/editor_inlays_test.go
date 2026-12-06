//go:build !js && !android && !ios

package workbench

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/editor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestGoLiteralInlays(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		want         []string
	}{
		{"literals", "package p\nfunc f() { a, b, c, d, e := 1, -2.5, \"text\", '字', 1i; _, _, _, _, _ = a, b, c, d, e }", []string{": int", ": float64", ": string", ": rune", ": complex128"}},
		{"reused", "package p\nfunc f() { x := 1; x, y := 2, 3; _, _ = x, y }", []string{": int", ": int"}},
		{"shadow", "package p\nfunc f() { x := 1; { x := \"s\"; _ = x }; _ = x }", []string{": int", ": string"}},
		{"unknown", "package p\nfunc f() { _, v := pair(); a := unknown(); var b int; _ = a; _ = b; _ = v }", nil},
		{"incomplete", "package p\nfunc f() { a :=", nil},
		{"oversized", strings.Repeat(" ", maxInlaySource+1), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, hint := range goLiteralInlays(tc.source) {
				got = append(got, hint.Inlay)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("inlays = %q, want %q", got, tc.want)
			}
		})
	}
	if hints := goLiteralInlays("package p\nfunc f() {" + strings.Repeat("{ x := 1; _ = x };", 300) + "}"); len(hints) != 256 {
		t.Fatalf("large document has %d hints, want 256", len(hints))
	}
	// Go columns are bytes; editor columns are UTF-16, including astral text.
	hints := goLiteralInlays("package p\nfunc f() { _ = \"😀\"; 名字 := \"文\" }\n")
	if len(hints) != 1 || hints[0].Range.Start != (editor.Position{Line: 1, Column: 23}) {
		t.Fatalf("Unicode inlay = %+v", hints)
	}
}

func TestEditorInlaysPreserveTextAndHistory(t *testing.T) {
	const source = "package sample\n\nfunc main() {\n\tcount := 1\n\t_ = count\n}\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.go")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	var built *app
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		built = &app{cx: cx, editor: newEditorHost(cx),
			editorFont: core.NewSignal(cx, 13.0), editorWrap: core.NewSignal(cx, false)}
		return built.editorPane()
	}, nsgotest.Size(900, 500))
	onNativeUI(t, screen, built, func() { built.editor.openFile(dir, path) })
	screen.WaitFor("id:editor", 5*time.Second)
	screen.Advance(250 * time.Millisecond)
	screen.WaitFor("text:: int", 5*time.Second)
	onNativeUI(t, screen, built, func() {
		f := built.editor.activeFile()
		f.ref.Run(editor.SelectAll)
		if f.ref.Value() != source || f.ref.SelectedText() != source || f.Dirty.GetUntracked() {
			t.Error("showing or selecting inlays changed the document")
		}
		f.ref.SetSelections([]editor.Selection{{Anchor: editor.Position{Line: 3, Column: 10}, Head: editor.Position{Line: 3, Column: 11}}})
	})
	screen.Settle()
	shot(screen, "editor/inlay-types")
	// Insert one edit so quote auto-pairing does not create several undo groups.
	onNativeUI(t, screen, built, func() { built.editor.activeFile().ref.Insert("\"hello\"") })
	screen.Settle()
	screen.Advance(250 * time.Millisecond)
	screen.WaitFor("text:: string", 5*time.Second)
	screen.Key("mod+z")
	screen.Advance(250 * time.Millisecond)
	screen.WaitFor("text:: int", 5*time.Second)
	onNativeUI(t, screen, built, func() {
		f := built.editor.activeFile()
		if got := f.ref.Value(); got != source {
			t.Errorf("undo after hint refresh = %q", got)
		}
	})
	screen.Key("mod+shift+z")
	screen.Advance(250 * time.Millisecond)
	screen.WaitFor("text:: string", 5*time.Second)
	screen.Press("id:editor-save")
	screen.WaitUntil(5*time.Second, func() bool { return !built.editor.anyDirty() })
	want := strings.Replace(source, "count := 1", "count := \"hello\"", 1)
	if raw, err := os.ReadFile(path); err != nil || string(raw) != want {
		t.Fatalf("saved document = %q, %v; want %q", raw, err, want)
	}
}
