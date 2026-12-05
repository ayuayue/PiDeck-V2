//go:build !js && !android && !ios

package workbench

import (
	"strconv"
	"strings"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

type modelSettingsPicker struct {
	id, label, placeholder, search, empty string
	items                                 func() []base.SelectItem
	value                                 func() string
	disabled                              func() bool
	onChange                              func(string)
	onClear                               func()
}

// modelSettingsSelect keeps identities, search and focus stable as the
// provider's models change. Its list opens beside, rather than over, the field.
func (a *app) modelSettingsSelect(cx *core.Scope, p modelSettingsPicker) core.Node {
	colors := ui.ColorsOf(cx)
	open := core.NewSignal(cx, false)
	selected := func() string {
		value := p.value()
		for _, item := range p.items() {
			if item.Value == value {
				return item.Title
			}
		}
		return value
	}
	textStyle := func() core.Style {
		if p.value() == "" || p.disabled != nil && p.disabled() {
			return core.Style{Color: colors.Muted()}
		}
		return core.Style{Color: colors.Text()}
	}
	clearSpace := core.Points(0)
	if p.onClear != nil {
		clearSpace = 24
	}
	return core.View{Style: core.Style{Gap: 5, MinWidth: core.Pt(0)}, Children: []core.Node{
		ui.Text(p.label, viewkit.PanelCaptionSize, ui.Medium, colors.Muted),
		base.Select{
			TestID: p.id + "-root", Label: p.label, Items: p.items, Parts: true,
			Open: open.Get, OnOpenChange: func(value bool, _ base.Reason) { open.Set(value) },
			Value: func() *string {
				if value := p.value(); value != "" {
					return &value
				}
				return nil
			}, Disabled: p.disabled,
			OnChange: func(change base.SelectChange) {
				if change.Value != nil {
					p.onChange(*change.Value)
				} else if p.onClear != nil {
					p.onClear()
				}
			},
			NoItemAlign: true, Placement: core.PlaceBottom, Align: core.AlignStart, Offset: 4, Margin: 8,
			RootStyle: core.Style{Width: core.Pct(100), MinWidth: core.Pt(0)},
			Tooltip:   core.Text{ContentFunc: selected},
			Children: []core.Node{
				base.SelectTrigger{TestID: p.id, Style: core.Style{CornerRadius: 6, BorderWidth: 1, MinWidth: core.Pt(0)}, StyleFunc: func() core.Style {
					return core.Style{Background: colors.Surface(), BorderColor: colors.Line(), Hover: &core.Style{BorderColor: colors.Muted()}, FocusVisible: ui.FocusRing(cx, 2)}
				}, Children: []core.Node{
					core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, Padding: core.Symmetric(9, 10), MinHeight: core.Pt(46)}, Children: []core.Node{
						core.View{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 3, Padding: core.Edges{Right: clearSpace}}, Children: []core.Node{
							core.Text{ContentFunc: func() string {
								name, _, _ := strings.Cut(selected(), "\n")
								if name == "" {
									return p.placeholder
								}
								return name
							}, MaxLines: 1, EllipsizeMode: core.EllipsizeMiddle, Style: core.Style{FontSize: viewkit.PanelTextSize, MinWidth: core.Pt(0)}, StyleFunc: textStyle},
							core.Show{When: func() bool { return strings.Contains(selected(), "\n") }, Then: func(*core.Scope) core.Node {
								return core.Text{ContentFunc: func() string { _, id, _ := strings.Cut(selected(), "\n"); return id }, MaxLines: 1, EllipsizeMode: core.EllipsizeMiddle, Style: core.Style{FontSize: viewkit.PanelMicroSize, MinWidth: core.Pt(0)}, StyleFunc: ui.Colored(colors.Muted)}
							}},
						}},
						ui.Icon(lucide.ChevronDown, 14, colors.Muted),
					}},
				}},
				core.Show{When: func() bool { return p.onClear != nil }, Then: func(*core.Scope) core.Node {
					return base.SelectClear{TestID: p.id + "-clear", Label: apptext.T("清空"), Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Bottom: core.Pt(0), Right: core.Pt(30), Width: core.Pt(24), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, Children: []core.Node{ui.Icon(lucide.X, 12, colors.Muted)}}
				}}, base.SelectContent{TestID: p.id + "-popup", StyleFunc: func() core.Style { return a.menuCard(cx) }, Children: []core.Node{
					core.Func(func(cx *core.Scope) core.Node {
						// Native search inputs otherwise consume Escape by blurring.
						cx.OnKeyWith("escape", core.KeyOptions{When: core.KeyAlways}, func() { open.Set(false) })
						return nil
					}),
					base.SelectSearch{TestID: p.id + "-search", Placeholder: p.search, Label: p.search, Style: core.Style{Padding: core.All(8)}, Field: func(in core.Input) core.Node { return ui.Input(in) }},
					base.SelectList{Style: core.Style{MaxHeight: core.Pt(320)}, Item: func(item func() base.SelectItemState) core.Node {
						return core.Dynamic(func(cx *core.Scope) core.Node {
							e := item()
							name, id, _ := strings.Cut(e.Title, "\n")
							// Confirm on release. Closing on press-down lets Windows send
							// the rest of the click to the field underneath the popup.
							option := base.SelectOption{TestID: p.id + "-" + strconv.Itoa(e.Index),
								Style: core.Style{Padding: core.Symmetric(9, 10), CornerRadius: 5, Gap: 3, MinWidth: core.Pt(0)}, StyleFunc: func() core.Style {
									style := core.Style{Hover: &core.Style{Background: colors.Hover()}}
									if e.Selected || e.Highlighted {
										style.Background = colors.Hover()
									}
									return style
								}, Children: []core.Node{
									core.Text{Content: name, MaxLines: 2, Style: core.Style{FontSize: viewkit.PanelTextSize, MinWidth: core.Pt(0)}, StyleFunc: ui.Colored(colors.Text)},
									core.Show{When: func() bool { return id != "" }, Then: func(*core.Scope) core.Node {
										return core.Text{Content: id, MaxLines: 2, EllipsizeMode: core.EllipsizeMiddle, Style: core.Style{FontSize: viewkit.PanelMicroSize, MinWidth: core.Pt(0)}, StyleFunc: ui.Colored(colors.Muted)}
									}},
								}}.Render(cx).(core.View)
							option.OnPressDown = nil
							return option
						})
					}},
					base.SelectEmpty{Children: []core.Node{ui.Text(p.empty, viewkit.PanelTextSize, ui.Regular, colors.Muted)}},
				}},
			},
		},
	}}
}

func modelSettingsItems(models []modelConfig, selected string) []base.SelectItem {
	items := make([]base.SelectItem, 0, len(models)+1)
	found := false
	for _, model := range models {
		name := model.Name
		if name == "" {
			name = model.ID
		}
		items = append(items, base.SelectItem{Value: model.ID, Title: name + "\n" + model.ID})
		found = found || model.ID == selected
	}
	if selected != "" && !found {
		items = append(items, base.SelectItem{Value: selected, Title: selected})
	}
	return items
}
