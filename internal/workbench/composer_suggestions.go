//go:build !js && !android && !ios

package workbench

import (
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

func (a *app) composerSuggestions(s *session, trigger, query string, commands []string) []composerSuggestion {
	if trigger != "@" {
		return composerCommandSuggestions(trigger, query, commands)
	}
	files := mentionMatches(a.workspaceFiles(s.WS), query, 8)
	rows := make([]composerSuggestion, 0, len(files))
	for _, rel := range files {
		insert := "@" + rel + " "
		if strings.ContainsAny(rel, " \t") {
			insert = "@\"" + rel + "\" "
		}
		rows = append(rows, composerSuggestion{SuggestItem: base.SuggestItem{ID: rel, Label: rel, Insert: insert}, Icon: lucide.File})
	}
	return rows
}

// The backend owns the catalog. $ is only a completion shortcut for its
// advertised skill: commands; accepting it uses the same wire text as /.
func composerCommandSuggestions(trigger, query string, commands []string) []composerSuggestion {
	if trigger != "/" && trigger != "$" {
		return nil
	}
	var rows []composerSuggestion
	seen := make(map[string]bool)
	query = strings.ToLower(query)
	for _, command := range commands {
		name := strings.TrimPrefix(command, "/")
		if name == "" || strings.ContainsAny(name, " \t\r\n") || seen[name] {
			continue
		}
		seen[name] = true
		label, icon := "/"+name, lucide.Terminal
		if trigger == "$" {
			skill, ok := strings.CutPrefix(name, "skill:")
			if !ok || skill == "" {
				continue
			}
			label, icon = "$"+skill, lucide.Sparkles
		}
		if !strings.Contains(strings.ToLower(strings.TrimPrefix(label, trigger)), query) {
			continue
		}
		rows = append(rows, composerSuggestion{SuggestItem: base.SuggestItem{
			ID: name, Label: label, Insert: "/" + name + " ",
		}, Icon: icon})
		if len(rows) == 8 {
			break
		}
	}
	return rows
}
