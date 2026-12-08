//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/orchestration"
)

// Desktop controls reuse the original grant; opening a historical run never
// creates a new authorization. Parent-owned runs still require their live turn.
func (a *app) workflowRepairScope(ctx context.Context, run orchestration.Workflow) (orchestration.Scope, error) {
	type result struct {
		scope orchestration.Scope
		err   error
	}
	done := make(chan result, 1)
	a.cx.Post(func() {
		if ctx.Err() != nil || !a.workflowProjectTrusted(run.Scope.Project) {
			done <- result{err: errors.New("workflow requires a trusted local project")}
			return
		}
		if run.Scope.Owner == desktopWorkflowOwner {
			done <- result{scope: run.Scope}
			return
		}
		access := a.delegationAccessOnGraph(ctx, a.byID[run.Scope.Owner], true)
		if access.err == nil && (access.scope.Owner != run.Scope.Owner || access.scope.Project != run.Scope.Project ||
			access.scope.Grant != run.Scope.Grant || !access.scope.Deadline.Equal(run.Scope.Deadline)) {
			access.err = orchestration.ErrConflict
		}
		done <- result{scope: access.scope, err: access.err}
	})
	select {
	case value := <-done:
		return value.scope, value.err
	case <-ctx.Done():
		return orchestration.Scope{}, ctx.Err()
	}
}

func (a *app) workflowRepairControls(cx *core.Scope, ref workflowRef, status orchestration.WorkflowStatus) core.Node {
	run := status.Run
	if run.Template != "implement_review" || run.State != orchestration.RepairPending || run.Generation != 0 ||
		run.ID != ref.id || run.Scope.Project != ref.project || run.Scope.Owner != ref.owner {
		return nil
	}
	colors := ui.ColorsOf(cx)
	plan := core.NewSignal(cx, (*delegationRepairPlan)(nil))
	failure := core.NewSignal(cx, "")
	requestID := ""
	preflight := func(taskID string) {
		if a.workflows.busy.GetUntracked() {
			return
		}
		a.workflows.busy.Set(true)
		failure.Set("")
		plan.Set(nil)
		go func() {
			ctx, cancel := context.WithTimeout(a.lifetime, 10*time.Second)
			defer cancel()
			scope, err := a.workflowRepairScope(ctx, run)
			var summary *delegationRepairPlan
			if err == nil {
				engine, _, openErr := a.orchestration.open()
				err = openErr
				if err == nil {
					p, planErr := engine.PlanWorkflowRepair(ctx, scope, run.ID, taskID)
					err = planErr
					if err == nil {
						summary = &delegationRepairPlan{RunID: p.Snapshot.Run.ID, Revision: p.Snapshot.Run.Revision,
							FailedTaskID: p.FailedTaskID, AffectedNodes: p.AffectedNodes, AdditionalAttempts: p.AdditionalAttempts}
					}
				}
			}
			a.cx.Post(func() {
				a.workflows.busy.Set(false)
				if cx.Disposed() || a.workflows.run.GetUntracked() != ref {
					return
				}
				if err != nil {
					failure.Set(err.Error())
				} else {
					requestID = newSessionID()
					plan.Set(summary)
				}
			})
		}()
	}
	stage := func() {
		p := plan.GetUntracked()
		if p == nil || a.workflows.busy.GetUntracked() {
			return
		}
		a.workflows.busy.Set(true)
		failure.Set("")
		request := orchestration.WorkflowRepairRequest{RequestID: requestID, ExpectedRevision: p.Revision, FailedTaskID: p.FailedTaskID}
		go func() {
			ctx, cancel := context.WithTimeout(a.lifetime, 10*time.Second)
			defer cancel()
			scope, err := a.workflowRepairScope(ctx, run)
			if err == nil {
				engine, _, openErr := a.orchestration.open()
				err = openErr
				if err == nil {
					_, err = engine.StageWorkflowRepair(ctx, scope, run.ID, request)
				}
			}
			a.cx.Post(func() {
				a.workflows.busy.Set(false)
				if err == nil {
					a.workflows.refresh.Update(func(n uint64) uint64 { return n + 1 })
				}
				if !cx.Disposed() && a.workflows.run.GetUntracked() == ref {
					if err != nil {
						failure.Set(err.Error())
					} else {
						plan.Set(nil)
					}
				}
			})
		}()
	}
	rows := []core.Node{workflowDetailText(apptext.T("预检后可保存修复代次；保存后仍暂停，不会启动执行。"), colors.Muted)}
	for _, task := range status.Tasks {
		if task.State == orchestration.Failed && (task.Role == "review" || task.Role == "verify") {
			taskID := task.ID
			label := taskID
			for _, node := range run.Nodes {
				if node.TaskID == taskID {
					label = workflowStepLabel(node.ID)
					break
				}
			}
			rows = append(rows, ui.Button{TestID: "workflow-repair-plan-" + taskID, Text: apptext.T("修复预检") + " · " + label,
				Variant: ui.ButtonOutline, Disabled: a.workflows.busy.Get, OnPress: func() { preflight(taskID) }})
		}
	}
	rows = append(rows, core.Dynamic(func(cx *core.Scope) core.Node {
		if p := plan.Get(); p != nil {
			labels := make([]string, len(p.AffectedNodes))
			for i, node := range p.AffectedNodes {
				labels[i] = workflowStepLabel(node)
			}
			return core.View{TestID: "workflow-repair-plan", Style: core.Style{Gap: 6}, Children: []core.Node{
				workflowDetailText(apptext.T("受影响步骤：%s；额外尝试：%d", strings.Join(labels, " · "), p.AdditionalAttempts), colors.Text),
				ui.Button{TestID: "workflow-repair-stage", Text: apptext.T("保存修复代次"), Disabled: a.workflows.busy.Get, OnPress: stage},
			}}
		}
		return nil
	}), core.Text{TestID: "workflow-repair-error", ContentFunc: failure.Get, StyleFunc: ui.Colored(colors.Danger)})
	return core.View{TestID: "workflow-repair-controls", Style: core.Style{Gap: 6, MinWidth: core.Pt(0)}, Children: rows}
}
