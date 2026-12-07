//go:build !js && !android && !ios

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProviderThinkingMappingModesPreserveWireValues(t *testing.T) {
	a, screen := startNativeSettingsApp(t)
	initial := modelAdvancedConfig{ThinkingLevelMap: map[string]any{"high": "provider-high", "future": "provider-future", "off": ""}}
	if err := writeModelAdvanced("fixture", "fixture-chat", initial); err != nil {
		t.Fatal(err)
	}
	onNativeUI(t, screen, a, func() {
		a.openProviderDialog("fixture")
		a.selectProviderTab("models")
	})
	screen.WaitFor("id:provider-model-edit-fixture-chat", 5*time.Second)
	screen.Press("id:provider-model-edit-fixture-chat")
	screen.WaitFor("id:provider-model-thinking-xhigh", 5*time.Second)
	selectMode := func(level string, index string) {
		t.Helper()
		screen.ScrollIntoView("id:provider-model-thinking-" + level)
		screen.Press("id:provider-model-thinking-" + level)
		screen.Press("id:provider-model-thinking-" + level + "-" + index)
	}
	selectMode("high", "0") // Remove the override and inherit, rather than writing "high".
	selectMode("low", "1")  // Explicitly disable with null.
	selectMode("xhigh", "2")
	path := filepath.Join(piConfigDir(), "models.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	onNativeUI(t, screen, a, func() {
		if _, ok := a.providerModelAdvancedDraft(); ok {
			t.Error("accepted a newly selected custom mapping without an API value")
		}
	})
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatalf("invalid draft changed models.json: %v", err)
	}
	screen.ScrollIntoView("id:provider-model-thinking-value-xhigh")
	screen.Type("id:provider-model-thinking-value-xhigh", "provider-extra")
	input := screen.Find("id:provider-model-thinking-value-xhigh")
	screen.Type("id:provider-model-thinking-value-xhigh", "-effort")
	if current := screen.Find("id:provider-model-thinking-value-xhigh"); current.ID != input.ID || !current.Focused {
		t.Fatal("editing a wire value replaced its input or lost focus")
	}
	screen.Press("id:provider-model-save")
	screen.WaitFor("id:provider-model-edit-fixture-chat", 5*time.Second)
	got, err := readModelAdvanced("fixture", "fixture-chat")
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := got.ThinkingLevelMap["high"]; exists {
		t.Fatal("inherit retained an explicit mapping")
	}
	if value, exists := got.ThinkingLevelMap["low"]; !exists || value != nil {
		t.Fatal("disabled mapping was not persisted as null")
	}
	if got.ThinkingLevelMap["xhigh"] != "provider-extra-effort" || got.ThinkingLevelMap["future"] != "provider-future" || got.ThinkingLevelMap["off"] != "" {
		t.Fatalf("wire values or untouched mappings changed: %+v", got.ThinkingLevelMap)
	}
	if _, exists := got.ThinkingLevelMap["max"]; exists {
		t.Fatal("editing another level invented a max mapping")
	}
}
