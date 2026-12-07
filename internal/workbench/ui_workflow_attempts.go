//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/orchestration"
)

func (a *app) workflowAttemptHistory(cx *core.Scope, task orchestration.Task) core.Node {
	return workflowAttempts(cx, task.ID, func(ctx context.Context, after int64) (delegationAttemptsPage, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		engine, _, err := a.orchestration.open()
		if err != nil {
			return delegationAttemptsPage{}, err
		}
		records, err := engine.Attempts(ctx, task.Scope.Owner, task.ID, after, 11)
		if err != nil {
			return delegationAttemptsPage{}, err
		}
		return delegationAttemptPage(task.ID, after, 10, records)
	})
}

// The resource belongs to the expanded panel, so closing it cancels its read.
func workflowAttempts(cx *core.Scope, taskID string, fetch func(context.Context, int64) (delegationAttemptsPage, error)) core.Node {
	open := core.NewSignal(cx, false)
	colors := ui.ColorsOf(cx)
	return core.View{Style: core.Style{Gap: 6, MinWidth: core.Pt(0)}, Children: []core.Node{
		ui.Button{TestID: "workflow-attempts-" + taskID, Text: apptext.T("尝试历史"), Size: ui.SizeSmall, Variant: ui.ButtonGhost,
			Style: core.Style{AlignSelf: core.AlignStart}, OnPress: func() { open.Update(func(v bool) bool { return !v }) }},
		core.Show{When: open.Get, Then: func(cx *core.Scope) core.Node {
			after := core.NewSignal(cx, int64(0))
			page := core.NewResource(cx, func() (int64, bool) { return after.Get(), true },
				func(ctx context.Context, cursor int64, _ core.ResourceInfo) (delegationAttemptsPage, error) {
					return fetch(ctx, cursor)
				})
			return core.View{TestID: "workflow-attempt-panel-" + taskID, Style: core.Style{Gap: 6, MinWidth: core.Pt(0)}, Children: []core.Node{
				core.Dynamic(func(cx *core.Scope) core.Node {
					if page.Loading() {
						return ui.Text(apptext.T("正在读取…"), 12, ui.Regular, colors.Muted)
					}
					if err := page.Err(); err != nil {
						return workflowDetailText(err.Error(), colors.Danger)
					}
					value, ok := page.Get()
					if !ok {
						return nil
					}
					if len(value.Attempts) == 0 {
						return workflowDetailText(apptext.T("没有已记录的尝试；旧记录与未派发步骤不会补造执行证据。"), colors.Muted)
					}
					rows := make([]core.Node, 0, len(value.Attempts))
					for _, record := range value.Attempts {
						rows = append(rows, workflowAttemptEvidence(cx, record))
					}
					return core.View{Style: core.Style{Gap: 8, MinWidth: core.Pt(0)}, Children: rows}
				}),
				core.View{Style: workflowActionsStyle(), Children: []core.Node{
					ui.Button{TestID: "workflow-attempt-refresh-" + taskID, Text: apptext.T("刷新"), Variant: ui.ButtonGhost, Size: ui.SizeSmall,
						Disabled: page.Loading, OnPress: func() {
							if after.GetUntracked() == 0 {
								page.Refetch()
							} else {
								after.Set(0)
							}
						}},
					ui.Button{TestID: "workflow-attempt-more-" + taskID, Text: apptext.T("下一页"), Variant: ui.ButtonGhost, Size: ui.SizeSmall,
						Disabled: func() bool {
							value, ok := page.Get()
							return page.Loading() || page.Err() != nil || !ok || !value.HasMore
						},
						OnPress: func() {
							value, ok := page.Get()
							if ok && value.HasMore {
								after.Set(value.NextAfterNumber)
							}
						}},
				}},
			}}
		}},
	}}
}

func workflowAttemptEvidence(cx *core.Scope, record orchestration.AttemptRecord) core.Node {
	colors := ui.ColorsOf(cx)
	task := record.Task
	identity := task.Attempt
	admitted := apptext.T("入场时间未知")
	if record.AdmittedAt != nil {
		admitted = apptext.T("入场时间 %s", record.AdmittedAt.Local().Format("2006-01-02 15:04:05"))
	}
	stopped := apptext.T("执行停止未确认")
	if task.Stopped {
		stopped = apptext.T("执行已停止")
	}
	// Keep the complete stored snapshot, including configuration and artifact
	// bindings. The shared page builder rejects oversized evidence, never clips it.
	raw, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		return workflowDetailText(err.Error(), colors.Danger)
	}
	expanded := core.NewSignal(cx, false)
	return core.View{TestID: "workflow-attempt-record-" + identity.ID, Style: core.Style{Gap: 4, MinWidth: core.Pt(0)}, Children: []core.Node{
		workflowDetailText(apptext.T("尝试 %d · %s", identity.Number, workflowStateLabel(task.State)), colors.Text),
		workflowDetailText(apptext.T("执行 ID %s · fence %d", identity.ID, identity.Fence), colors.Muted),
		workflowDetailText(admitted+" · "+stopped, colors.Muted),
		ui.Collapsible{TestID: "workflow-attempt-evidence-" + identity.ID, Text: apptext.T("完整执行证据"), Open: expanded.Get, OnOpenChange: expanded.Set,
			Content: workflowDetailText(string(raw), colors.Text)},
	}}
}
