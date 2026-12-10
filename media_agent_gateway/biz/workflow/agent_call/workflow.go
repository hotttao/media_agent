package agent_call

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	d "media_agent/media_agent_gateway/biz/domain/agent_call"
	sessions "media_agent/media_agent_gateway/biz/domain/agent_session"
	task "media_agent/media_agent_gateway/biz/domain/agent_task"
	taskservice "media_agent/media_agent_gateway/biz/service/agent_task"
	"media_agent/media_agent_gateway/biz/shared/client"
)

type TxRunner interface {
	RunInTx(context.Context, func(context.Context) error) error
}
type SessionService interface {
	Prepare(context.Context, string, string, string, string) (*sessions.Session, error)
	Authorize(context.Context, string, string) (*sessions.Session, error)
}
type TaskService interface {
	Create(context.Context, taskservice.CreateCommand) (*task.Task, error)
	Get(context.Context, string, string) (*task.Task, error)
	Cancel(context.Context, string, string) (*task.Task, error)
}
type TargetAuthority interface {
	ResolveAgentIdentity(context.Context, string) (client.AgentIdentity, error)
}
type Caller struct{ UserID, OrganizationID, WorkspaceID, SessionID, TurnID, TaskID string }
type InvocationAuthority interface {
	ResolveInvocation(context.Context, string, string, string) (client.InvocationDecision, error)
	WorkspaceActive(context.Context, string) (bool, error)
}
type CallProjectScope struct {
	RunID, ProjectID, OrganizationID, CoordinatorWorkspaceID, OwnerUserID, TargetOwnerUserID, MemberID, TargetWorkspaceID string
	RosterVersion                                                                                                         int64
}
type ProjectCalls interface {
	PrepareCall(context.Context, Caller, string) (*CallProjectScope, error)
	LinkCall(context.Context, *CallProjectScope, *d.Call) error
}
type Workflow struct {
	ProjectCalls                 ProjectCalls
	Invocations                  InvocationAuthority
	MaxDepth, MaxCallsPerSession int
	Calls                        d.Repository
	Sessions                     SessionService
	Registrations                sessions.Repository
	Tasks                        TaskService
	Authority                    TargetAuthority
	Tx                           TxRunner
}

