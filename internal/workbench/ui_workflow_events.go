//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/orchestration"
)

func (a *app) workflowEventTimeline(cx *core.Scope, ref workflowRef) core.Node {
	return workflowEvents(cx, func(ctx context.Context, cursor string) (orchestration.WorkflowEventCursorPage, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := a.workflowEventReadAllowed(ctx, ref); err != nil {
			return orchestration.WorkflowEventCursorPage{}, err
		}
		engine, _, err := a.orchestration.open()
		if err != nil {
			return orchestration.WorkflowEventCursorPage{}, err
		}
		// A fresh audit read also checks the authoritative run. Audit pages do not
		// form a synchronized projection with this independently read status.
		if cursor == "" {
			status, err := engine.WorkflowStatus(ctx, ref.owner, ref.id)
			if err != nil {
				return orchestration.WorkflowEventCursorPage{}, err
			}
			if status.Run.Scope.Project != ref.project {
				return orchestration.WorkflowEventCursorPage{}, orchestration.ErrConflict
			}
		}
		page, err := engine.WorkflowEventsSince(ctx, ref.owner, ref.project, ref.id, cursor, 50)
		if err != nil {
			return orchestration.WorkflowEventCursorPage{}, err
		}
		if err := a.workflowEventReadAllowed(ctx, ref); err != nil {
			return orchestration.WorkflowEventCursorPage{}, err
		}
		return page, nil
	}, func() { a.workflows.refresh.Update(func(n uint64) uint64 { return n + 1 }) })
}

func (a *app) workflowEventReadAllowed(ctx context.Context, ref workflowRef) error {
	done := make(chan error, 1)
	a.cx.Post(func() {
		if err := ctx.Err(); err != nil {
			done <- err
		} else if !a.workflowProjectTrusted(ref.project) {
			done <- errors.New("workflow requires a trusted local project")
		} else {
			done <- nil
		}
	})
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Keep only one bounded audit page. Closing or navigating away disposes the
// resource and cancels its read; no continuation is accepted from a failed page.
func workflowEvents(cx *core.Scope, fetch func(context.Context, string) (orchestration.WorkflowEventCursorPage, error), refreshStatus func()) core.Node {
	open := core.NewSignal(cx, false)
	colors := ui.ColorsOf(cx)
	return core.View{Style: core.Style{Gap: 6, MinWidth: core.Pt(0)}, Children: []core.Node{
		ui.Button{TestID: "workflow-events", Text: apptext.T("事件时间线"), Variant: ui.ButtonGhost, Size: ui.SizeSmall,
			Style: core.Style{AlignSelf: core.AlignStart}, OnPress: func() { open.Update(func(v bool) bool { return !v }) }},
		core.Show{When: open.Get, Then: func(cx *core.Scope) core.Node {
			cursor := core.NewSignal(cx, "")
			page := core.NewResource(cx, func() (string, bool) { return cursor.Get(), true },
				func(ctx context.Context, cursor string, _ core.ResourceInfo) (orchestration.WorkflowEventCursorPage, error) {
					return fetch(ctx, cursor)
				})
			return core.View{TestID: "workflow-events-panel", Style: core.Style{Gap: 6, MinWidth: core.Pt(0)}, Children: []core.Node{
				workflowDetailText(apptext.T("审计记录独立读取，不代表同一时刻的完整状态快照。"), colors.Muted),
				core.Dynamic(func(cx *core.Scope) core.Node {
					if page.Loading() {
						return workflowDetailText(apptext.T("正在读取…"), colors.Muted)
					}
					if err := page.Err(); err != nil {
						if errors.Is(err, orchestration.ErrWorkflowSnapshotRequired) {
							return workflowDetailText(apptext.T("历史已变化，请重新读取运行状态和事件。"), colors.Danger)
						}
						return workflowDetailText(err.Error(), colors.Danger)
					}
					value, ok := page.Get()
					if !ok {
						return nil
					}
					if len(value.Events) == 0 {
						return workflowDetailText(apptext.T("暂无已记录的事件；旧运行不会补造历史。"), colors.Muted)
					}
					rows := make([]core.Node, 0, len(value.Events))
					for _, event := range value.Events {
						rows = append(rows, workflowEventRow(cx, event))
					}
					return core.View{Style: core.Style{Gap: 8, MinWidth: core.Pt(0)}, Children: rows}
				}),
				core.View{Style: workflowActionsStyle(), Children: []core.Node{
					ui.Button{TestID: "workflow-events-refresh", Text: apptext.T("刷新"), Variant: ui.ButtonGhost, Size: ui.SizeSmall,
						Disabled: func() bool { return page.Loading() || errors.Is(page.Err(), orchestration.ErrWorkflowSnapshotRequired) }, OnPress: page.Refetch},
					ui.Button{TestID: "workflow-events-more", Text: apptext.T("下一页"), Variant: ui.ButtonGhost, Size: ui.SizeSmall,
						Disabled: func() bool {
							value, ok := page.Get()
							return page.Loading() || page.Err() != nil || !ok || !value.HasMore
						},
						OnPress: func() {
							value, ok := page.Get()
							if ok && value.HasMore {
								cursor.Set(value.NextCursor)
							}
						}},
					ui.Button{TestID: "workflow-events-reset", Text: apptext.T("重新读取状态和事件"), Variant: ui.ButtonGhost, Size: ui.SizeSmall,
						Disabled: page.Loading, OnPress: func() {
							refreshStatus()
							if cursor.GetUntracked() == "" {
								page.Refetch()
							} else {
								cursor.Set("")
							}
						}},
				}},
			}}
		}},
	}}
}

func workflowEventRow(cx *core.Scope, event orchestration.WorkflowEvent) core.Node {
	colors := ui.ColorsOf(cx)
	var fact struct {
		EntityID   string              `json:"entityId"`
		State      orchestration.State `json:"state"`
		RecordedAt string              `json:"recordedAt"`
	}
	if err := json.Unmarshal(event.Data, &fact); err != nil {
		return workflowDetailText(err.Error(), colors.Danger)
	}
	// Keep complete facts available; summary labels do not infer execution rights.
	raw, err := json.MarshalIndent(event, "", "  ")
	if err != nil {
		return workflowDetailText(err.Error(), colors.Danger)
	}
	expanded := core.NewSignal(cx, false)
	return core.View{TestID: "workflow-event-" + strconv.FormatInt(event.Seq, 10), Style: core.Style{Gap: 4, MinWidth: core.Pt(0)}, Children: []core.Node{
		workflowDetailText(fmt.Sprintf("#%d · %s · %s", event.Seq, fact.EntityID, workflowStateLabel(fact.State)), colors.Text),
		workflowDetailText(fact.RecordedAt, colors.Muted),
		ui.Collapsible{Text: apptext.T("完整事件事实"), TestID: "workflow-event-facts-" + strconv.FormatInt(event.Seq, 10),
			Open: expanded.Get, OnOpenChange: expanded.Set, Content: workflowDetailText(string(raw), colors.Text)},
	}}
}
