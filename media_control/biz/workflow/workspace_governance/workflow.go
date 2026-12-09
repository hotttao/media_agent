package workspace_governance

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"log/slog"
	runtime "media_agent/media_control/biz/domain/runtime_environment"
	d "media_agent/media_control/biz/domain/workspace"
	"time"
)

type TxRunner interface {
	RunInTx(context.Context, func(context.Context) error) error
}
type WorkspaceAccess interface {
	CheckAccess(context.Context, string, string, string) (bool, error)
}
type AFS interface {
	CleanupWorkspace(context.Context, string) (bool, error)
}
type Calls interface {
	QuiesceWorkspace(context.Context, string) (bool, error)
}
type Workloads interface {
	Workload(context.Context, string) (*runtime.WorkloadTarget, error)
}
type Workflow struct {
	Workloads Workloads
	Store     d.GovernanceRepository
	Teams     d.TeamAccess
	Access    WorkspaceAccess
	Tx        TxRunner
	AFS       AFS
	Calls     Calls
}

func (w *Workflow) ownerAllowed(ctx context.Context, v *d.ConfiguredWorkspace) (bool, error) {
	facts, e := w.Teams.Authorize(ctx, v.OwnerUserID, v.TeamID, "view")
	return e == nil && facts.Allowed && facts.OrganizationID == v.OrganizationID && facts.TeamID == v.TeamID, e
}
func (w *Workflow) Decide(ctx context.Context, initiator, root, target string) (d.InvocationDecision, error) {
	deny := d.InvocationDecision{TargetWorkspaceID: target}
	source, e := w.Store.GetGoverned(ctx, root)
	if errors.Is(e, d.ErrNotFound) {
		return deny, nil
	}
	if e != nil {
		return deny, e
	}
	v, e := w.Store.GetGoverned(ctx, target)
	if errors.Is(e, d.ErrNotFound) {
		return deny, nil
	}
	if e != nil {
		return deny, e
	}
	if initiator == "" || source.OwnerUserID != initiator || source.DesiredState != "running" || v.DesiredState != "running" || v.OrganizationID == "" || source.OrganizationID != v.OrganizationID {
		return deny, nil
	}
	for _, candidate := range []*d.ConfiguredWorkspace{source, v} {
		ok, e := w.ownerAllowed(ctx, candidate)
		if e != nil {
			return deny, e
		}
		if !ok {
			return deny, nil
		}
	}
	result := d.InvocationDecision{Allowed: true, TargetWorkspaceID: target, ExecutionUserID: v.OwnerUserID, OrganizationID: v.OrganizationID, GrantID: "owner", GrantRevision: 1}
	if initiator == v.OwnerUserID {
		return result, nil
	}
	grants, e := w.Store.InvocationGrants(ctx, target)
	if e != nil {
		return deny, e
	}
	for _, g := range grants {
		if g.Matches(initiator, root, v.OrganizationID) {
			result.GrantID = g.ID
			result.GrantRevision = g.Revision
			return result, nil
		}
	}
	return deny, nil
}

type GrantCommand struct {
	UserID, WorkspaceID, SubjectType, SubjectID string
	ExpectedRevision                            int64
	Revoke                                      bool
}

