//go:build !js && !android && !ios

package workbench

import (
	"reflect"

	"github.com/nsgo-dev/nsgo/base/camera"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
	uiflow "github.com/nsgo-dev/nsgo/ui/flow"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/orchestration"
)

// The caller mounts this once per run, outside the polled details subtree.
func (a *app) workflowTaskGraph(cx *core.Scope, status func() orchestration.WorkflowStatus) core.Node {
	colors := ui.ColorsOf(cx)
	wide := core.NewSignal(cx, false)
	selected := core.NewSignal(cx, "")
	cam, layout := &camera.State{}, &uiflow.State{}
	topology := core.NewMemoFunc(cx, func() []orchestration.WorkflowNode { return status().Run.Nodes },
		func(a, b []orchestration.WorkflowNode) bool { return reflect.DeepEqual(a, b) })
	refs := make(map[string]*core.Ref)
	open := func(id string) {
		if ref := refs[id]; ref != nil {
			selected.Set(id)
			ref.Reveal(core.RevealOptions{Vertical: core.ScrollAlignStart})
		}
	}
	data := core.NewMemoFunc(cx, func() uiflow.Data {
		var data uiflow.Data
		for _, node := range topology.Get() {
			data.Nodes = append(data.Nodes, uiflow.Node{ID: node.ID, Label: workflowStepLabel(node.ID), Width: 210, Height: 76,
				Content: core.Func(func(cx *core.Scope) core.Node {
					return workflowGraphCard(cx, node, status)
				})})
			for _, dep := range node.DependsOn {
				data.Edges = append(data.Edges, uiflow.Edge{Source: dep, Target: node.ID})
			}
		}
		return data
	}, func(a, b uiflow.Data) bool { return false })
	return core.View{TestID: "workflow-task-view", Style: core.Style{Gap: 8, MinWidth: core.Pt(0)},
		OnLayout: func(b core.Bounds) { wide.Set(b.Size.Width >= 720) }, Children: []core.Node{
			core.Show{When: wide.Get, Then: func(cx *core.Scope) core.Node {
				return core.View{TestID: "workflow-graph-panel", Style: core.Style{Gap: 6}, Children: []core.Node{
					core.View{Style: workflowActionsStyle(), Children: []core.Node{
						ui.Text(apptext.T("任务依赖图"), 13, ui.Semibold, colors.Text),
						ui.IconButton{TestID: "workflow-graph-zoom-out", Icon: lucide.ZoomOut, Label: apptext.T("缩小"), OnPress: cam.ZoomOut},
						ui.IconButton{TestID: "workflow-graph-zoom-in", Icon: lucide.ZoomIn, Label: apptext.T("放大"), OnPress: cam.ZoomIn},
						ui.Button{TestID: "workflow-graph-fit", Text: apptext.T("适应视图"), Size: ui.SizeSmall, Variant: ui.ButtonGhost, OnPress: cam.Fit},
						ui.Button{TestID: "workflow-graph-open", Text: apptext.T("查看步骤详情"), Size: ui.SizeSmall, Variant: ui.ButtonGhost,
							Disabled: func() bool { return refs[selected.Get()] == nil }, OnPress: func() { open(selected.Get()) }},
					}},
					uiflow.View{TestID: "workflow-graph", Data: data.Get, State: layout, Camera: cam,
						Label: apptext.T("任务依赖图"), Selected: selected.Get, OnSelect: selected.Set, OnOpen: open,
						Style: core.Style{Height: core.Pt(300), MinWidth: core.Pt(0), FlexShrink: core.Shrink(0)}},
				}}
			}},
			core.Each(topology.Get, func(node orchestration.WorkflowNode) string { return node.ID },
				func(cx *core.Scope, get func() orchestration.WorkflowNode, _ func() int) core.Node {
					id := get().ID
					ref := &core.Ref{}
					refs[id] = ref
					cx.Cleanup(func() { delete(refs, id) })
					return core.View{Ref: ref, TestID: "workflow-task-detail-" + id, Style: core.Style{BorderWidth: 1, CornerRadius: 7},
						StyleFunc: func() core.Style {
							border := colors.Border()
							if selected.Get() == id {
								border = colors.Accent()
							}
							return core.Style{BorderColor: border}
						}, Children: []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
							node := get()
							if task, ok := workflowGraphTask(status(), node.TaskID); ok {
								return a.workflowStep(cx, node, task)
							}
							return workflowDetailText(apptext.T("正在读取…"), colors.Muted)
						})}}
				}),
		}}
}

func workflowGraphTask(status orchestration.WorkflowStatus, taskID string) (orchestration.Task, bool) {
	for _, task := range status.Tasks {
		if task.ID == taskID {
			return task, true
		}
	}
	return orchestration.Task{}, false
}

func workflowGraphCard(cx *core.Scope, node orchestration.WorkflowNode, status func() orchestration.WorkflowStatus) core.Node {
	colors := ui.ColorsOf(cx)
	// flow retains Content by ID. Read current task facts in the card instead of
	// embedding the first snapshot in a replacement Card struct.
	state := core.NewMemo(cx, func() orchestration.State {
		if task, ok := workflowGraphTask(status(), node.TaskID); ok {
			return task.State
		}
		return ""
	})
	return uiflow.Card{Width: 210, Body: core.Group{
		core.Text{Content: workflowStepLabel(node.ID), MaxLines: 1, Style: core.Style{FontSize: 13, FontWeight: ui.Semibold}, StyleFunc: ui.Colored(colors.Text)},
		core.Text{TestID: "workflow-graph-state-" + node.ID, ContentFunc: func() string {
			if state.Get() == "" {
				return apptext.T("正在读取…")
			}
			return workflowStateLabel(state.Get())
		}, Style: core.Style{FontSize: 12}, StyleFunc: func() core.Style {
			ink := colors.Muted()
			switch state.Get() {
			case orchestration.Failed, orchestration.Unknown:
				ink = colors.Danger()
			case orchestration.Running, orchestration.Configuring, orchestration.RepairPending:
				ink = colors.Accent()
			}
			return core.Style{Color: ink}
		}},
	}}
}
