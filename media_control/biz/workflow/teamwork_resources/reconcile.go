package teamwork_resources

import (
	"context"
	"errors"
	"log/slog"
	afs "media_agent/media_control/biz/domain/afs_binding"
	d "media_agent/media_control/biz/domain/teamwork"
	ws "media_agent/media_control/biz/domain/workspace"
	sharing "media_agent/media_control/biz/workflow/afs_sharing"
	projects "media_agent/media_control/biz/workflow/teamwork_project"
	"time"
)

type Workspaces interface {
	GetGoverned(context.Context, string) (*ws.ConfiguredWorkspace, error)
}
type Workflow struct {
	Projects    *projects.Workflow
	Sharing     *sharing.Workflow
	Store       d.ResourceRepository
	Directories afs.SharingRepository
	Workspaces  Workspaces
}

func Alias(project string) string { return "team-" + project }
func (w *Workflow) Run(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		if e := w.Reconcile(ctx, 100); e != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "teamwork resource reconciliation deferred")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (w *Workflow) Reconcile(ctx context.Context, limit int) error {
	var combined error
	after := ""
	for {
		rows, e := w.Store.ResourceProjects(ctx, after, limit)
		if e != nil {
			return errors.Join(combined, e)
		}
		if len(rows) == 0 {
			return combined
		}
		for _, p := range rows {
			after = p.ID
			operation, cancel := context.WithTimeout(ctx, 30*time.Second)
			e = w.reconcile(operation, p)
			cancel()
			if e != nil && !errors.Is(e, d.ErrConflict) {
				combined = errors.Join(combined, e)
			}
		}
		if ctx.Err() != nil {
			return errors.Join(combined, ctx.Err())
		}
	}
}
func (w *Workflow) update(ctx context.Context, p d.Project, state, code string, complete bool) error {
	_, e := w.Projects.UpdateResources(ctx, projects.ResourceUpdate{ProjectID: p.ID, BindingID: p.SharedBindingID, State: state, ErrorCode: code, ExpectedVersion: p.Version, ResourceVersion: p.ResourceVersion, CompleteDeletion: complete})
	return e
}
func (w *Workflow) reconcile(ctx context.Context, p d.Project) error {
	previousBinding := p.SharedBindingID
	directory, e := w.Directories.LastDirectory(ctx, p.CoordinatorWorkspaceID, Alias(p.ID))
	if e != nil && !errors.Is(e, afs.ErrNotFound) {
		return e
	}
	if errors.Is(e, afs.ErrNotFound) {
		directory = nil
	}
	if directory != nil && directory.ManagedProjectID != p.ID {
		return w.update(ctx, p, "degraded", "project_alias_conflict", false)
	}
	if directory != nil {
		if p.SharedBindingID != "" && p.SharedBindingID != directory.BindingID {
			return w.update(ctx, p, "degraded", "project_binding_conflict", false)
		}
		p.SharedBindingID = directory.BindingID
	}
	if p.State == "deleting" {
		if directory == nil {
			return w.update(ctx, p, "released", "", true)
		}
		if directory.State == "revoked" {
			return w.update(ctx, p, "released", "", true)
		}
		if w.Sharing == nil {
			return w.update(ctx, p, "releasing", "afs_disabled", false)
		}
		if directory.State != "revoking" {
			if _, e = w.Sharing.Revoke(ctx, p.OwnerUserID, directory.BindingID, directory.Version); e != nil {
				return w.failure(ctx, p, e)
			}
		}
		return w.update(ctx, p, "releasing", "", false)
	}
	if p.State != "active" {
		return nil
	}
	if w.Sharing == nil {
		return w.update(ctx, p, "degraded", "afs_disabled", false)
	}
	if directory == nil {
		directory, e = w.Sharing.Share(ctx, sharing.ShareCommand{Owner: p.OwnerUserID, WorkspaceID: p.CoordinatorWorkspaceID, Name: Alias(p.ID), RequestKey: "teamwork:" + p.ID, ProjectID: p.ID})
		if e != nil {
			return w.failure(ctx, p, e)
		}
		p.SharedBindingID = directory.BindingID
	}
	// Persist the stable reference before member mounting. Deletion fences any
	// concurrent late share admission, so a failed CAS leaves discoverable intent.
	if previousBinding == "" {
		saved, e := w.Projects.UpdateResources(ctx, projects.ResourceUpdate{ProjectID: p.ID, BindingID: p.SharedBindingID, State: "pending", ExpectedVersion: p.Version, ResourceVersion: p.ResourceVersion})
		if e != nil {
			return e
		}
		p = *saved
	}

	if directory.State == "pending" {
		if e = w.Sharing.Provision(ctx, directory.BindingID); e != nil {
			return w.failure(ctx, p, e)
		}
		directory, e = w.Directories.GetDirectory(ctx, directory.BindingID)
		if e != nil {
			return e
		}
	}
	switch directory.State {
	case "unknown", "creating":
		return w.update(ctx, p, "unknown", "share_creation_outcome_unknown", false)
	case "revoking", "revoked":
		return w.update(ctx, p, "degraded", "project_share_revoked", false)
	case "active":
	default:
		return w.update(ctx, p, "pending", "share_not_ready", false)
	}
	grants, e := w.Directories.Grants(ctx, directory.BindingID)
	if e != nil {
		return e
	}
	var grant *afs.DirectoryGrant
	for i := range grants {
		if grants[i].SubjectType == "project" && grants[i].SubjectID == p.ID {
			grant = &grants[i]
			break
		}
	}
	if grant == nil || grant.Status != "active" || grant.Access != afs.ReadWrite {
		expected := int64(0)
		if grant != nil {
			expected = grant.Revision
		}
		if _, e = w.Sharing.Grant(ctx, sharing.GrantCommand{Owner: p.OwnerUserID, BindingID: directory.BindingID, SubjectType: "project", SubjectID: p.ID, Access: "read_write", ExpectedRevision: expected}); e != nil {
			return w.failure(ctx, p, e)
		}
	}
	members, e := w.Projects.Store.ProjectMembers(ctx, p.ID)
	if e != nil {
		return e
	}
	state, code := "ready", ""
	for _, m := range members {
		if m.State != "active" || !m.MountConsent {
			if m.MountID != "" {
				old, e := w.Directories.GetMount(ctx, m.MountID)
				if e != nil {
					return e
				}
				if old.BindingID != directory.BindingID || old.WorkspaceID != m.WorkspaceID {
					return d.ErrConflict
				}
				if old.State == "active" {
					target, e := w.Workspaces.GetGoverned(ctx, m.WorkspaceID)
					if e != nil {
						return e
					}
					if _, e = w.Sharing.Unmount(ctx, target.OwnerUserID, old.ID, old.Revision); e != nil {
						return w.failure(ctx, p, e)
					}
				}
			}
			if m.State == "active" {
				state = "needs_consent"
				code = ""
			}
			continue
		}
		target, e := w.Workspaces.GetGoverned(ctx, m.WorkspaceID)
		if e != nil {
			return e
		}
		mounts, e := w.Directories.WorkspaceMounts(ctx, m.WorkspaceID)
		if e != nil {
			return e
		}
		var mount *afs.WorkspaceMount
		for i := range mounts {
			candidate := &mounts[i]
			if candidate.Name == Alias(p.ID) && candidate.State != "released" {
				mount = candidate
				break
			}
		}
		if mount != nil && mount.BindingID != directory.BindingID {
			return w.update(ctx, p, "degraded", "project_alias_conflict", false)
		}
		if mount == nil {
			mount, e = w.Sharing.Mount(ctx, sharing.MountCommand{Owner: target.OwnerUserID, BindingID: directory.BindingID, WorkspaceID: m.WorkspaceID, Name: Alias(p.ID), Access: "read_write", ProjectID: p.ID})
			if e != nil {
				return w.failure(ctx, p, e)
			}
		}
		if mount.State != "active" {
			if state != "needs_consent" {
				state = "pending"
				code = "mount_release_pending"
			}
			continue
		}
		if m.MountID != mount.ID {
			if e = w.Projects.RecordMemberMount(ctx, p.ID, p.Version, m.ID, m.MountID, mount.ID); e != nil {
				return e
			}
		}
		if w.Sharing.ObservedMountState(ctx, mount) != "mounted" && state != "needs_consent" {
			state = "pending"
			code = "mount_not_converged"
		}
	}
	return w.update(ctx, p, state, code, false)
}
func (w *Workflow) failure(ctx context.Context, p d.Project, cause error) error {
	if errors.Is(cause, d.ErrConflict) {
		return cause
	}
	state, code := "degraded", "resource_reconcile_failed"
	if errors.Is(cause, afs.ErrUnknownOutcome) {
		state = "unknown"
		code = "share_creation_outcome_unknown"
	}
	return errors.Join(cause, w.update(ctx, p, state, code, false))
}
