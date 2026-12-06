//go:build !js && !android && !ios

package workbench

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/base/editor"
	"github.com/nsgo-dev/nsgo/core"
)

const maxInlaySource = 256 << 10

// Keep parsing off the graph and discard results from older drafts or tabs.
// Clearing on every change avoids displaying a hint against different text.
func editorInlays(cx *core.Scope, f *editorFile) func() []editor.Decoration {
	hints := core.NewSignalFunc(cx, []editor.Decoration(nil), nil)
	if f.Lang != "go" {
		return hints.Get
	}
	var generation uint64
	cx.Cleanup(func() { generation++ })
	cx.Effect(func() {
		source := f.Text.Get()
		generation++
		current := generation
		hints.Set(nil)
		if len(source) > maxInlaySource {
			return
		}
		cx.AfterFunc(200*time.Millisecond, func() {
			if current != generation {
				return
			}
			go func() {
				result := goLiteralInlays(source)
				cx.Post(func() {
					if current == generation {
						hints.Set(result)
					}
				})
			}()
		})
	})
	return hints.Get
}

// Literal defaults are known without resolving imports or invoking a language
// server. Object identity excludes reused names in mixed short declarations.
func goLiteralInlays(source string) []editor.Decoration {
	if len(source) > maxInlaySource {
		return nil
	}
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "editor.go", source, 0)
	if err != nil {
		return nil
	}
	var hints []editor.Decoration
	ast.Inspect(file, func(node ast.Node) bool {
		if len(hints) >= 256 {
			return false
		}
		assign, ok := node.(*ast.AssignStmt)
		if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != len(assign.Rhs) {
			return true
		}
		for i, lhs := range assign.Lhs {
			name, ok := lhs.(*ast.Ident)
			if !ok || name.Name == "_" || name.Obj == nil || name.Obj.Decl != assign {
				continue
			}
			expr := assign.Rhs[i]
			if unary, ok := expr.(*ast.UnaryExpr); ok && (unary.Op == token.ADD || unary.Op == token.SUB) {
				expr = unary.X
			}
			literal, ok := expr.(*ast.BasicLit)
			if !ok {
				continue
			}
			kind := ""
			switch literal.Kind {
			case token.STRING:
				kind = "string"
			case token.INT:
				kind = "int"
			case token.FLOAT:
				kind = "float64"
			case token.IMAG:
				kind = "complex128"
			case token.CHAR:
				kind = "rune"
			}
			if kind == "" {
				continue
			}
			offset := set.PositionFor(name.End(), false).Offset
			lineStart := strings.LastIndexByte(source[:offset], '\n') + 1
			column := 0
			for _, r := range source[lineStart:offset] {
				column += utf16.RuneLen(r)
			}
			position := editor.Position{Line: set.PositionFor(name.End(), false).Line - 1, Column: column}
			hints = append(hints, editor.Decoration{Range: editor.Range{Start: position, End: position}, Inlay: ": " + kind})
			if len(hints) == 256 {
				break
			}
		}
		return true
	})
	return hints
}
