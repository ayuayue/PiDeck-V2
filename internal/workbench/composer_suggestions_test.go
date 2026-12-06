//go:build !js && !android && !ios

package workbench

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestComposerCommandSuggestions(t *testing.T) {
	commands := []string{"compact", "skill:review", "/explain", "skill:debug", "skill:review", "bad command", "skill:"}
	for _, tc := range []struct {
		trigger, query string
		want           []string
	}{
		{"/", "EXPL", []string{"/explain "}},
		{"$", "", []string{"/skill:review ", "/skill:debug "}},
		{"$", "REV", []string{"/skill:review "}},
		{"$", "compact", nil},
		{"/", "missing", nil},
		{"?", "", nil},
	} {
		var got []string
		for _, row := range composerCommandSuggestions(tc.trigger, tc.query, commands) {
			got = append(got, row.Insert)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("suggestions(%q, %q) = %q, want %q", tc.trigger, tc.query, got, tc.want)
		}
	}
}

func TestComposerMultipleTriggers(t *testing.T) {
	a, screen, s := chatDesignFixture(t, 0)
	if err := os.WriteFile(filepath.Join(s.WS, "my note.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.scanWorkspaceFiles(s.WS)
	onNativeUI(t, screen, a, func() {
		s.agentClosed = true
		s.backend = "acp"
		s.turns.Set(nil)
		s.acpCommands.Set([]acpCommand{{Name: "explain"}, {Name: "skill:review"}})
	})
	for _, tc := range []struct{ draft, option, want string }{
		{"/expl", "/explain", "/explain "},
		{"$rev", "$review", "/skill:review "},
		{"看看 @my", "my note.txt", "看看 @\"my note.txt\" "},
	} {
		screen.Clear("id:composer")
		screen.Type("id:composer", tc.draft)
		screen.WaitFor("id:composer-suggestions", 5*time.Second)
		screen.WaitFor("text:"+tc.option, 5*time.Second)
		if tc.draft == "$rev" {
			shot(screen, "composer/skill-suggestions")
			screen.Press("text:" + tc.option)
		} else {
			if tc.draft == "/expl" {
				shot(screen, "composer/command-suggestions")
			}
			screen.Key("down")
			screen.Key("up")
			screen.Key("enter")
		}
		screen.WaitUntil(5*time.Second, func() bool { return screen.Find("id:composer").Text == tc.want })
		onNativeUI(t, screen, a, func() {
			if len(s.turns.GetUntracked()) != 0 {
				t.Error("accepting a suggestion submitted the draft")
			}
		})
	}
	for _, draft := range []string{"hello /expl", "price $rev", "echo $HOME", "a@my"} {
		screen.Clear("id:composer")
		screen.Type("id:composer", draft)
		if screen.Exists("id:composer-suggestions") {
			t.Fatalf("completion opened inside ordinary text %q", draft)
		}
	}
	screen.Clear("id:composer")
	screen.Type("id:composer", "/expl")
	screen.WaitFor("id:composer-suggestions", 5*time.Second)
	screen.Key("escape")
	screen.WaitForGone("id:composer-suggestions", 5*time.Second)
	if got := screen.Find("id:composer").Text; got != "/expl" {
		t.Fatalf("Escape changed the draft to %q", got)
	}
	if nsgotest.Target() == "" {
		screen.Clear("id:composer")
		screen.Compose("id:composer", "$rev")
		if screen.Exists("id:composer-suggestions") {
			t.Fatal("completion opened while the IME was composing")
		}
		screen.Commit("id:composer", "$rev")
		screen.WaitFor("text:$review", 5*time.Second)
	}
	shot(screen, "composer/multiple-triggers")
}