func (w *Workflow) authorize(ctx context.Context, c Caller) (*sessions.Session, error) {
	if c.UserID == "" || c.OrganizationID == "" || c.WorkspaceID == "" || c.SessionID == "" {
		return nil, d.ErrForbidden
	}
	parent, e := w.Sessions.Authorize(ctx, c.SessionID, c.UserID)
	if e != nil {
		return nil, e
	}
	if parent.WorkspaceID != c.WorkspaceID || (parent.Status != sessions.StatusStarting && parent.Status != sessions.StatusActive) {
		return nil, d.ErrForbidden
	}
	if parent.InvocationGrantID != "" {
		if w.Invocations == nil {
			return nil, d.ErrForbidden
		}
		decision, e := w.Invocations.ResolveInvocation(ctx, parent.InitiatorUserID, parent.RootCallerWorkspaceID, parent.WorkspaceID)
		if e != nil {
			return nil, e
		}
		if !decision.Allowed || decision.ExecutionUserID != parent.UserID || decision.GrantID != parent.InvocationGrantID || decision.GrantRevision != parent.InvocationGrantRevision {
			return nil, d.ErrForbidden
		}
	}
	return parent, nil
}
func (w *Workflow) Create(ctx context.Context, c Caller, r d.Request) (*d.Call, error) {
	r, e := r.Validate()
	if e != nil {
		return nil, e
	}
	if r.DeliveryPolicy == "foreground_with_receipt" {
		if c.TurnID == "" {
			return nil, d.ErrInvalid
		}
		if _, ok := w.Calls.(d.ForegroundRepository); !ok {
			return nil, d.ErrInvalid
		}
	}
	parent, e := w.authorize(ctx, c)
	if e != nil {
		return nil, e
	}
	if v, e := w.Calls.FindByKey(ctx, c.SessionID, r.RequestKey); e == nil {
		return matching(v, c, r)
	} else if !errors.Is(e, d.ErrNotFound) {
		return nil, e
	}
	var projectScope *CallProjectScope
	if w.ProjectCalls != nil {
		projectScope, e = w.ProjectCalls.PrepareCall(ctx, c, r.TargetWorkspaceID)
		if e != nil {
			return nil, e
		}
	}
	if r.ChildSessionID == c.SessionID || r.TargetWorkspaceID == c.WorkspaceID {
		return nil, d.ErrInvalid
	}
	// Preparation performs resource authorization using the current Control
	// runtime-context use case. A public/readable Workspace is not sufficient.
	initiator, root := c.UserID, c.WorkspaceID
	if parent.InitiatorUserID != "" {
		initiator, root = parent.InitiatorUserID, parent.RootCallerWorkspaceID
	}
	executionUser := c.UserID
	decision := client.InvocationDecision{}
	if w.Invocations != nil {
		decision, e = w.Invocations.ResolveInvocation(ctx, initiator, root, r.TargetWorkspaceID)
		if e != nil {
			return nil, e
		}
		if !decision.Allowed || decision.ExecutionUserID == "" || decision.TargetWorkspaceID != r.TargetWorkspaceID || decision.OrganizationID != c.OrganizationID {
			return nil, d.ErrForbidden
		}
		// A foreign delegate cannot borrow the originator's implicit ownership
		// to inspect another private Agent. Further delegation needs an explicit grant.
		if parent.InvocationGrantID != "" && parent.UserID != initiator && decision.GrantID == "owner" {
			return nil, d.ErrForbidden
		}
		executionUser = decision.ExecutionUserID
	}
	prepared, e := w.Sessions.Prepare(ctx, executionUser, r.TargetWorkspaceID, "Agent call", "")
	if e != nil {
		return nil, e
	}
	if prepared.WorkspaceID != r.TargetWorkspaceID {
		return nil, d.ErrForbidden
	}
	if w.Authority == nil {
		return nil, d.ErrForbidden
	}
	facts, e := w.Authority.ResolveAgentIdentity(ctx, prepared.AgentConfigID)
	if e != nil {
		return nil, e
	}
	if facts.OrganizationID != c.OrganizationID || facts.WorkspaceID != r.TargetWorkspaceID || facts.OwnerUserID != executionUser || !facts.OwnerAuthorized {
		return nil, d.ErrForbidden
	}
	if r.ChildSessionID != "" {
		prepared, e = w.Sessions.Authorize(ctx, r.ChildSessionID, executionUser)
		if e != nil {
			return nil, e
		}
		if prepared.WorkspaceID != r.TargetWorkspaceID || prepared.AgentConfigID != facts.ConfigurationID || prepared.Status != sessions.StatusActive || prepared.InitiatorUserID != initiator && prepared.InvocationGrantID != "" || prepared.RootCallerWorkspaceID != root && prepared.InvocationGrantID != "" || executionUser != c.UserID && prepared.InvocationGrantID == "" || prepared.InvocationGrantID != "" && (prepared.InvocationGrantID != decision.GrantID || prepared.InvocationGrantRevision != decision.GrantRevision) {
			return nil, d.ErrForbidden
		}
	}
	if r.ChildSessionID == "" && w.Invocations != nil {
		prepared.InitiatorUserID = initiator
		prepared.RootCallerWorkspaceID = root
		prepared.InvocationGrantID = decision.GrantID
		prepared.InvocationGrantRevision = decision.GrantRevision
	}
	now := time.Now().UTC()
	call := &d.Call{InitiatorUserID: initiator, RootCallerWorkspaceID: root, ExecutionUserID: executionUser, InvocationGrantID: decision.GrantID, InvocationGrantRevision: decision.GrantRevision, ID: uuid.NewString(), OwnerUserID: c.UserID, OrganizationID: c.OrganizationID, CallerWorkspaceID: c.WorkspaceID, ParentSessionID: c.SessionID, TargetWorkspaceID: r.TargetWorkspaceID, ChildSessionID: prepared.ID, RequestKey: r.RequestKey, RequestHash: r.Hash(), DeliveryPolicy: r.DeliveryPolicy, Phase: d.Reserved, Version: 1, ResultJSON: "{}", CreatedAt: now, UpdatedAt: now}
	if projectScope != nil {
		call.ProjectRunID = projectScope.RunID
		call.ProjectMemberID = projectScope.MemberID
		call.ProjectRosterVersion = projectScope.RosterVersion
	}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if w.Invocations != nil {
			if e := w.checkWorkspaceFences(tx, []string{c.WorkspaceID, r.TargetWorkspaceID, root}); e != nil {
				return e
			}
		}
		if e := w.Calls.LockAdmission(tx, c.SessionID); e != nil {
			return e
		}
		if v, e := w.Calls.FindByKey(tx, c.SessionID, r.RequestKey); e == nil {
			found, e := matching(v, c, r)
			if e == nil {
				call = found
			}
			return e
		} else if !errors.Is(e, d.ErrNotFound) {
			return e
		}
		limit := w.MaxCallsPerSession
		if limit <= 0 {
			limit = 50
		}
		count, e := w.Calls.CountForParent(tx, c.SessionID)
		if e != nil {
			return e
		}
		if count >= int64(limit) {
			return d.ErrBudget
		}
		depthLimit := w.MaxDepth
		if depthLimit <= 0 {
			depthLimit = 8
		}
		incoming, e := w.Calls.ActiveForChild(tx, c.SessionID)
		if e != nil && !errors.Is(e, d.ErrNotFound) {
			return e
		}
		if incoming != nil && c.TurnID != "" {
			linked, e := w.Calls.Executions(tx, incoming.ID)
			if e != nil {
				return e
			}
			belongs := false
			for _, execution := range linked {
				task, e := w.Tasks.Get(tx, execution.TaskID, c.UserID)
				if e != nil {
					return e
				}
				if task.TurnID == c.TurnID {
					belongs = true
					break
				}
			}
			if !belongs {
				incoming = nil
			} // An unrelated user Turn does not extend an old invocation.
		}

		if incoming != nil {
			if incoming.CancelRequested {
				return d.ErrConflict
			}
			call.ParentCallID = incoming.ID
			incoming.UpdatedAt = now
			incoming.Phase = d.WaitingDescendants
			if e = w.Calls.Save(tx, incoming, incoming.Version); e != nil {
				return e
			}
			children, e := w.Calls.Children(tx, incoming.ID)
			if e != nil {
				return e
			}
			if len(children) >= limit {
				return d.ErrBudget
			}
			for depth := 0; incoming != nil; depth++ {
				if depth >= depthLimit {
					return d.ErrBudget
				}
				if incoming.ParentSessionID == prepared.ID {
					return d.ErrInvalid
				}
				if incoming.ParentCallID == "" {
					break
				}
				incoming, e = w.Calls.Get(tx, incoming.ParentCallID)
				if e != nil {
					return e
				}
			}
		}
		if r.ChildSessionID == "" {
			if e := w.Registrations.CreateSession(tx, prepared); e != nil {
				return e
			}
		}
		input := fmt.Sprintf(`{"message":%q}`, r.Prompt)
		child, e := w.Tasks.Create(tx, taskservice.CreateCommand{Internal: true, Owner: executionUser, WorkspaceID: r.TargetWorkspaceID, SessionID: prepared.ID, Source: "agent_call", SourceResourceID: call.ID, IdempotencyKey: "initial", InputJSON: input})
		if e != nil {
			return e
		}
		call.InitialTaskID = child.ID
		if e = w.Calls.Create(tx, call); e != nil {
			return e
		}
		if r.DeliveryPolicy == "foreground_with_receipt" {
			store := w.Calls.(d.ForegroundRepository)
			if e = store.CreateForeground(tx, &d.ForegroundClaim{CallID: call.ID, ParentTurnID: c.TurnID, ReceiptID: uuid.NewString(), State: "waiting", Version: 1}); e != nil {
				return e
			}
		}
		if e = w.Calls.AddExecution(tx, &d.Execution{CallID: call.ID, TaskID: child.ID, Role: "initial", CauseKey: call.ID, Sequence: 1, CreatedAt: now}); e != nil {
			return e
		}
		if projectScope != nil {
			return w.ProjectCalls.LinkCall(tx, projectScope, call)
		}
		return nil
	})
	if errors.Is(e, d.ErrConflict) {
		if found, findErr := w.Calls.FindByKey(ctx, c.SessionID, r.RequestKey); findErr == nil {
			return matching(found, c, r)
		}
	}
	return call, e
}
func matching(v *d.Call, c Caller, r d.Request) (*d.Call, error) {
	if v.OwnerUserID != c.UserID || v.OrganizationID != c.OrganizationID || v.CallerWorkspaceID != c.WorkspaceID {
		return nil, d.ErrForbidden
	}
	if v.RequestHash != r.Hash() {
		return nil, d.ErrConflict
	}
	return v, nil
}
func (w *Workflow) Get(ctx context.Context, c Caller, id string) (*d.Call, error) {
	if _, e := w.authorize(ctx, c); e != nil {
		return nil, e
	}
	v, e := w.Calls.Get(ctx, id)
	if e != nil {
		return nil, e
	}
	if v.OwnerUserID != c.UserID || v.ParentSessionID != c.SessionID || v.OrganizationID != c.OrganizationID {
		return nil, d.ErrForbidden
	}
	return v, nil
}

