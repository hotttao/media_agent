package afs_sharing

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	d "media_agent/media_control/biz/domain/afs_binding"
	env "media_agent/media_control/biz/domain/runtime_environment"
	ws "media_agent/media_control/biz/domain/workspace"
)

type TxRunner interface {
	RunInTx(context.Context, func(context.Context) error) error
}
type WorkspaceReader interface {
	GetOwned(context.Context, string, string) (*ws.ConfiguredWorkspace, error)
}
type PlacementReader interface {
	FindPlacement(context.Context, string) (*env.Placement, error)
}
type TeamAccess interface {
	Authorize(context.Context, string, string, string) (ws.TeamAuthorization, error)
}
type Provider interface {
	CreateDirectory(context.Context) (d.ProviderDirectory, error)
	ValidateDirectory(context.Context, string, string) (d.ProviderDirectory, error)
	RevokeSessions(context.Context, string, string) error
}
type Cipher interface {
	Encrypt(string) ([]byte, error)
	Decrypt([]byte) (string, error)
}
type ProjectAccess interface {
	AuthorizeProject(context.Context, string, string, string, string) (bool, string, error)
	ProjectsForWorkspace(context.Context, string, string) ([]string, error)
}
type Workflow struct {
	Projects   ProjectAccess
	Runtime    Runtime
	Store      d.SharingRepository
	Bindings   d.Repository
	Workspaces WorkspaceReader
	Placements PlacementReader
	Teams      TeamAccess
	Providers  map[string]Provider
	Secrets    Cipher
	KeyVersion string
	Tx         TxRunner
}
type ShareCommand struct{ Owner, WorkspaceID, Name, RequestKey, ProjectID string }

func (w *Workflow) workspace(ctx context.Context, owner, id string) (*ws.ConfiguredWorkspace, *env.Placement, error) {
	v, e := w.Workspaces.GetOwned(ctx, id, owner)
	if e != nil {
		return nil, nil, e
	}
	if v.OrganizationID == "" {
		return nil, nil, d.ErrForbidden
	}
	p, e := w.Placements.FindPlacement(ctx, id)
	if e != nil {
		return nil, nil, e
	}
	if p.EnvironmentID == "" || w.Providers[p.EnvironmentID] == nil {
		return nil, nil, d.ErrForbidden
	}
	return v, p, nil
}
func (w *Workflow) Share(ctx context.Context, c ShareCommand) (*d.SharedDirectory, error) {
	if e := w.activeWorkspace(ctx, c.Owner, c.WorkspaceID); e != nil {
		return nil, e
	}
	name, e := d.ValidateMountName(c.Name)
	if e != nil {
		return nil, e
	}
	if c.RequestKey == "" || len(c.RequestKey) > 200 {
		return nil, d.ErrInvalid
	}
	owner, placement, e := w.workspace(ctx, c.Owner, c.WorkspaceID)
	if e != nil {
		return nil, e
	}
	if c.ProjectID != "" {
		if e := w.Tx.RunInTx(ctx, func(tx context.Context) error {
			fence, ok := w.Projects.(interface {
				LockProjectShare(context.Context, string, string, string) error
			})
			if !ok {
				return d.ErrForbidden
			}
			return fence.LockProjectShare(tx, c.ProjectID, c.WorkspaceID, c.Owner)
		}); e != nil {
			return nil, e
		}
	}
	if found, e := w.Store.FindDirectory(ctx, c.WorkspaceID, name); e == nil {
		if found.ManagedProjectID != c.ProjectID || found.OrganizationID != owner.OrganizationID || found.EnvironmentID != placement.EnvironmentID || found.State == "revoked" || found.State == "revoking" {
			return nil, d.ErrConflict
		}
		return found, nil
	} else if !errors.Is(e, d.ErrNotFound) {
		return nil, e
	}
	generation := ""
	if previous, e := w.Store.LastDirectory(ctx, c.WorkspaceID, name); e == nil {
		generation = previous.BindingID
	} else if !errors.Is(e, d.ErrNotFound) {
		return nil, e
	}
	now := time.Now().UTC()
	id := uuid.NewString()
	v := &d.SharedDirectory{ManagedProjectID: c.ProjectID, BindingID: id, OwnerWorkspaceID: c.WorkspaceID, OrganizationID: owner.OrganizationID, EnvironmentID: placement.EnvironmentID, Name: name, Permission: string(d.ReadWrite), OperationID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(c.WorkspaceID+":"+c.RequestKey+":"+generation)).String(), State: "pending", Version: 1, CreatedAt: now, UpdatedAt: now}
	grant := &d.DirectoryGrant{ID: uuid.NewString(), BindingID: id, SubjectType: "workspace", SubjectID: c.WorkspaceID, Access: d.ReadWrite, Status: "active", Revision: 1, CreatedAt: now, UpdatedAt: now}
	mount := &d.WorkspaceMount{ID: uuid.NewString(), BindingID: id, WorkspaceID: c.WorkspaceID, Name: name, GrantID: grant.ID, Access: d.ReadWrite, State: "active", Revision: 1, CreatedAt: now, UpdatedAt: now}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.lockActiveWorkspaces(tx, c.WorkspaceID); e != nil {
			return e
		}
		if c.ProjectID != "" {
			fence, ok := w.Projects.(interface {
				LockProjectShare(context.Context, string, string, string) error
			})
			if !ok {
				return d.ErrForbidden
			}
			if e := fence.LockProjectShare(tx, c.ProjectID, c.WorkspaceID, c.Owner); e != nil {
				return e
			}
		}
		if e := w.Bindings.Create(tx, &d.Binding{ID: id, WorkspaceID: c.WorkspaceID, ExternalRef: "afs-managed:" + v.OperationID, DesiredState: "active", ObservedState: "unknown", Version: 1, CreatedAt: now, UpdatedAt: now}); e != nil {
			return e
		}
		if e := w.Store.CreateDirectory(tx, v); e != nil {
			return e
		}
		if e := w.Store.PutGrant(tx, grant, 0); e != nil {
			return e
		}
		return w.putMount(tx, mount, 0)
	})
	if errors.Is(e, d.ErrConflict) {
		if found, findErr := w.Store.FindDirectory(ctx, c.WorkspaceID, name); findErr == nil {
			return found, nil
		}
	}
	return v, e
}
func (w *Workflow) ownedDirectory(ctx context.Context, owner, id string) (*d.SharedDirectory, error) {
	v, e := w.Store.GetDirectory(ctx, id)
	if e != nil {
		return nil, e
	}
	ownerWorkspace, _, e := w.workspace(ctx, owner, v.OwnerWorkspaceID)
	if e != nil {
		return nil, e
	}
	if ownerWorkspace.OrganizationID != v.OrganizationID {
		return nil, d.ErrForbidden
	}
	return v, nil
}

