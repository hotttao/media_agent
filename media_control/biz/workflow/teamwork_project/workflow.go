package teamwork_project

import (
	"context"
	"errors"
	"github.com/google/uuid"
	d "media_agent/media_control/biz/domain/teamwork"
	ws "media_agent/media_control/biz/domain/workspace"
	"strings"
	"time"
)

type TxRunner interface {
	RunInTx(context.Context, func(context.Context) error) error
}
type Workspaces interface {
	GetGoverned(context.Context, string) (*ws.ConfiguredWorkspace, error)
	LockGovernedWorkspace(context.Context, string) (*ws.ConfiguredWorkspace, error)
}
type Workflow struct {
	Store      d.ProjectRepository
	Workspaces Workspaces
	Teams      ws.TeamAccess
	Tx         TxRunner
}
type CreateCommand struct {
	Actor, CoordinatorWorkspaceID, Name, Description, RequestKey string
	SharedDirectory                                              bool
}
type MemberCommand struct {
	Actor, ProjectID, WorkspaceID string
	ExpectedVersion               int64
	MountConsent                  string
	Confirm, Remove               bool
}

func live(state string) bool { return state == "running" || state == "stopped" }
func (w *Workflow) team(ctx context.Context, user, team, org, permission string) (bool, error) {
	f, e := w.Teams.Authorize(ctx, user, team, permission)
	return e == nil && f.Allowed && f.OrganizationID == org && f.TeamID == team, e
}
func (w *Workflow) receiver(ctx context.Context, actor, id string) (*ws.ConfiguredWorkspace, bool, error) {
	v, e := w.Workspaces.GetGoverned(ctx, id)
	if e != nil {
		return nil, false, e
	}
	if !live(v.DesiredState) || v.OwnerUserID != actor {
		return v, false, nil
	}
	ok, e := w.team(ctx, actor, v.TeamID, v.OrganizationID, "manage")
	return v, ok, e
}
func (w *Workflow) manager(ctx context.Context, actor string, p *d.Project) (bool, error) {
	return w.team(ctx, actor, p.TeamID, p.OrganizationID, "manage")
}
func (w *Workflow) validProject(ctx context.Context, p *d.Project) (bool, error) {
	if p.State != "active" {
		return false, nil
	}
	v, e := w.Workspaces.GetGoverned(ctx, p.CoordinatorWorkspaceID)
	if errors.Is(e, ws.ErrNotFound) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if !live(v.DesiredState) || v.OwnerUserID != p.OwnerUserID || v.OrganizationID != p.OrganizationID || v.TeamID != p.TeamID {
		return false, nil
	}
	return w.team(ctx, p.OwnerUserID, p.TeamID, p.OrganizationID, "view")
}
func (w *Workflow) Create(ctx context.Context, c CreateCommand) (*d.Project, error) {
	c.Name = strings.TrimSpace(c.Name)
	c.RequestKey = strings.TrimSpace(c.RequestKey)
	if len(c.RequestKey) > 200 || c.SharedDirectory && c.RequestKey == "" {
		return nil, d.ErrProjectInvalid
	}

	v, ok, e := w.receiver(ctx, c.Actor, c.CoordinatorWorkspaceID)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, d.ErrProjectDenied
	}
	requestHash := creationHash(c)
	if c.RequestKey != "" {
		if previous, e := w.Store.FindProjectByKey(ctx, c.Actor, c.RequestKey); e == nil {
			return sameCreation(previous, requestHash)
		} else if !errors.Is(e, d.ErrNotFound) {
			return nil, e
		}
	}
	now := time.Now().UTC()
	p := &d.Project{SharedEnabled: c.SharedDirectory, ResourceState: "none", ResourceVersion: 1, RequestKey: c.RequestKey, RequestHash: requestHash, ID: uuid.NewString(), OrganizationID: v.OrganizationID, TeamID: v.TeamID, OwnerUserID: c.Actor, CoordinatorWorkspaceID: v.Workspace.ID, Name: strings.TrimSpace(c.Name), Description: c.Description, State: "active", Version: 1, CreatedAt: now, UpdatedAt: now}
	if c.SharedDirectory {
		p.ResourceState = "pending"
	}
	if e = p.Validate(); e != nil {
		return nil, e
	}
	member := &d.ProjectMember{MountConsent: c.SharedDirectory, ID: uuid.NewString(), ProjectID: p.ID, WorkspaceID: v.Workspace.ID, State: "active", CreatedAt: now, UpdatedAt: now}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.lockWorkspace(tx, v, false); e != nil {
			return e
		}
		if e := w.Store.CreateProject(tx, p, member); e != nil {
			return e
		}
		return w.enqueue(tx, p)
	})
	if errors.Is(e, d.ErrConflict) && c.RequestKey != "" {
		if previous, findErr := w.Store.FindProjectByKey(ctx, c.Actor, c.RequestKey); findErr == nil {
			return sameCreation(previous, requestHash)
		}
	}
	return p, e
}
func (w *Workflow) Get(ctx context.Context, actor, id string) (*d.Project, []d.ProjectMember, error) {
	p, e := w.Store.GetProject(ctx, id, false)
	if e != nil {
		return nil, nil, e
	}
	members, e := w.Store.ProjectMembers(ctx, id)
	if e != nil {
		return nil, nil, e
	}
	manager, e := w.manager(ctx, actor, p)
	if e != nil {
		return nil, nil, e
	}
	if manager {
		return p, members, nil
	}
	for _, m := range members {
		if m.State == "removed" {
			continue
		}
		v, ok, e := w.receiver(ctx, actor, m.WorkspaceID)
		if e != nil {
			return nil, nil, e
		}
		if ok && v.OrganizationID == p.OrganizationID {
			return p, members, nil
		}
	}
	return nil, nil, d.ErrProjectDenied
}
func (w *Workflow) List(ctx context.Context, actor string) ([]d.Project, error) {
	rows, e := w.Store.ListProjects(ctx, actor)
	if e != nil {
		return nil, e
	}
	out := []d.Project{}
	for _, p := range rows {
		ok, e := w.manager(ctx, actor, &p)
		if e != nil {
			return nil, e
		}
		if ok {
			out = append(out, p)
		}
	}
	return out, nil
}
func (w *Workflow) SetMember(ctx context.Context, c MemberCommand) (*d.Project, []d.ProjectMember, error) {
	if c.ExpectedVersion < 1 || c.Confirm && c.Remove {
		return nil, nil, d.ErrProjectInvalid
	}
	p, e := w.Store.GetProject(ctx, c.ProjectID, false)
	if e != nil {
		return nil, nil, e
	}
	if p.State != "active" {
		return nil, nil, d.ErrConflict
	}
	manager, e := w.manager(ctx, c.Actor, p)
	if e != nil {
		return nil, nil, e
	}
	target, e := w.Workspaces.GetGoverned(ctx, c.WorkspaceID)
	if e != nil {
		return nil, nil, e
	}
	if target.OrganizationID != p.OrganizationID || !c.Remove && !live(target.DesiredState) {
		return nil, nil, d.ErrProjectDenied
	}
	_, receiver, e := w.receiver(ctx, c.Actor, c.WorkspaceID)
	if e != nil {
		return nil, nil, e
	}
	if c.Confirm && c.Remove || c.MountConsent != "" && c.MountConsent != "allow" && c.MountConsent != "revoke" || c.Remove && c.MountConsent != "" {
		return nil, nil, d.ErrProjectInvalid
	}
	if c.MountConsent != "" && !p.SharedEnabled {
		return nil, nil, d.ErrProjectInvalid
	}
	if c.MountConsent != "" && !receiver {
		return nil, nil, d.ErrProjectDenied
	}
	if c.Confirm && !receiver || !c.Confirm && !c.Remove && c.MountConsent == "" && !manager || c.Remove && !manager && !receiver {
		return nil, nil, d.ErrProjectDenied
	}
	if c.WorkspaceID == p.CoordinatorWorkspaceID {
		return nil, nil, d.ErrProjectInvalid
	}
	now := time.Now().UTC()
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.lockWorkspace(tx, target, c.Remove); e != nil {
			return e
		}
		current, e := w.Store.GetProject(tx, p.ID, true)
		if e != nil {
			return e
		}
		if current.Version != c.ExpectedVersion || current.State != "active" {
			return d.ErrConflict
		}
		members, e := w.Store.ProjectMembers(tx, p.ID)
		if e != nil {
			return e
		}
		member := &d.ProjectMember{MountConsent: false, ID: uuid.NewString(), ProjectID: p.ID, WorkspaceID: c.WorkspaceID, State: "pending_consent", CreatedAt: now, UpdatedAt: now}
		found := false
		for _, old := range members {
			if old.WorkspaceID == c.WorkspaceID {
				*member = old
				member.UpdatedAt = now
				found = true
				break
			}
		}
		if c.Confirm && (!found || member.State != "pending_consent") {
			return d.ErrConflict
		}
		switch {
		case c.Remove:
			member.MountConsent = false
			if !found {
				return d.ErrNotFound
			}
			member.State = "removed"
		case c.Confirm:
			member.State = "active"
		case c.MountConsent != "":
			if !found || member.State != "active" {
				return d.ErrConflict
			}
		default:
			if found && member.State == "active" {
				return d.ErrConflict
			}
			member.State = "pending_consent"
			member.MountConsent = false
			if receiver {
				member.State = "active"
			}
		}
		if c.MountConsent != "" {
			member.MountConsent = c.MountConsent == "allow"
		}
		if e = member.Validate(); e != nil {
			return e
		}
		if e = w.Store.SaveProjectMember(tx, member); e != nil {
			return e
		}
		current.UpdatedAt = now
		if e = w.saveProject(tx, current, c.ExpectedVersion); e != nil {
			return e
		}
		*p = *current
		return nil
	})
	if e != nil {
		return nil, nil, e
	}
	if c.Remove && !manager {
		return p, []d.ProjectMember{}, nil
	}
	return w.Get(ctx, c.Actor, p.ID)
}
func (w *Workflow) Delete(ctx context.Context, actor, id string, expected int64) (*d.Project, error) {
	p, e := w.Store.GetProject(ctx, id, false)
	if e != nil {
		return nil, e
	}
	ok, e := w.manager(ctx, actor, p)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, d.ErrProjectDenied
	}
	if p.State == "deleted" || p.State == "deleting" {
		return p, nil
	}
	if expected < 1 {
		return nil, d.ErrProjectInvalid
	}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		current, e := w.Store.GetProject(tx, id, true)
		if e != nil {
			return e
		}
		if current.Version != expected {
			return d.ErrConflict
		}
		current.State = "deleted"
		if current.SharedEnabled {
			current.State = "deleting"
		}
		current.UpdatedAt = time.Now().UTC()
		if e = w.saveProject(tx, current, expected); e != nil {
			return e
		}
		members, e := w.Store.ProjectMembers(tx, id)
		if e != nil {
			return e
		}
		for _, m := range members {
			m.State = "removed"
			m.MountConsent = false
			m.UpdatedAt = current.UpdatedAt
			if e = w.Store.SaveProjectMember(tx, &m); e != nil {
				return e
			}
		}
		*p = *current
		return nil
	})
	return p, e
}

