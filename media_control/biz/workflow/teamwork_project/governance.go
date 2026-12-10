package teamwork_project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	d "media_agent/media_control/biz/domain/teamwork"
	ws "media_agent/media_control/biz/domain/workspace"
	"strings"
	"time"
)

func creationHash(c CreateCommand) string {
	raw, _ := json.Marshal([]string{c.CoordinatorWorkspaceID, c.Name, c.Description, jsonBool(c.SharedDirectory)})
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}
func sameCreation(p *d.Project, hash string) (*d.Project, error) {
	if p.RequestHash != hash {
		return nil, d.ErrConflict
	}
	return p, nil
}
func (w *Workflow) enqueue(ctx context.Context, p *d.Project) error {
	now := time.Now().UTC()
	return w.Store.EnqueueProjectChange(ctx, &d.ProjectChange{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(p.ID+":"+jsonVersion(p.Version))).String(), ProjectID: p.ID, OrganizationID: p.OrganizationID, CoordinatorWorkspaceID: p.CoordinatorWorkspaceID, Version: p.Version, State: p.State, AvailableAt: now, CreatedAt: now})
}
func jsonVersion(v int64) string { b, _ := json.Marshal(v); return string(b) }
func (w *Workflow) saveProject(ctx context.Context, p *d.Project, expected int64) error {
	if p.SharedEnabled && p.State != "deleted" {
		resources, ok := w.Store.(d.ResourceRepository)
		if !ok {
			return d.ErrProjectInvalid
		}
		p.ResourceState = "pending"
		p.ResourceErrorCode = ""
		if p.State == "deleting" {
			p.ResourceState = "releasing"
		}
		if e := resources.SaveResources(ctx, p, expected, p.ResourceVersion); e != nil {
			return e
		}
	}
	if e := w.Store.SaveProject(ctx, p, expected); e != nil {
		return e
	}
	return w.enqueue(ctx, p)
}

type UpdateCommand struct {
	Actor, ProjectID, Name, Description string
	ExpectedVersion                     int64
}

func (w *Workflow) Update(ctx context.Context, c UpdateCommand) (*d.Project, []d.ProjectMember, error) {
	p, e := w.Store.GetProject(ctx, c.ProjectID, false)
	if e != nil {
		return nil, nil, e
	}
	allowed, e := w.manager(ctx, c.Actor, p)
	if e != nil {
		return nil, nil, e
	}
	if !allowed {
		return nil, nil, d.ErrProjectDenied
	}
	if p.State != "active" {
		return nil, nil, d.ErrConflict
	}
	p.Name = strings.TrimSpace(c.Name)
	p.Description = c.Description
	if e = p.Validate(); e != nil {
		return nil, nil, e
	}
	if c.ExpectedVersion < 1 {
		return nil, nil, d.ErrProjectInvalid
	}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		current, e := w.Store.GetProject(tx, p.ID, true)
		if e != nil {
			return e
		}
		if current.State != "active" || current.Version != c.ExpectedVersion {
			return d.ErrConflict
		}
		current.Name = p.Name
		current.Description = p.Description
		current.UpdatedAt = time.Now().UTC()
		if e = w.saveProject(tx, current, c.ExpectedVersion); e != nil {
			return e
		}
		*p = *current
		return nil
	})
	if e != nil {
		return nil, nil, e
	}
	return w.Get(ctx, c.Actor, p.ID)
}

type candidateReader interface {
	ListInOrganization(context.Context, string, string, int) ([]ws.ConfiguredWorkspace, error)
	InvocationGrants(context.Context, string) ([]ws.InvocationGrant, error)
}