type GrantCommand struct {
	Owner, BindingID, SubjectType, SubjectID, Access string
	ExpectedRevision                                 int64
	Revoke                                           bool
}

func (w *Workflow) Grant(ctx context.Context, c GrantCommand) (*d.DirectoryGrant, error) {
	dir, err := w.Store.GetDirectory(ctx, c.BindingID)
	if err != nil {
		return nil, err
	}
	if e := w.activeWorkspace(ctx, c.Owner, dir.OwnerWorkspaceID); e != nil {
		return nil, e
	}
	v, e := w.ownedDirectory(ctx, c.Owner, c.BindingID)
	if e != nil {
		return nil, e
	}
	if v.State == "revoked" || v.State == "revoking" {
		return nil, d.ErrConflict
	}
	access, e := d.ParseAccess(c.Access)
	if e != nil {
		return nil, e
	}
	if !d.Allows(d.Access(v.Permission), access) {
		return nil, d.ErrForbidden
	}
	if e = d.ValidateGrantSubject(c.SubjectType, c.SubjectID); e != nil {
		return nil, e
	}
	switch c.SubjectType {
	case "workspace":
		target, placement, e := w.workspace(ctx, c.Owner, c.SubjectID)
		if e != nil {
			return nil, e
		}
		if target.OrganizationID != v.OrganizationID || placement.EnvironmentID != v.EnvironmentID {
			return nil, d.ErrForbidden
		}
	case "team":
		if w.Teams == nil {
			return nil, d.ErrForbidden
		}
		facts, e := w.Teams.Authorize(ctx, c.Owner, c.SubjectID, "view")
		if e != nil {
			return nil, e
		}
		if !facts.Allowed || facts.OrganizationID != v.OrganizationID {
			return nil, d.ErrForbidden
		}
	case "user":
		// Direct cross-user sharing requires explicit receiving consent. Until a
		// receiver chooses a mount, this grant never installs anything remotely.
		if c.SubjectID != c.Owner {
			return nil, d.ErrForbidden
		}
	case "project":
		if w.Projects == nil {
			return nil, d.ErrForbidden
		}
		allowed, org, e := w.Projects.AuthorizeProject(ctx, c.Owner, c.SubjectID, "", "grant")
		if e != nil {
			return nil, e
		}
		if !allowed && !c.Revoke || org != v.OrganizationID {
			return nil, d.ErrForbidden
		}
	}
	grants, e := w.Store.Grants(ctx, v.BindingID)
	if e != nil {
		return nil, e
	}
	now := time.Now().UTC()
	g := &d.DirectoryGrant{ID: uuid.NewString(), BindingID: v.BindingID, SubjectType: c.SubjectType, SubjectID: c.SubjectID, Access: access, Status: "active", Revision: 1, CreatedAt: now, UpdatedAt: now}
	found := false
	for _, old := range grants {
		if old.SubjectType == c.SubjectType && old.SubjectID == c.SubjectID {
			found = true
			*g = old
			g.Access = access
			g.UpdatedAt = now
			break
		}
	}
	if found && g.Revision != c.ExpectedRevision || !found && c.ExpectedRevision != 0 {
		return nil, d.ErrConflict
	}
	g.Status = "active"
	if c.Revoke {
		g.Status = "revoked"
	}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.lockActiveWorkspaces(tx, v.OwnerWorkspaceID); e != nil {
			return e
		}
		v.UpdatedAt = now
		if e := w.Store.LockDirectory(tx, v.BindingID); e != nil {
			return e
		}
		if e := w.Store.SaveDirectory(tx, v, v.Version); e != nil {
			return e
		}
		if e := w.Store.PutGrant(tx, g, c.ExpectedRevision); e != nil {
			return e
		}
		mounts, e := w.Store.Mounts(tx, v.BindingID)
		if e != nil {
			return e
		}
		for _, m := range mounts {
			if m.GrantID == g.ID && m.State == "active" && (c.Revoke || !d.Allows(access, m.Access)) {
				if c.Revoke {
					m.State = "revoked"
				} else {
					m.Access = access
				}
				m.UpdatedAt = now
				if e = w.putMount(tx, &m, m.Revision); e != nil {
					return e
				}
			}
		}
		return nil
	})
	return g, e
}
func (w *Workflow) Revoke(ctx context.Context, owner, id string, expected int64) (*d.SharedDirectory, error) {
	v, e := w.ownedDirectory(ctx, owner, id)
	if e != nil {
		return nil, e
	}
	if v.State == "revoked" {
		return v, nil
	}
	if v.Version != expected {
		return nil, d.ErrConflict
	}
	now := time.Now().UTC()
	if v.ProviderDirectoryID == "" {
		if v.State == "pending" {
			v.ErrorCode = "not_created"
		} else {
			v.ErrorCode = "creation_outcome_unknown"
		}
	}
	v.State = "revoking"
	v.UpdatedAt = now
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.Store.SaveDirectory(tx, v, expected); e != nil {
			return e
		}
		grants, e := w.Store.Grants(tx, id)
		if e != nil {
			return e
		}
		for _, g := range grants {
			if g.Status == "active" {
				g.Status = "revoked"
				g.UpdatedAt = now
				if e = w.Store.PutGrant(tx, &g, g.Revision); e != nil {
					return e
				}
			}
		}
		mounts, e := w.Store.Mounts(tx, id)
		if e != nil {
			return e
		}
		for _, m := range mounts {
			if m.State == "active" {
				m.State = "revoked"
				m.UpdatedAt = now
				if e = w.putMount(tx, &m, m.Revision); e != nil {
					return e
				}
			}
		}
		return nil
	})
	return v, e
}

