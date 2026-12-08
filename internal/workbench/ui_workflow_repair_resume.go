//go:build !js && !android && !ios

package workbench

import (
	"context"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/orchestration"
)

func (a *app) workflowRepairResumeControls(cx *core.Scope, ref workflowRef, run orchestration.Workflow) core.Node {
	if run.Template != "implement_review" || run.State != orchestration.RepairPending || run.Generation != 1 ||
		run.RepairRequestID == "" || run.Resume != nil || run.ID != ref.id || run.Scope.Project != ref.project || run.Scope.Owner != ref.owner {
		return nil
	}
	colors := ui.ColorsOf(cx)
	failure := core.NewSignal(cx, "")
	// Keep the same request on a retry while this paused snapshot is displayed.
	request := orchestration.WorkflowResumeRequest{RequestID: newSessionID(), RepairRequestID: run.RepairRequestID,
		Generation: run.Generation, ExpectedRevision: run.Revision}
	resume := func() {
		if a.workflows.busy.GetUntracked() {
			return
		}
		a.workflows.busy.Set(true)
		failure.Set("")
		go func() {
			ctx, cancel := context.WithTimeout(a.lifetime, 10*time.Second)
			defer cancel()
			scope, err := a.workflowRepairScope(ctx, run)
			if err == nil {
				engine, _, openErr := a.orchestration.open()
				err = openErr
				if err == nil {
					_, err = engine.ResumeWorkflowRepair(ctx, scope, run.ID, request)
				}
			}
			a.cx.Post(func() {
				a.workflows.busy.Set(false)
				if err == nil {
					a.workflows.refresh.Update(func(n uint64) uint64 { return n + 1 })
				}
				if !cx.Disposed() && a.workflows.run.GetUntracked() == ref && err != nil {
					failure.Set(err.Error())
				}
			})
		}()
	}
	return core.View{TestID: "workflow-repair-resume-controls", Style: core.Style{Gap: 6, MinWidth: core.Pt(0)}, Children: []core.Node{
		workflowDetailText(apptext.T("恢复后将启动修复代次；项目检查仍需重新批准。"), colors.Muted),
		ui.Button{TestID: "workflow-repair-resume", Text: apptext.T("恢复修复执行"), Disabled: a.workflows.busy.Get, OnPress: resume},
		core.Text{TestID: "workflow-repair-resume-error", ContentFunc: failure.Get, StyleFunc: ui.Colored(colors.Danger)},
	}}
}
