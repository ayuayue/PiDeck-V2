//go:build !js && !android && !ios

package workbench

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestNormalizeKeySequence(t *testing.T) {
	for input, want := range map[string]string{
		" Ctrl + K   control + C ": "ctrl+k ctrl+c",
		"cmd+k command+c":          "meta+k meta+c",
		"option+return F5":         "alt+enter f5",
		"g g":                      "g g",
		"ctrl++ ctrl+-":            "ctrl++ ctrl+-",
		"+":                        "+",
		"ctrl+":                    "",
		"ctrl+k ctrl+":             "",
		"ctrl k":                   "",
		"ctrl+wat+k":               "",
	} {
		if got := normalizeKey(input); got != want {
			t.Errorf("normalizeKey(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestKeybindingSequenceConflicts(t *testing.T) {
	bindings := map[string]string{"ctrl+k ctrl+c": "comment"}
	for _, key := range []string{"ctrl+k", "ctrl+k ctrl+c", "ctrl+k ctrl+c ctrl+x"} {
		if got := keybindingConflict(bindings, key, "other"); got != "comment" {
			t.Errorf("conflict for %q = %q", key, got)
		}
	}
	if got := keybindingConflict(bindings, "ctrl+k ctrl+u", "uncomment"); got != "" {
		t.Errorf("sibling sequences conflict: %s", got)
	}
	a := &app{cfg: config{Keybindings: map[string]string{"drawer": "mod+p ctrl+c"}}}
	resolved, _, conflicts := a.resolveKeybindings()
	if resolved["mod+p"] != "palette" || resolved["mod+p ctrl+c"] != "" || len(conflicts) == 0 {
		t.Fatalf("prefix conflict not rejected: %v, %v", resolved, conflicts)
	}
}

func TestKeybindingSequenceRouterAndRemoval(t *testing.T) {
	a, screen := startTrayTestApp(t)
	screen.Post(func() {
		a.cfg.Keybindings = map[string]string{"palette": "ctrl+k ctrl+p"}
		a.applyKeybindings()
	})
	screen.Settle()
	screen.Key("ctrl+k")
	if len(screen.Query("text:搜索命令、会话或工作区…")) != 0 {
		t.Fatal("sequence prefix opened the palette")
	}
	screen.Key("escape")
	screen.Key("ctrl+p")
	if len(screen.Query("text:搜索命令、会话或工作区…")) != 0 {
		t.Fatal("Escape did not cancel the prefix")
	}
	screen.Key("ctrl+k")
	screen.Advance(core.KeySequenceTimeout + time.Millisecond)
	screen.Key("ctrl+p")
	if len(screen.Query("text:搜索命令、会话或工作区…")) != 0 {
		t.Fatal("expired sequence opened the palette")
	}
	screen.Key("ctrl+k")
	screen.Key("ctrl+p")
	screen.WaitFor("text:搜索命令、会话或工作区…", 5*time.Second)
	screen.Key("escape")
	screen.Post(func() {
		a.cfg.Keybindings = nil
		a.applyKeybindings()
		if a.boundKeys["ctrl+k ctrl+p"] != nil {
			t.Error("obsolete sequence listener retained")
		}
	})
	screen.Settle()
	// A stale ctrl+k prefix would consume mod+p instead of opening the palette.
	screen.Key("ctrl+k")
	screen.Key("mod+p")
	screen.WaitFor("text:搜索命令、会话或工作区…", 5*time.Second)
}
