//go:build !js && !android && !ios

package workbench

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

func TestGitActionErrorCanBeSelected(t *testing.T) {
	const failure = "fixture push failed at /fixture/project\nfirst diagnostic line\nsecond diagnostic line\nthird diagnostic line\nlast diagnostic line"
	a, screen := detailsSelectionFixture(t, func(a *app) core.Node {
		a.git = &gitRepo{err: core.NewSignal(a.cx, failure), msg: core.NewSignal(a.cx, "Commit draft")}
		return core.View{Style: ui.FillRest, Children: []core.Node{
			core.Input{TestID: "fixture-commit-message", Value: a.git.msg.Get, OnChange: a.git.msg.Set},
			core.Show{When: func() bool { return a.git.err.Get() != "" }, Then: a.gitError},
		}}
	})
	screen.Type("id:fixture-commit-message", " continued")
	field := screen.Find("id:fixture-commit-message")
	id, draft := field.ID, field.Text
	selectDetailsText(t, a, screen, "git-error-text", "id:git-error-content")
	screen.Key("mod+a")
	if copied := copyAskSelection(t, screen, a, func(s string) bool { return strings.Contains(s, "last diagnostic line") }); copied != failure {
		t.Fatalf("Git error clipboard = %q; want complete diagnostic", copied)
	}
	if screen.Find("id:git-error-content").MaxLines != 0 {
		t.Fatal("Git diagnostic is still truncated")
	}
	screen.Press("id:fixture-commit-message")
	screen.Key("End")
	screen.Type("id:fixture-commit-message", " again")
	if after := screen.Find("id:fixture-commit-message"); after.ID != id || after.Text != draft+" again" || !after.Focused {
		t.Fatal("Git draft cannot continue editing after copying")
	}
	screen.Press("id:git-error-dismiss")
	if screen.Exists("id:git-error-content") {
		t.Fatal("Git error dismiss no longer works")
	}
}

func TestReviewPatchErrorCanBeSelected(t *testing.T) {
	for _, loaded := range []bool{false, true} {
		name := "initial"
		if loaded {
			name = "cached-refresh"
		}
		t.Run(name, func(t *testing.T) {
			failure := "fixture patch unavailable at /fixture/main.go\n" + strings.Repeat("diagnostic line\n", 14) + "last diagnostic line"
			a, screen := detailsSelectionFixture(t, func(a *app) core.Node {
				a.langRev = core.NewSignal(a.cx, 0)
				a.reduceEffects = core.NewSignal(a.cx, true)
				a.review = newReview(a.cx)
				a.review.state.Set(reviewState{Checked: true, PatchLoaded: loaded, PatchError: failure,
					Patch: "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-old line\n+new line\n"})
				return a.reviewPatchPane()
			})
			if nsgotest.Target() == "" {
				selectDetailsText(t, a, screen, "review-patch-error-text", "id:review-patch-error-content")
			} else {
				// Target the visible viewport: DragAt on the tall text reveals its
				// middle first, putting the text's first line outside this short scroll.
				screen.DragAt("id:review-patch-error-scroll", core.Point{X: 1, Y: 6}, core.Point{X: 90})
				copyAskSelection(t, screen, a, func(s string) bool {
					return s != "" && strings.Contains(failure, s)
				})
			}
			screen.Key("mod+a")
			if copied := copyAskSelection(t, screen, a, func(s string) bool { return strings.Contains(s, "last diagnostic line") }); copied != failure {
				t.Fatalf("patch error clipboard = %q; want complete diagnostic", copied)
			}
			if screen.Find("id:review-patch-error-content").MaxLines != 0 {
				t.Fatal("patch error is truncated")
			}
			if screen.Enabled("id:review-patch-copy") {
				t.Fatal("failed patch may not be copied as a successful diff")
			}
			if loaded && !screen.Exists("id:review-patch-content") {
				t.Fatal("selecting refresh failure removed the cached patch")
			}
			button := "review-patch-refresh"
			if !loaded {
				button = "review-patch-retry"
			}
			// With no selected repository this is a no-op, never a network request.
			screen.Press("id:" + button)
			if !screen.Exists("id:review-patch-error-content") {
				t.Fatal("retry unexpectedly lost the diagnostic with no repository selected")
			}
		})
	}
}
