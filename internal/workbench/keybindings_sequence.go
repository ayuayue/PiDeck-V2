//go:build !js && !android && !ios

package workbench

import "strings"

// normalizeKey preserves sequence boundaries while accepting spaces around +.
func normalizeKey(key string) string {
	fields := strings.Fields(strings.ToLower(key))
	var strokes []string
	for i := 0; i < len(fields); i++ {
		token := fields[i]
		for i+1 < len(fields) {
			next := fields[i+1]
			last := token[strings.LastIndexByte(token, '+')+1:]
			if (strings.HasSuffix(token, "+") && token != "+" && !strings.HasSuffix(token, "++")) ||
				(strings.HasPrefix(next, "+") && keyModifier(last) != "") {
				token += next
				i++
				continue
			}
			break
		}
		stroke := normalizeKeyStroke(token)
		if stroke == "" || (len(fields) > 1 && keyModifier(stroke) != "") {
			return ""
		}
		strokes = append(strokes, stroke)
	}
	return strings.Join(strokes, " ")
}

func keyModifier(key string) string {
	switch key {
	case "cmd", "command", "meta":
		return "meta"
	case "option", "alt":
		return "alt"
	case "control", "ctrl":
		return "ctrl"
	case "mod", "shift":
		return key
	}
	return ""
}

func normalizeKeyStroke(key string) string {
	if key == "+" {
		return key
	}
	var modifiers []string
	name := ""
	if strings.HasSuffix(key, "++") {
		modifiers, name = strings.Split(key[:len(key)-2], "+"), "+"
	} else {
		parts := strings.Split(key, "+")
		modifiers, name = parts[:len(parts)-1], parts[len(parts)-1]
	}
	if name == "" {
		return ""
	}
	if name == "return" {
		name = "enter"
	}
	given := map[string]bool{}
	for _, modifier := range modifiers {
		canonical := keyModifier(modifier)
		if canonical == "" {
			return ""
		}
		given[canonical] = true
	}
	var ordered []string
	for _, modifier := range []string{"mod", "ctrl", "alt", "shift", "meta"} {
		if given[modifier] {
			ordered = append(ordered, modifier)
		}
	}
	return strings.Join(append(ordered, name), "+")
}

// A single stroke and a sequence sharing it cannot both fire. Sibling
// sequences may share a prefix, such as ctrl+k ctrl+c and ctrl+k ctrl+u.
func keybindingConflict(bindings map[string]string, key, command string) string {
	for otherKey, otherCommand := range bindings {
		if otherCommand != command && (key == otherKey || strings.HasPrefix(key, otherKey+" ") || strings.HasPrefix(otherKey, key+" ")) {
			return otherCommand
		}
	}
	return ""
}