type MountCommand struct {
	Owner, BindingID, WorkspaceID, Name, Access, ProjectID string
	ExpectedRevision                                       int64
}

func (w *Workflow) Mount(ctx context.Context, c MountCommand) (*d.WorkspaceMount, error) {
	if e := w.activeWorkspace(ctx, c.Owner, c.WorkspaceID); e != nil {
		return nil, e
	}
	name, e := d.ValidateMountName(c.Name)
	if e != nil {
		return nil, e
	}
	access, e := d.ParseAccess(c.Access)
	if e != nil {
		return nil, e
	}
	target, placement, e := w.workspace(ctx, c.Owner, c.WorkspaceID)
	if e != nil {
		return nil, e
	}
	directory, e := w.Store.GetDirectory(ctx, c.BindingID)
	if e != nil {
		return nil, e
	}
	if directory.OrganizationID != target.OrganizationID || directory.EnvironmentID != placement.EnvironmentID {
		return nil, d.ErrForbidden
	}
	if directory.State == "revoking" || directory.State == "revoked" {
		return nil, d.ErrConflict
	}
	ceiling, e := d.ParseAccess(directory.Permission)
	if e != nil || !d.Allows(ceiling, access) {
		return nil, d.ErrForbidden
	}
	grants, e := w.Store.Grants(ctx, directory.BindingID)
	if e != nil {
		return nil, e
	}
	selected := ""
	for _, g := range grants {
		if g.Status != "active" || !d.Allows(g.Access, access) {
			continue
		}
		allowed := false
		switch g.SubjectType {
		case "workspace":
			allowed = g.SubjectID == c.WorkspaceID
		case "user":
			allowed = g.SubjectID == c.Owner
		case "project":
			if w.Projects != nil {
				ok, org, e := w.Projects.AuthorizeProject(ctx, c.Owner, g.SubjectID, c.WorkspaceID, "mount")
				if e != nil {
					return nil, e
				}
				allowed = ok && org == directory.OrganizationID
			}
		case "team":
			if w.Teams != nil {
				facts, e := w.Teams.Authorize(ctx, c.Owner, g.SubjectID, "view")
				if e != nil {
					return nil, e
				}
				allowed = facts.Allowed && facts.OrganizationID == directory.OrganizationID
			}
		}
		if allowed {
			selected = g.ID
			break
		}
	}
	if selected == "" {
		return nil, d.ErrForbidden
	}
	now := time.Now().UTC()
	v := &d.WorkspaceMount{ID: uuid.NewString(), BindingID: c.BindingID, WorkspaceID: c.WorkspaceID, Name: name, GrantID: selected, Access: access, State: "active", Revision: 1, CreatedAt: now, UpdatedAt: now}
	existing, e := w.Store.WorkspaceMounts(ctx, c.WorkspaceID)
	if e != nil {
		return nil, e
	}
	found := false
	for _, old := range existing {
		if old.Name == name && old.State != "released" {
			if old.BindingID != c.BindingID {
				return nil, d.ErrConflict
			}
			found = true
			*v = old
			v.GrantID = selected
			v.Access = access
			v.State = "active"
			v.UpdatedAt = now
			break
		}
	}
	if found && v.Revision != c.ExpectedRevision || !found && c.ExpectedRevision != 0 {
		return nil, d.ErrConflict
	}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.lockActiveWorkspaces(tx, c.WorkspaceID, directory.OwnerWorkspaceID); e != nil {
			return e
		}
		// The directory row lock and version fence a grant change/revocation racing admission.
		if e := w.Store.LockDirectory(tx, c.BindingID); e != nil {
			return e
		}
		current, e := w.Store.GetDirectory(tx, c.BindingID)
		if e != nil {
			return e
		}
		if current.Version != directory.Version || current.State == "revoking" || current.State == "revoked" {
			return d.ErrConflict
		}
		if c.ProjectID != "" {
			fence, ok := w.Projects.(interface {
				LockProjectMount(context.Context, string, string, string) error
			})
			if !ok {
				return d.ErrForbidden
			}
			if e := fence.LockProjectMount(tx, c.ProjectID, c.BindingID, c.WorkspaceID); e != nil {
				return e
			}
		}
		return w.putMount(tx, v, c.ExpectedRevision)
	})
	return v, e
}
func (w *Workflow) Unmount(ctx context.Context, owner, id string, expected int64) (*d.WorkspaceMount, error) {
	v, e := w.Store.GetMount(ctx, id)
	if e != nil {
		return nil, e
	}
	if _, _, e = w.workspace(ctx, owner, v.WorkspaceID); e != nil {
		return nil, e
	}
	if v.State == "released" || v.State == "revoked" {
		return v, nil
	}
	if v.Revision != expected {
		return nil, d.ErrConflict
	}
	v.State = "revoked"
	v.UpdatedAt = time.Now().UTC()
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error { return w.putMount(tx, v, expected) })
	return v, e
}
