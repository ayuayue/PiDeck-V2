//go:build !js && !android && !ios

package workbench

// Checks the pictures waiting in the composer: a click enlarges one, the
// menu below a secondary click copies or saves it, and the corner control
// still takes it out.

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"example.com/pideck/assets"
	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
)

// TestComposerPastedImagesStayInSync checks incremental pastes, removal and
// delivery against the visible thumbnails, without starting an agent.
func TestComposerPastedImagesStayInSync(t *testing.T) {
	for _, batch := range []bool{false, true} {
		t.Run(fmt.Sprintf("batch=%t", batch), func(t *testing.T) {
			_, screen, sess := composerSendFixture(t)
			screen.Type("id:composer", "检查这些图片")
			inputID := screen.Find("id:composer").ID
			data := composerPNG(t)
			files := []core.PastedFile{
				{Name: "first.png", MIME: "image/png", Data: data},
				{Name: "middle.png", MIME: "image/png", Data: data},
				{Name: "last.png", MIME: "image/png", Data: data},
			}
			checkPreviews := func(names ...string) {
				t.Helper()
				screen.Settle()
				images := sess.images.GetUntracked()
				previews := screen.Query("id:attach-image")
				if len(images) != len(names) || len(previews) != len(names) {
					t.Fatalf("attached=%d, visible previews=%d; want %d", len(images), len(previews), len(names))
				}
				for i, name := range names {
					if images[i].Name != name || !screen.Exists(fmt.Sprintf("id:attach-image >> nth=%d >> label:%s", i, name)) {
						t.Errorf("preview %d does not match attached image %q", i, name)
					}
					for _, previous := range previews[:i] {
						if paneControlsOverlap(previous.Bounds(), previews[i].Bounds()) {
							t.Error("image previews overlap")
						}
					}
				}
				if field := screen.Find("id:composer"); field.ID != inputID || field.Text != "检查这些图片" || !field.Focused {
					t.Fatal("attachment changes replaced, changed or blurred the draft")
				}
			}
			if batch {
				screen.Paste("id:composer", core.PasteEvent{Files: files})
			} else {
				for i, file := range files {
					screen.Paste("id:composer", core.PasteEvent{Files: []core.PastedFile{file}})
					var names []string
					for _, pasted := range files[:i+1] {
						names = append(names, pasted.Name)
					}
					checkPreviews(names...)
				}
			}
			checkPreviews("first.png", "middle.png", "last.png")
			screen.Press("role:button 移除图片 >> nth=1")
			screen.Focus("id:composer")
			checkPreviews("first.png", "last.png")
			screen.Press("role:button 移除图片 >> nth=1")
			screen.Focus("id:composer")
			checkPreviews("first.png")
			screen.Paste("id:composer", core.PasteEvent{Files: files[2:]})
			checkPreviews("first.png", "last.png")
			screen.Press("id:composer-send")
			messages := sess.sending.GetUntracked()
			if len(messages) != 1 || messages[0].Text != "检查这些图片" || len(messages[0].Images) != 2 {
				t.Fatalf("sent messages=%+v; want one message with the two visible images", messages)
			}
			for i, name := range []string{"first.png", "last.png"} {
				if img := messages[0].Images[i]; img.Name != name || !bytes.Equal(img.Data, data) {
					t.Errorf("sent image %d does not match preview %q", i, name)
				}
			}
			if len(sess.images.GetUntracked()) != 0 || screen.Exists("id:attach-image") {
				t.Fatal("sent attachments remain in the composer")
			}
		})
	}
}

// TestComposerImagePreview checks the pasted picture's own actions.
func TestComposerImagePreview(t *testing.T) {
	built, screen, sess := startNativeSurfaceApp(t)
	onNativeUI(t, screen, built, func() {
		sess.images.Set([]remotewire.Image{{Data: assets.LogoPNG, MimeType: "image/png", Name: "粘贴的图片.png"}})
	})
	screen.WaitFor("id:attach-image", 5*time.Second)

	// A click on the picture enlarges it, and the dialog closes again.
	screen.Press("id:attach-image")
	screen.WaitFor("id:attach-image-viewer", 5*time.Second)
	screen.WaitFor("id:attach-image-picture", 5*time.Second)
	screen.Press("text:关闭")
	screen.WaitForGone("id:attach-image-picture", 5*time.Second)

	// The menu a secondary click opens offers the bytes back.
	screen.RightClick("id:attach-image")
	screen.WaitFor("text:复制图片", 5*time.Second)
	screen.WaitFor("text:另存图片…", 5*time.Second)
	screen.Press("text:复制图片")
	screen.WaitFor("text:已复制图片", 5*time.Second)

	// The corner control still takes the picture out of the composer.
	screen.Press("role:button 移除图片")
	screen.WaitForGone("id:attach-image", 5*time.Second)
	if got := sess.images.GetUntracked(); len(got) != 0 {
		t.Fatalf("images=%+v; want the removed picture gone", got)
	}
}
