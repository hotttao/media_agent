package afs_sharing

import (
	"context"
	"errors"
	d "media_agent/media_control/biz/domain/afs_binding"
	ws "media_agent/media_control/biz/domain/workspace"
	"sort"
)

type cleanupWorkspaceReader interface {
	GetForCleanup(context.Context, string) (*ws.ConfiguredWorkspace, error)
}

func (w *Workflow) cleanupWorkspace(ctx context.Context, id string) (*ws.ConfiguredWorkspace, error) {
	if reader, ok := w.Workspaces.(cleanupWorkspaceReader); ok {
		return reader.GetForCleanup(ctx, id)
	}
	if reader, ok := w.Workspaces.(interface {
		Get(context.Context, string) (*ws.ConfiguredWorkspace, error)
	}); ok {
		return reader.Get(ctx, id)
	}
	return nil, d.ErrForbidden
}

// CleanupWorkspace is an internal workflow port, never a user-supplied owner bypass.
// Preserve physical bytes and tombstone references until actual unmounts settle.
func (w *Workflow) CleanupWorkspace(ctx context.Context, id string) (bool, error) {
	target, e := w.cleanupWorkspace(ctx, id)
	if e != nil {
		return false, e
	}
	if target.DesiredState != "deleting" && target.DesiredState != "access_suspended" {
		return false, d.ErrForbidden
	}
	bindings, e := w.Bindings.ListOwned(ctx, target.OwnerUserID, id)
	if e != nil {
		return false, e
	}
	complete := true
	for _, b := range bindings {
		v, e := w.Store.GetDirectory(ctx, b.ID)
		if errors.Is(e, d.ErrNotFound) {
			continue
		}
		if e != nil {
			return false, e
		}
		if v.State != "revoking" && v.State != "revoked" {
			if _, e = w.Revoke(ctx, target.OwnerUserID, v.BindingID, v.Version); e != nil {
				return false, e
			}
		}
		if v.State != "revoked" {
			complete = false
		}
	}
	mounts, e := w.Store.WorkspaceMounts(ctx, id)
	if e != nil {
		return false, e
	}
	for _, m := range mounts {
		if m.State == "active" {
			if _, e = w.Unmount(ctx, target.OwnerUserID, m.ID, m.Revision); e != nil {
				return false, e
			}
			complete = false
			continue
		}
		if w.ObservedMountState(ctx, &m) != "unmounted" {
			complete = false
		}
	}
	return complete, nil
}
func (w *Workflow) activeWorkspace(ctx context.Context, owner, id string) error {
	v, _, e := w.workspace(ctx, owner, id)
	if e != nil {
		return e
	}
	if v.DesiredState != "running" {
		return d.ErrForbidden
	}
	if w.Teams != nil {
		facts, e := w.Teams.Authorize(ctx, owner, v.TeamID, "manage")
		if e != nil {
			return e
		}
		if !facts.Allowed || facts.OrganizationID != v.OrganizationID {
			return d.ErrForbidden
		}
	}
	return nil
}

func (w *Workflow) lockActiveWorkspaces(ctx context.Context, ids ...string) error {
	locker, ok := w.Workspaces.(interface {
		LockActiveWorkspace(context.Context, string) error
	})
	if !ok {
		return nil
	}
	sort.Strings(ids)
	last := ""
	for _, id := range ids {
		if id == last {
			continue
		}
		last = id
		if e := locker.LockActiveWorkspace(ctx, id); e != nil {
			return e
		}
	}
	return nil
}

// Disabling provider configuration cannot silently skip existing native resources.
type DisabledLifecycle struct {
	Store interface {
		HasWorkspaceResources(context.Context, string) (bool, error)
	}
}

func (w DisabledLifecycle) CleanupWorkspace(ctx context.Context, id string) (bool, error) {
	exists, e := w.Store.HasWorkspaceResources(ctx, id)
	if e != nil {
		return false, e
	}
	if exists {
		return false, d.ErrProviderUnavailable
	}
	return true, nil
}
