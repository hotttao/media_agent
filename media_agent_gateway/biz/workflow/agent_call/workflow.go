package agent_call

import (
	"context"
	"errors"
	"fmt"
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
type Caller struct{ UserID, OrganizationID, WorkspaceID, SessionID, TurnID string }
type Workflow struct {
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
	return parent, nil
}
func (w *Workflow) Create(ctx context.Context, c Caller, r d.Request) (*d.Call, error) {
	r, e := r.Validate()
	if e != nil {
		return nil, e
	}
	if _, e = w.authorize(ctx, c); e != nil {
		return nil, e
	}
	if v, e := w.Calls.FindByKey(ctx, c.SessionID, r.RequestKey); e == nil {
		return matching(v, c, r)
	} else if !errors.Is(e, d.ErrNotFound) {
		return nil, e
	}
	if r.ChildSessionID == c.SessionID {
		return nil, d.ErrInvalid
	}
	// Preparation performs resource authorization using the current Control
	// runtime-context use case. A public/readable Workspace is not sufficient.
	prepared, e := w.Sessions.Prepare(ctx, c.UserID, r.TargetWorkspaceID, "Agent call", "")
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
	if facts.OrganizationID != c.OrganizationID || facts.WorkspaceID != r.TargetWorkspaceID || facts.OwnerUserID != c.UserID || !facts.OwnerAuthorized {
		return nil, d.ErrForbidden
	}
	if r.ChildSessionID != "" {
		prepared, e = w.Sessions.Authorize(ctx, r.ChildSessionID, c.UserID)
		if e != nil {
			return nil, e
		}
		if prepared.WorkspaceID != r.TargetWorkspaceID || prepared.AgentConfigID != facts.ConfigurationID || prepared.Status != sessions.StatusActive {
			return nil, d.ErrForbidden
		}
	}
	now := time.Now().UTC()
	call := &d.Call{ID: uuid.NewString(), OwnerUserID: c.UserID, OrganizationID: c.OrganizationID, CallerWorkspaceID: c.WorkspaceID, ParentSessionID: c.SessionID, TargetWorkspaceID: r.TargetWorkspaceID, ChildSessionID: prepared.ID, RequestKey: r.RequestKey, RequestHash: r.Hash(), DeliveryPolicy: r.DeliveryPolicy, Phase: d.Reserved, Version: 1, ResultJSON: "{}", CreatedAt: now, UpdatedAt: now}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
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
		child, e := w.Tasks.Create(tx, taskservice.CreateCommand{Internal: true, Owner: c.UserID, WorkspaceID: r.TargetWorkspaceID, SessionID: prepared.ID, Source: "agent_call", SourceResourceID: call.ID, IdempotencyKey: "initial", InputJSON: input})
		if e != nil {
			return e
		}
		call.InitialTaskID = child.ID
		if e = w.Calls.Create(tx, call); e != nil {
			return e
		}
		return w.Calls.AddExecution(tx, &d.Execution{CallID: call.ID, TaskID: child.ID, Role: "initial", CauseKey: call.ID, Sequence: 1, CreatedAt: now})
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