// A candidate is an eligibility projection. It grants neither invocation nor
// roster membership. Returned cursors advance across filtered-out rows too.
func (w *Workflow) Candidates(ctx context.Context, actor, id, after string, limit int) ([]d.RosterCandidate, string, error) {
	p, e := w.Store.GetProject(ctx, id, false)
	if e != nil {
		return nil, "", e
	}
	allowed, e := w.manager(ctx, actor, p)
	if e != nil {
		return nil, "", e
	}
	if !allowed {
		return nil, "", d.ErrProjectDenied
	}
	valid, e := w.validProject(ctx, p)
	if e != nil {
		return nil, "", e
	}
	if !valid {
		return nil, "", d.ErrProjectDenied
	}
	source, e := w.Workspaces.GetGoverned(ctx, p.CoordinatorWorkspaceID)
	if e != nil {
		return nil, "", e
	}
	reader, ok := w.Workspaces.(candidateReader)
	if !ok {
		return nil, "", d.ErrProjectInvalid
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 200 {
		limit = 200
	}
	rows, e := reader.ListInOrganization(ctx, p.OrganizationID, after, limit)
	if e != nil {
		return nil, "", e
	}
	out := []d.RosterCandidate{}
	cursor := ""
	for _, v := range rows {
		cursor = v.Workspace.ID
		if v.Workspace.ID == p.CoordinatorWorkspaceID || v.OrganizationID != p.OrganizationID || !live(v.DesiredState) {
			continue
		}
		own := v.OwnerUserID == p.OwnerUserID
		permitted := own
		if !own {
			grants, e := reader.InvocationGrants(ctx, v.Workspace.ID)
			if e != nil {
				return nil, "", e
			}
			for _, g := range grants {
				if g.Matches(p.OwnerUserID, p.CoordinatorWorkspaceID, p.OrganizationID) {
					permitted = true
					break
				}
			}
		}
		if !permitted {
			continue
		}
		ownerAllowed, e := w.team(ctx, v.OwnerUserID, v.TeamID, v.OrganizationID, "view")
		if e != nil {
			return nil, "", e
		}
		if !ownerAllowed {
			continue
		}
		out = append(out, d.RosterCandidate{WorkspaceID: v.Workspace.ID, Name: v.Workspace.Name, OwnerUserID: v.OwnerUserID, State: v.DesiredState, Own: own, CanInvoke: source.DesiredState == "running" && v.DesiredState == "running"})
	}
	if len(rows) < limit {
		cursor = ""
	}
	return out, cursor, nil
}

type ContextMember struct{ ID, WorkspaceID, OwnerUserID, Name, State string }
type ProjectContext struct {
	Project *d.Project
	Members []ContextMember
}

func (w *Workflow) RuntimeContext(ctx context.Context, actor, id string) (ProjectContext, error) {
	p, e := w.Store.GetProject(ctx, id, false)
	if e != nil {
		return ProjectContext{}, e
	}
	if actor != p.OwnerUserID {
		return ProjectContext{}, d.ErrProjectDenied
	}
	valid, e := w.validProject(ctx, p)
	if e != nil {
		return ProjectContext{}, e
	}
	if !valid {
		return ProjectContext{}, d.ErrProjectDenied
	}
	_, allowed, e := w.receiver(ctx, actor, p.CoordinatorWorkspaceID)
	if e != nil {
		return ProjectContext{}, e
	}
	if !allowed {
		return ProjectContext{}, d.ErrProjectDenied
	}
	members, e := w.Store.ProjectMembers(ctx, p.ID)
	if e != nil {
		return ProjectContext{}, e
	}
	result := ProjectContext{Project: p, Members: []ContextMember{}}
	for _, m := range members {
		if m.State != "active" {
			continue
		}
		v, e := w.Workspaces.GetGoverned(ctx, m.WorkspaceID)
		if errors.Is(e, ws.ErrNotFound) {
			continue
		}
		if e != nil {
			return ProjectContext{}, e
		}
		if v.OrganizationID != p.OrganizationID || !live(v.DesiredState) {
			continue
		}
		allowed, e := w.team(ctx, v.OwnerUserID, v.TeamID, v.OrganizationID, "view")
		if e != nil {
			return ProjectContext{}, e
		}
		if !allowed {
			continue
		}
		result.Members = append(result.Members, ContextMember{ID: m.ID, WorkspaceID: m.WorkspaceID, OwnerUserID: v.OwnerUserID, Name: v.Workspace.Name, State: v.DesiredState})
	}
	current, e := w.Store.GetProject(ctx, p.ID, false)
	if e != nil {
		return ProjectContext{}, e
	}
	if current.Version != p.Version || current.State != p.State || current.ResourceVersion != p.ResourceVersion {
		return ProjectContext{}, d.ErrConflict
	}
	return result, nil
}

func jsonBool(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

// These fences are local-only and are called inside the AFS admission tx.
// Authorization is checked before that tx; the locked fact prevents late
// share/mount admission from crossing Project deletion or consent revocation.
func (w *Workflow) LockProjectShare(ctx context.Context, project, workspace, owner string) error {
	p, e := w.Store.GetProject(ctx, project, true)
	if e != nil {
		return e
	}
	if p.State != "active" || !p.SharedEnabled || p.CoordinatorWorkspaceID != workspace || p.OwnerUserID != owner {
		return d.ErrProjectDenied
	}
	return nil
}
func (w *Workflow) LockProjectMount(ctx context.Context, project, binding, workspace string) error {
	p, e := w.Store.GetProject(ctx, project, true)
	if e != nil {
		return e
	}
	if p.State != "active" || !p.SharedEnabled || p.SharedBindingID != binding {
		return d.ErrProjectDenied
	}
	members, e := w.Store.ProjectMembers(ctx, project)
	if e != nil {
		return e
	}
	for _, m := range members {
		if m.WorkspaceID == workspace && m.State == "active" && m.MountConsent {
			return nil
		}
	}
	return d.ErrProjectDenied
}
func (w *Workflow) ProjectMountConsent(ctx context.Context, project, workspace string) (bool, error) {
	p, e := w.Store.GetProject(ctx, project, false)
	if e != nil {
		return false, e
	}
	valid, e := w.validProject(ctx, p)
	if e != nil || !valid || !p.SharedEnabled {
		return false, e
	}
	members, e := w.Store.ProjectMembers(ctx, project)
	if e != nil {
		return false, e
	}
	for _, m := range members {
		if m.WorkspaceID == workspace && m.State == "active" && m.MountConsent {
			return true, nil
		}
	}
	return false, nil
}
