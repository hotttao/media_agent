package afs_sharing

import (
	"context"
	"errors"

	d "media_agent/media_control/biz/domain/afs_binding"
)

func (w *Workflow) List(ctx context.Context, owner, workspace string) ([]d.SharedDirectory, error) {
	if _, _, e := w.workspace(ctx, owner, workspace); e != nil {
		return nil, e
	}
	bindings, e := w.Bindings.ListOwned(ctx, owner, workspace)
	if e != nil {
		return nil, e
	}
	out := []d.SharedDirectory{}
	for _, b := range bindings {
		v, e := w.Store.GetDirectory(ctx, b.ID)
		if errors.Is(e, d.ErrNotFound) {
			continue
		}
		if e != nil {
			return nil, e
		}
		out = append(out, *v)
	}
	return out, nil
}
func (w *Workflow) Get(ctx context.Context, owner, id string) (*d.SharedDirectory, error) {
	return w.ownedDirectory(ctx, owner, id)
}
func (w *Workflow) Grants(ctx context.Context, owner, id string) ([]d.DirectoryGrant, error) {
	if _, e := w.ownedDirectory(ctx, owner, id); e != nil {
		return nil, e
	}
	return w.Store.Grants(ctx, id)
}
func (w *Workflow) WorkspaceMounts(ctx context.Context, owner, workspace string) ([]d.WorkspaceMount, error) {
	if _, _, e := w.workspace(ctx, owner, workspace); e != nil {
		return nil, e
	}
	return w.Store.WorkspaceMounts(ctx, workspace)
}
func (w *Workflow) MountObservations(ctx context.Context, owner, id string) ([]d.MountObservation, error) {
	v, e := w.Store.GetMount(ctx, id)
	if e != nil {
		return nil, e
	}
	if _, _, e = w.workspace(ctx, owner, v.WorkspaceID); e != nil {
		return nil, e
	}
	return w.Store.Observations(ctx, id)
}
func (w *Workflow) Available(ctx context.Context, owner, workspace string) ([]d.SharedDirectory, error) {
	target, placement, e := w.workspace(ctx, owner, workspace)
	if e != nil {
		return nil, e
	}
	subjects := []d.GrantSubject{{Type: "user", ID: owner}, {Type: "workspace", ID: workspace}}
	if teams, ok := w.Teams.(interface {
		ListTeams(context.Context, string) ([]string, error)
	}); ok {
		ids, e := teams.ListTeams(ctx, owner)
		if e != nil {
			return nil, e
		}
		for _, id := range ids {
			facts, e := w.Teams.Authorize(ctx, owner, id, "view")
			if e != nil {
				return nil, e
			}
			if facts.Allowed && facts.OrganizationID == target.OrganizationID {
				subjects = append(subjects, d.GrantSubject{Type: "team", ID: id})
			}
		}
	}
	if w.Projects != nil {
		ids, e := w.Projects.ProjectsForWorkspace(ctx, owner, workspace)
		if e != nil {
			return nil, e
		}
		for _, id := range ids {
			subjects = append(subjects, d.GrantSubject{Type: "project", ID: id})
		}
	}
	candidates, e := w.Store.CandidateDirectories(ctx, target.OrganizationID, subjects)
	if e != nil {
		return nil, e
	}
	out := []d.SharedDirectory{}
	for _, v := range candidates {
		if v.EnvironmentID == placement.EnvironmentID {
			out = append(out, v)
		}
	}
	return out, nil
}

type MountPlan struct {
	AliasEpoch                                                                                         int64
	MountID, BindingID, WorkspaceID, AgentConfigID, EnvironmentID, Name, DirectoryID, AccessKey, State string
	Revision                                                                                           int64
	Access                                                                                             d.Access
}