func (w *Workflow) Grant(ctx context.Context, c GrantCommand) (*d.InvocationGrant, error) {
	ok, e := w.Access.CheckAccess(ctx, c.WorkspaceID, c.UserID, "manage")
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, d.ErrInvocationDenied
	}
	v, e := w.Store.GetGoverned(ctx, c.WorkspaceID)
	if e != nil {
		return nil, e
	}
	if v.DesiredState != "running" {
		return nil, d.ErrConflict
	}
	if c.SubjectType == "organization" && c.SubjectID != v.OrganizationID {
		return nil, d.ErrInvocationDenied
	}
	if c.SubjectType == "workspace" {
		subject, e := w.Store.GetGoverned(ctx, c.SubjectID)
		if e != nil {
			return nil, e
		}
		if subject.OrganizationID != v.OrganizationID || subject.DesiredState != "running" {
			return nil, d.ErrInvocationDenied
		}
	}
	now := time.Now().UTC()
	g := &d.InvocationGrant{ID: uuid.NewString(), WorkspaceID: c.WorkspaceID, SubjectType: c.SubjectType, SubjectID: c.SubjectID, State: "active", Revision: 1, CreatedAt: now, UpdatedAt: now}
	grants, e := w.Store.InvocationGrants(ctx, c.WorkspaceID)
	if e != nil {
		return nil, e
	}
	for _, old := range grants {
		if old.SubjectType == c.SubjectType && old.SubjectID == c.SubjectID {
			*g = old
			g.UpdatedAt = now
		}
	}
	g.State = "active"
	if c.Revoke {
		g.State = "revoked"
	}
	if e = g.Validate(); e != nil {
		return nil, e
	}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error { return w.Store.PutInvocationGrant(tx, g, c.ExpectedRevision) })
	return g, e
}
func (w *Workflow) ListGrants(ctx context.Context, user, id string) ([]d.InvocationGrant, error) {
	ok, e := w.Access.CheckAccess(ctx, id, user, "manage")
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, d.ErrInvocationDenied
	}
	return w.Store.InvocationGrants(ctx, id)
}
func (w *Workflow) Delete(ctx context.Context, user, id string, expected int64) (*d.ConfiguredWorkspace, error) {
	v, e := w.Store.GetGoverned(ctx, id)
	if e != nil {
		return nil, e
	}
	// A tombstone may be inspected/retried by its owner; live deletion requires manage.
	if v.DesiredState == "deleted" || v.DesiredState == "deleting" || v.DesiredState == "retiring" {
		if v.OwnerUserID != user {
			return nil, d.ErrInvocationDenied
		}
		return v, nil
	}
	ok, e := w.Access.CheckAccess(ctx, id, user, "manage")
	if e != nil {
		return nil, e
	}
	if v.DesiredState == "access_suspended" {
		facts, err := w.Teams.Authorize(ctx, user, v.TeamID, "manage")
		if err != nil {
			return nil, err
		}
		ok = facts.Allowed && facts.OrganizationID == v.OrganizationID
	}
	if !ok {
		return nil, d.ErrInvocationDenied
	}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error { return w.Store.SetLifecycle(tx, id, "deleting", expected, "") })
	if e != nil {
		return nil, e
	}
	return w.Store.GetGoverned(ctx, id)
}
func (w *Workflow) Reconcile(ctx context.Context) error {
	after := ""
	var combined error
	for {
		rows, e := w.Store.ListGoverned(ctx, after, 100)
		if e != nil {
			return errors.Join(combined, e)
		}
		if len(rows) == 0 {
			return combined
		}
		for _, v := range rows {
			after = v.Workspace.ID
			operation, cancel := context.WithTimeout(ctx, 30*time.Second)
			e = w.reconcileWorkspace(operation, &v)
			cancel()
			if e != nil && !errors.Is(e, d.ErrConflict) {
				slog.WarnContext(ctx, "workspace lifecycle cleanup deferred", "workspace_id", v.Workspace.ID)
				combined = errors.Join(combined, e)
			}
		}
	}
}
func (w *Workflow) reconcileWorkspace(ctx context.Context, v *d.ConfiguredWorkspace) error {
	if v.DesiredState == "retiring" {
		return w.retireWorkspace(ctx, v)
	}
	if v.DesiredState != "deleting" && v.DesiredState != "access_suspended" {
		ok, e := w.ownerAllowed(ctx, v)
		if e != nil {
			return e
		}
		if ok {
			return nil
		}
		if e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
			return w.Store.SetLifecycle(tx, v.Workspace.ID, "access_suspended", v.Workspace.Version, "owner_access_revoked")
		}); e != nil {
			return e
		}
		v.DesiredState = "access_suspended"
		v.Workspace.Version++
	}
	if w.Calls == nil {
		return errors.New("workspace call cleanup unavailable")
	}
	callsDone, callsErr := w.Calls.QuiesceWorkspace(ctx, v.Workspace.ID)
	afsDone := true
	var afsErr error
	if w.AFS != nil {
		afsDone, afsErr = w.AFS.CleanupWorkspace(ctx, v.Workspace.ID)
	}
	if e := errors.Join(callsErr, afsErr); e != nil {
		return e
	}
	if !callsDone || !afsDone {
		return nil
	}

	if v.DesiredState == "deleting" {
		if e := w.Tx.RunInTx(ctx, func(tx context.Context) error {
			return w.Store.SetLifecycle(tx, v.Workspace.ID, "retiring", v.Workspace.Version, "")
		}); e != nil {
			return e
		}
		v.DesiredState = "retiring"
		v.Workspace.Version++
		return w.retireWorkspace(ctx, v)
	}
	return nil
}
func (w *Workflow) retireWorkspace(ctx context.Context, v *d.ConfiguredWorkspace) error {
	if w.Workloads != nil {
		target, e := w.Workloads.Workload(ctx, v.Workspace.ID)
		if e != nil && !errors.Is(e, runtime.ErrNotFound) {
			return e
		}
		if e == nil {
			retire, ok := w.Calls.(interface {
				RetireWorkspace(context.Context, string, string) (bool, error)
			})
			if !ok {
				return errors.New("runtime retirement unavailable")
			}
			done, e := retire.RetireWorkspace(ctx, v.Workspace.ID, string(target.Spec))
			if e != nil {
				return e
			}
			if !done {
				return nil
			}
		}
	}
	return w.Tx.RunInTx(ctx, func(tx context.Context) error {
		return w.Store.SetLifecycle(tx, v.Workspace.ID, "deleted", v.Workspace.Version, "")
	})
}

func (w *Workflow) Run(ctx context.Context) {
	timer := time.NewTicker(5 * time.Second)
	defer timer.Stop()
	for {
		if e := w.Reconcile(ctx); e != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "workspace lifecycle reconciliation deferred")
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}
func (w *Workflow) Lifecycle(ctx context.Context, user, id string) (*d.ConfiguredWorkspace, error) {
	v, e := w.Store.GetGoverned(ctx, id)
	if e != nil {
		return nil, e
	}
	if v.OwnerUserID == user {
		return v, nil
	}
	ok, e := w.Access.CheckAccess(ctx, id, user, "manage")
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, d.ErrInvocationDenied
	}
	return v, nil
}
func (w *Workflow) Authority(ctx context.Context, id string) (*d.ConfiguredWorkspace, bool, error) {
	v, e := w.Store.GetGoverned(ctx, id)
	if e != nil {
		return nil, false, e
	}
	if v.DesiredState != "running" {
		return v, false, nil
	}
	active, e := w.ownerAllowed(ctx, v)
	return v, active, e
}
