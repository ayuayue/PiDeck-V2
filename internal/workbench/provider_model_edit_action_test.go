//go:build !js && !android && !ios

package workbench

import (
	"os"
	"testing"
	"time"

	"example.com/pideck/internal/apptext"
	"github.com/nsgo-dev/nsgo/core"
)

func TestProviderModelExplicitEditAction(t *testing.T) {
	a, screen := startNativeSettingsApp(t)
	onNativeUI(t, screen, a, func() {
		a.openSettingsPane()
		a.openSettingsSection("models")
		a.openProviderWorkspace("fixture", "models")
	})

	const edit = "id:provider-model-edit-fixture-chat"
	for _, width := range []core.Points{900, 1520} {
		screen.Resize(width, 640)
		screen.WaitFor(edit, 5*time.Second)
		if len(screen.QueryMounted("id:provider-model-advanced-fixture-chat")) != 0 {
			t.Fatal("model card still exposes a separate advanced settings action")
		}
		settingsShellLabelFits(t, screen.Find(edit), screen.Find("id:provider-dialog").Bounds())

		screen.Press("id:provider-model-select-fixture-chat")
		selected := false
		onNativeUI(t, screen, a, func() {
			selected = a.providerManagerState().selectedModels.GetUntracked()["fixture-chat"]
			if a.providerModelEditing.GetUntracked() != "" {
				t.Error("selecting the model unexpectedly opened its editor")
			}
		})
		// Hit the visible text through Windows input, not just the action callback.
		screen.PressAt(edit+" >> text:"+apptext.T("编辑"), core.Point{X: 6, Y: 6})
		screen.WaitFor("id:provider-model-name", 5*time.Second)
		screen.WaitFor("id:provider-model-user-agent", 5*time.Second)
		onNativeUI(t, screen, a, func() {
			if id, name := a.providerModelEditing.GetUntracked(), a.providerModelName.GetUntracked(); id != "fixture-chat" || name != "Fixture Chat" {
				t.Errorf("edit action opened model %q (%q); want fixture-chat (Fixture Chat)", id, name)
			}
		})
		screen.Press("id:provider-model-cancel")
		screen.WaitFor(edit, 5*time.Second)
		onNativeUI(t, screen, a, func() {
			if got := a.providerManagerState().selectedModels.GetUntracked()["fixture-chat"]; got != selected {
				t.Errorf("editing changed the model selection: got %t, want %t", got, selected)
			}
		})
	}
}

func TestProviderModelUnifiedRenameRetry(t *testing.T) {
	a, screen := startNativeSettingsApp(t)
	if err := saveModelThinkingDefault("fixture", "fixture-chat", "high"); err != nil {
		t.Fatal(err)
	}
	onNativeUI(t, screen, a, func() {
		a.openSettingsPane()
		a.openSettingsSection("models")
		a.openProviderWorkspace("fixture", "models")
	})
	screen.WaitFor("id:provider-model-edit-fixture-chat", 5*time.Second)
	screen.Press("id:provider-model-edit-fixture-chat")
	screen.WaitFor("id:provider-model-user-agent", 5*time.Second)
	screen.Clear("id:provider-model-id")
	screen.Type("id:provider-model-id", "retry-chat")
	screen.Type("id:provider-model-user-agent", "RetryAgent/1")
	path := piSettingsPath()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	screen.Press("id:provider-model-save")
	screen.WaitUntil(5*time.Second, func() bool {
		failed := false
		onNativeUI(t, screen, a, func() {
			f := a.providerManagerState().modelAdvanced
			failed = f != nil && f.problem.GetUntracked() != "" && !a.providerManagerState().busy.GetUntracked()
		})
		return failed
	})
	if got := screen.FindMounted("id:provider-model-user-agent").Text; got != "RetryAgent/1" {
		t.Fatalf("partial rename lost the draft: %q", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	screen.Press("id:provider-model-save")
	screen.WaitFor("id:provider-model-retry-chat", 5*time.Second)
	if level, err := readModelThinkingDefault("fixture", "retry-chat"); err != nil || level != "high" {
		t.Fatalf("rename retry lost the thinking default: level=%q err=%v", level, err)
	}
	if level, err := readModelThinkingDefault("fixture", "fixture-chat"); err != nil || level != "" {
		t.Fatalf("rename retry retained the old thinking reference: level=%q err=%v", level, err)
	}
}

func TestProviderModelUnifiedEditValidatesAndRenames(t *testing.T) {
	a, screen := startNativeSettingsApp(t)
	onNativeUI(t, screen, a, func() {
		a.openSettingsPane()
		a.openSettingsSection("models")
		a.openProviderWorkspace("fixture", "models")
	})
	screen.WaitFor("id:provider-model-edit-fixture-chat", 5*time.Second)
	screen.Press("id:provider-model-edit-fixture-chat")
	screen.WaitFor("id:provider-model-user-agent", 5*time.Second)
	screen.Clear("id:provider-model-name")
	screen.Type("id:provider-model-name", "Unified Chat")
	screen.Type("id:provider-model-user-agent", "UnifiedAgent/1")
	screen.Press("id:provider-model-thinking-default")
	screen.Press("id:provider-model-thinking-default-3")
	screen.Press("id:provider-model-tier-add")
	screen.Press("id:provider-model-save")
	screen.WaitFor("text:"+apptext.T("请填写每个价格档位的输入 tokens 阈值。"), 5*time.Second)
	cfg, _, _, err := readProviderConnection("fixture")
	if err != nil || cfg.Models[0].Name != "Fixture Chat" {
		t.Fatalf("invalid advanced draft saved the basic fields: models=%+v err=%v", cfg.Models, err)
	}
	screen.Type("id:provider-model-tier-0-inputTokensAbove", "65536")
	screen.Clear("id:provider-model-id")
	screen.Type("id:provider-model-id", "unified-chat")
	screen.Press("id:provider-model-save")
	screen.WaitFor("id:provider-model-unified-chat", 5*time.Second)
	cfg, _, _, err = readProviderConnection("fixture")
	if err != nil || cfg.Models[0].ID != "unified-chat" || cfg.Models[0].Name != "Unified Chat" {
		t.Fatalf("unified save lost basic fields: models=%+v err=%v", cfg.Models, err)
	}
	advanced, err := readModelAdvanced("fixture", "unified-chat")
	if err != nil || advanced.UserAgent != "UnifiedAgent/1" || len(advanced.Tiers) != 1 {
		t.Fatalf("unified save lost advanced fields: config=%+v err=%v", advanced, err)
	}
	if level, err := readModelThinkingDefault("fixture", "unified-chat"); err != nil || level != "low" {
		t.Fatalf("unified save lost thinking default after rename: level=%q err=%v", level, err)
	}
}
