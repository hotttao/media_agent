package teamwork_project

import (
	"context"
	"errors"
	"github.com/google/uuid"
	calls "media_agent/media_agent_gateway/biz/domain/agent_call"
	tasks "media_agent/media_agent_gateway/biz/domain/agent_task"
	d "media_agent/media_agent_gateway/biz/domain/teamwork_runtime"
	"media_agent/media_agent_gateway/biz/shared/client"
	callflow "media_agent/media_agent_gateway/biz/workflow/agent_call"
)

type TaskFacts interface {
	Get(context.Context, string) (*tasks.Task, error)
}
type CallFacts interface {
	Get(context.Context, string) (*calls.Call, error)
	DeliveryCall(context.Context, string, string, string) (*calls.Call, error)
	CallsForRun(context.Context, string, string, int) ([]calls.Call, error)
}

// trustedRun requires the native Runtime-attested submission key. A SessionLink
// alone cannot elevate an ordinary user Turn on an existing coordinator Session.
func (w *Workflow) trustedRun(ctx context.Context, c callflow.Caller) (*d.ProjectRun, error) {
	if c.TaskID == "" || c.TurnID == "" {
		return nil, nil
	}
	if _, e := uuid.Parse(c.TaskID); e != nil {
		return nil, nil
	}
	link, e := w.Store.SessionLink(ctx, c.SessionID)
	if errors.Is(e, d.ErrProjectNotFound) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if link.Role != "coordinator" {
		return nil, nil
	}
	run, e := w.Store.GetRun(ctx, link.RunID, false)
	if e != nil {
		return nil, e
	}
	if run.OwnerUserID != c.UserID || run.CoordinatorSessionID != c.SessionID || run.CoordinatorWorkspaceID != c.WorkspaceID || run.OrganizationID != c.OrganizationID {
		return nil, d.ErrProjectForbidden
	}
	if w.TaskFacts == nil {
		return nil, d.ErrProjectInvalid
	}
	task, e := w.TaskFacts.Get(ctx, c.TaskID)
	if errors.Is(e, tasks.ErrNotFound) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if task.SessionID != c.SessionID || task.RequestedBy != c.UserID || task.WorkspaceID != c.WorkspaceID {
		return nil, d.ErrProjectForbidden
	}
	switch task.Source {
	case "teamwork_chat":
		if task.SourceResourceID != run.ID {
			return nil, d.ErrProjectForbidden
		}
		input, e := w.Store.FindInput(ctx, run.ID, task.IdempotencyKey)
		if e != nil {
			return nil, e
		}
		if input.TaskID != task.ID {
			return nil, d.ErrProjectForbidden
		}
	case "agent_call_result":
		if w.CallFacts == nil {
			return nil, d.ErrProjectInvalid
		}
		call, e := w.CallFacts.DeliveryCall(ctx, task.SourceResourceID, c.SessionID, task.ID)
		if e != nil {
			return nil, e
		}
		if call.ProjectRunID == "" {
			return nil, nil
		}
		if call.ProjectRunID != run.ID || call.CallerWorkspaceID != c.WorkspaceID {
			return nil, d.ErrProjectForbidden
		}
	default:
		return nil, nil
	}
	if tasks.IsTerminal(task.Status) || task.Status == tasks.StatusQueued || !task.SubmissionStarted && task.TurnID == "" || task.TurnID != "" && task.TurnID != c.TurnID {
		return nil, d.ErrProjectForbidden
	}
	return run, nil
}

type TurnContext struct {
	Run     *d.ProjectRun
	Project client.TeamworkProject
}

func (w *Workflow) ContextForTurn(ctx context.Context, c callflow.Caller) (*TurnContext, error) {
	run, e := w.trustedRun(ctx, c)
	if e != nil || run == nil {
		return nil, e
	}
	if run.State != "active" {
		return nil, d.ErrProjectForbidden
	}
	p, e := w.Control.Current(ctx, c.UserID, run.ProjectID)
	if e != nil {
		return nil, commandError(e)
	}
	if p.ID != run.ProjectID || p.OwnerUserID != run.OwnerUserID || p.CoordinatorWorkspaceID != run.CoordinatorWorkspaceID || p.OrganizationID != run.OrganizationID {
		return nil, d.ErrProjectForbidden
	}
	return &TurnContext{Run: run, Project: p}, nil
}
func (w *Workflow) PrepareCall(ctx context.Context, c callflow.Caller, target string) (*callflow.CallProjectScope, error) {
	trusted, e := w.ContextForTurn(ctx, c)
	if e != nil {
		if errors.Is(e, d.ErrProjectForbidden) {
			return nil, calls.ErrForbidden
		}
		return nil, e
	}
	if trusted == nil {
		return nil, nil
	}
	p := trusted.Project
	for _, m := range p.Members {
		if m.WorkspaceID != target || target == p.CoordinatorWorkspaceID {
			continue
		}
		if p.SharedEnabled && p.ResourceState != "ready" {
			return nil, calls.ErrConflict
		}
		return &callflow.CallProjectScope{RunID: trusted.Run.ID, ProjectID: p.ID, OrganizationID: p.OrganizationID, CoordinatorWorkspaceID: p.CoordinatorWorkspaceID, OwnerUserID: p.OwnerUserID, TargetOwnerUserID: m.OwnerUserID, MemberID: m.ID, TargetWorkspaceID: target, RosterVersion: p.Version}, nil
	}
	// Ordinary independently authorized targets remain available; roster metadata
	// does not become a global allow-list for the caller's existing permissions.
	return nil, nil
}
func (w *Workflow) LinkCall(ctx context.Context, scope *callflow.CallProjectScope, c *calls.Call) error {
	if scope == nil || c.ProjectRunID != scope.RunID || c.ProjectMemberID != scope.MemberID || c.ProjectRosterVersion != scope.RosterVersion || c.OwnerUserID != scope.OwnerUserID || c.TargetWorkspaceID != scope.TargetWorkspaceID || c.ExecutionOwner() != scope.TargetOwnerUserID {
		return calls.ErrForbidden
	}
	// Joins the caller's Call/Session/Task transaction; no Control/Runtime RPC.
	if e := w.Store.LockProject(ctx, scope.ProjectID); e != nil {
		return e
	}
	if e := w.allowSnapshot(ctx, client.TeamworkProject{ID: scope.ProjectID, OrganizationID: scope.OrganizationID, CoordinatorWorkspaceID: scope.CoordinatorWorkspaceID, OwnerUserID: scope.OwnerUserID, Version: scope.RosterVersion, State: "active"}); e != nil {
		return e
	}
	run, e := w.Store.GetRun(ctx, scope.RunID, false)
	if e != nil {
		return e
	}
	if run.State != "active" || run.ProjectID != scope.ProjectID || run.CoordinatorSessionID != c.ParentSessionID || run.CoordinatorWorkspaceID != c.CallerWorkspaceID {
		return calls.ErrForbidden
	}
	child, e := w.Registrations.GetOwned(ctx, c.ChildSessionID, c.ExecutionOwner())
	if e != nil {
		return e
	}
	if child.WorkspaceID != scope.TargetWorkspaceID {
		return calls.ErrForbidden
	}
	return w.Store.LinkSession(ctx, &d.ProjectSessionLink{RunID: run.ID, MemberID: scope.MemberID, WorkspaceID: scope.TargetWorkspaceID, SessionID: child.ID, Role: "member", CallID: c.ID, ParentSessionID: c.ParentSessionID, CreatedAt: c.CreatedAt})
}