// Cancel records intent before requesting execution cancellation. Neither a
// disconnected client nor an unacknowledged interrupt fabricates a terminal Call.
func (w *Workflow) Cancel(ctx context.Context, c Caller, id string) (*d.Call, error) {
	v, e := w.Get(ctx, c, id)
	if e != nil {
		return nil, e
	}
	if d.Terminal(v.Phase) || v.CancelRequested {
		return v, nil
	}
	e = w.requestCancellation(ctx, v)
	return v, e
}
func (w *Workflow) requestCancellation(ctx context.Context, v *d.Call) error {
	if d.Terminal(v.Phase) || v.CancelRequested {
		return nil
	}
	return w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.Calls.LockAdmission(tx, v.ChildSessionID); e != nil {
			return e
		}
		current, e := w.Calls.Get(tx, v.ID)
		if e != nil {
			return e
		}
		if d.Terminal(current.Phase) || current.CancelRequested {
			*v = *current
			return nil
		}
		current.CancelRequested = true
		current.ErrorCode = "cancel_requested"
		current.UpdatedAt = time.Now().UTC()
		if e = w.Calls.Save(tx, current, current.Version); e != nil {
			return e
		}
		*v = *current
		return nil
	})
}

type workspaceFenceStore interface {
	WorkspaceFenced(context.Context, string) (bool, error)
	FenceWorkspace(context.Context, string) error
}

func (w *Workflow) checkWorkspaceFences(ctx context.Context, ids []string) error {
	store, ok := w.Calls.(workspaceFenceStore)
	if !ok {
		return d.ErrInvalid
	}
	sort.Strings(ids)
	previous := ""
	for _, id := range ids {
		if id == previous {
			continue
		}
		previous = id
		if e := w.Calls.LockAdmission(ctx, "workspace:"+id); e != nil {
			return e
		}
		blocked, e := store.WorkspaceFenced(ctx, id)
		if e != nil {
			return e
		}
		if blocked {
			return d.ErrForbidden
		}
	}
	return nil
}