// MountPlan is an internal, privileged response. The handler must require the
// Gateway credential in addition to its resource-scoped acting identity.
func (w *Workflow) Plan(ctx context.Context, owner, mountID string, revision int64) (MountPlan, error) {
	m, e := w.Store.GetMount(ctx, mountID)
	if e != nil {
		return MountPlan{}, e
	}
	target, placement, e := w.workspace(ctx, owner, m.WorkspaceID)
	if e != nil && m.State != "active" {
		target, e = w.cleanupWorkspace(ctx, m.WorkspaceID)
		if e == nil && target.OwnerUserID != owner {
			return MountPlan{}, d.ErrForbidden
		}
		if e == nil {
			placement, e = w.Placements.FindPlacement(ctx, m.WorkspaceID)
		}
	}
	if e != nil {
		return MountPlan{}, e
	}
	dir, e := w.Store.GetDirectory(ctx, m.BindingID)
	if e != nil {
		return MountPlan{}, e
	}
	if m.Revision != revision || target.OrganizationID != dir.OrganizationID || placement.EnvironmentID != dir.EnvironmentID {
		return MountPlan{}, d.ErrConflict
	}
	plan := MountPlan{AliasEpoch: m.AliasEpoch, MountID: m.ID, BindingID: m.BindingID, WorkspaceID: m.WorkspaceID, AgentConfigID: target.AgentConfiguration.ID, EnvironmentID: dir.EnvironmentID, Name: m.Name, DirectoryID: dir.ProviderDirectoryID, State: "unmounted", Revision: m.Revision, Access: m.Access}
	if dir.ManagedProjectID != "" {
		consents, ok := w.Projects.(interface {
			ProjectMountConsent(context.Context, string, string) (bool, error)
		})
		if !ok {
			return plan, nil
		}
		allowed, e := consents.ProjectMountConsent(ctx, dir.ManagedProjectID, m.WorkspaceID)
		if e != nil {
			return MountPlan{}, e
		}
		if !allowed {
			return plan, nil
		}
	}
	if m.State != "active" || dir.State == "revoking" || dir.State == "revoked" || target.DesiredState != "running" && target.DesiredState != "stopped" {
		return plan, nil
	}
	source, e := w.cleanupWorkspace(ctx, dir.OwnerWorkspaceID)
	if e != nil {
		return MountPlan{}, e
	}
	if source.DesiredState != "running" && source.DesiredState != "stopped" {
		return plan, nil
	}
	if w.Teams != nil {
		facts, e := w.Teams.Authorize(ctx, source.OwnerUserID, source.TeamID, "view")
		if e != nil {
			return MountPlan{}, e
		}
		if !facts.Allowed || facts.OrganizationID != dir.OrganizationID {
			return plan, nil
		}
	}
	if dir.State != "active" {
		return MountPlan{}, d.ErrConflict
	}
	grants, e := w.Store.Grants(ctx, dir.BindingID)
	if e != nil {
		return MountPlan{}, e
	}
	authorized := false
	for _, g := range grants {
		if g.ID != m.GrantID || g.Status != "active" || !d.Allows(g.Access, m.Access) {
			continue
		}
		switch g.SubjectType {
		case "workspace":
			authorized = g.SubjectID == m.WorkspaceID
		case "user":
			authorized = g.SubjectID == owner
		case "project":
			if w.Projects != nil {
				ok, org, e := w.Projects.AuthorizeProject(ctx, owner, g.SubjectID, m.WorkspaceID, "mount")
				if e != nil {
					return MountPlan{}, e
				}
				authorized = ok && org == dir.OrganizationID
			}
		case "team":
			if w.Teams != nil {
				facts, e := w.Teams.Authorize(ctx, owner, g.SubjectID, "view")
				if e != nil {
					return MountPlan{}, e
				}
				authorized = facts.Allowed && facts.OrganizationID == dir.OrganizationID
			}
		}
	}
	if !authorized {
		return plan, nil
	} // An invalidated grant becomes an unmount plan.
	if w.Secrets == nil {
		return MountPlan{}, d.ErrForbidden
	}
	key, e := w.Secrets.Decrypt(dir.CredentialCiphertext)
	if e != nil || key == "" {
		return MountPlan{}, d.ErrForbidden
	}
	plan.State = "mounted"
	plan.DirectoryID = dir.ProviderDirectoryID
	plan.AccessKey = key
	return plan, nil
}

// ObservedMountState is a current-membership projection, not a caller-supplied
// state. Old incarnations and incomplete membership can never report ready.
func (w *Workflow) ObservedMountState(ctx context.Context, m *d.WorkspaceMount) string {
	if m.State == "released" {
		return "unmounted"
	}
	if w.Runtime == nil {
		return "unknown"
	}
	instances, complete, e := w.Runtime.Instances(ctx, m.WorkspaceID)
	if e != nil {
		return "unknown"
	}
	observed, e := w.Store.Observations(ctx, m.ID)
	if e != nil {
		return "unknown"
	}
	expected := "mounted"
	if m.State != "active" {
		expected = "unmounted"
	}
	if !complete || len(instances) == 0 && expected == "mounted" {
		return "pending"
	}
	for _, instance := range instances {
		if instance.IncarnationID == "" {
			return "pending"
		}
		matched := false
		for _, o := range observed {
			if o.InstanceID == instance.ReplicaID && o.IncarnationID == instance.IncarnationID && o.DesiredRevision == m.Revision && o.AliasEpoch == m.AliasEpoch {
				if o.State == "error" {
					return "error"
				}
				matched = o.State == expected
				break
			}
		}
		if !matched {
			return "pending"
		}
	}
	return expected
}