// AuthorizeProject is the AFS consumption-side port. A roster entry alone never
// grants the actor permission to manage its receiving Workspace.
func (w *Workflow) AuthorizeProject(ctx context.Context, actor, id, workspace, action string) (bool, string, error) {
	p, e := w.Store.GetProject(ctx, id, false)
	if errors.Is(e, d.ErrNotFound) {
		return false, "", nil
	}
	if e != nil {
		return false, "", e
	}
	valid, e := w.validProject(ctx, p)
	if e != nil || !valid {
		return false, p.OrganizationID, e
	}
	switch action {
	case "grant":
		ok, e := w.manager(ctx, actor, p)
		return ok, p.OrganizationID, e
	case "mount":
		target, ok, e := w.receiver(ctx, actor, workspace)
		if e != nil {
			return false, p.OrganizationID, e
		}
		if !ok || target.OrganizationID != p.OrganizationID {
			return false, p.OrganizationID, nil
		}
		members, e := w.Store.ProjectMembers(ctx, id)
		if e != nil {
			return false, p.OrganizationID, e
		}
		for _, m := range members {
			if m.WorkspaceID == workspace && m.State == "active" {
				return true, p.OrganizationID, nil
			}
		}
		return false, p.OrganizationID, nil
	default:
		return false, p.OrganizationID, d.ErrProjectInvalid
	}
}
func (w *Workflow) ProjectsForWorkspace(ctx context.Context, actor, workspace string) ([]string, error) {
	rows, e := w.Store.ProjectsForWorkspace(ctx, workspace)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for _, p := range rows {
		ok, _, e := w.AuthorizeProject(ctx, actor, p.ID, workspace, "mount")
		if e != nil {
			return nil, e
		}
		if ok {
			ids = append(ids, p.ID)
		}
	}
	return ids, nil
}

func (w *Workflow) ListForWorkspace(ctx context.Context, actor, workspace string) ([]d.Project, error) {
	_, ok, e := w.receiver(ctx, actor, workspace)
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, d.ErrProjectDenied
	}
	return w.Store.ProjectsForWorkspace(ctx, workspace)
}

func (w *Workflow) lockWorkspace(ctx context.Context, expected *ws.ConfiguredWorkspace, removing bool) error {
	current, e := w.Workspaces.LockGovernedWorkspace(ctx, expected.Workspace.ID)
	if e != nil {
		return e
	}
	if current.OwnerUserID != expected.OwnerUserID || current.OrganizationID != expected.OrganizationID || current.TeamID != expected.TeamID || !removing && !live(current.DesiredState) {
		return d.ErrProjectDenied
	}
	return nil
}
