package workspace

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"media_agent/media_control/biz/dal"
	"media_agent/media_control/biz/dal/model"
	d "media_agent/media_control/biz/domain/workspace"
	"time"
)

func (r *Repository) GetGoverned(ctx context.Context, id string) (*d.ConfiguredWorkspace, error) {
	var w model.Workspace
	if e := dal.FromContext(ctx, r.db).Where("id=?", id).Take(&w).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil, d.ErrNotFound
		}
		return nil, e
	}
	// Keep tombstones available only through this private cleanup port.
	var a model.AgentConfiguration
	if e := dal.FromContext(ctx, r.db).Where("workspace_id=?", id).Take(&a).Error; e != nil {
		return nil, e
	}
	return &d.ConfiguredWorkspace{Workspace: d.Workspace{ID: w.ID, OwnerUserID: w.OwnerUserID, OrganizationID: w.OrganizationID, TeamID: w.TeamID, CreatedBy: w.CreatedBy, Name: w.Name, DesiredState: w.DesiredState, Version: w.Version, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt}, AgentConfiguration: d.AgentConfiguration{ID: a.ID, WorkspaceID: a.WorkspaceID, AgentID: a.AgentID, AgentType: a.AgentType, Version: a.Version}}, nil
}
func (r *Repository) GetForCleanup(ctx context.Context, id string) (*d.ConfiguredWorkspace, error) {
	return r.GetGoverned(ctx, id)
}
func (r *Repository) ListGoverned(ctx context.Context, after string, limit int) ([]d.ConfiguredWorkspace, error) {
	if limit < 1 || limit > 1000 {
		limit = 100
	}
	var rows []model.Workspace
	if e := dal.FromContext(ctx, r.db).Where("id>? AND desired_state <> 'deleted'", after).Order("id").Limit(limit).Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.ConfiguredWorkspace, 0, len(rows))
	for _, v := range rows {
		w, e := r.GetGoverned(ctx, v.ID)
		if e != nil {
			return nil, e
		}
		out = append(out, *w)
	}
	return out, nil
}
func (r *Repository) SetLifecycle(ctx context.Context, id, state string, expected int64, code string) error {
	switch state {
	case "deleting", "retiring", "deleted", "access_suspended":
	default:
		return d.ErrConflict
	}
	res := dal.FromContext(ctx, r.db).Model(&model.Workspace{}).Where("id=? AND version=?", id, expected).Updates(map[string]any{"desired_state": state, "version": gorm.Expr("version+1"), "updated_at": time.Now().UTC(), "lifecycle_error": code})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return d.ErrConflict
	}
	return dal.FromContext(ctx, r.db).Model(&model.WorkspaceInvocationGrant{}).Where("workspace_id=? AND state='active'", id).Updates(map[string]any{"state": "revoked", "revision": gorm.Expr("revision+1"), "updated_at": time.Now().UTC()}).Error
}
func (r *Repository) InvocationGrants(ctx context.Context, id string) ([]d.InvocationGrant, error) {
	var rows []model.WorkspaceInvocationGrant
	if e := dal.FromContext(ctx, r.db).Where("workspace_id=?", id).Order("id").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.InvocationGrant, 0, len(rows))
	for _, v := range rows {
		out = append(out, d.InvocationGrant{ID: v.ID, WorkspaceID: v.WorkspaceID, SubjectType: v.SubjectType, SubjectID: v.SubjectID, State: v.State, Revision: v.Revision, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt})
	}
	return out, nil
}
func (r *Repository) PutInvocationGrant(ctx context.Context, g *d.InvocationGrant, expected int64) error {
	if e := g.Validate(); e != nil {
		return e
	}
	db := dal.FromContext(ctx, r.db)
	// Serialize with lifecycle admission and other grant changes.
	var w model.Workspace
	if e := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", g.WorkspaceID).Take(&w).Error; e != nil {
		return e
	}
	if w.DesiredState != "running" && g.State == "active" {
		return d.ErrConflict
	}
	if expected == 0 {
		v := model.WorkspaceInvocationGrant{ID: g.ID, WorkspaceID: g.WorkspaceID, SubjectType: g.SubjectType, SubjectID: g.SubjectID, State: g.State, Revision: g.Revision, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt}
		result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&v)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return d.ErrConflict
		}
		return nil
	}
	res := db.Model(&model.WorkspaceInvocationGrant{}).Where("id=? AND workspace_id=? AND revision=?", g.ID, g.WorkspaceID, expected).Updates(map[string]any{"state": g.State, "revision": expected + 1, "updated_at": g.UpdatedAt})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return d.ErrConflict
	}
	g.Revision = expected + 1
	return nil
}
func (r *Repository) LockActiveWorkspace(ctx context.Context, id string) error {
	var v model.Workspace
	if e := dal.FromContext(ctx, r.db).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&v).Error; e != nil {
		return e
	}
	if v.DesiredState != "running" {
		return d.ErrInvocationDenied
	}
	return nil
}

// LockGovernedWorkspace permits the application to decide whether stopped or
// retiring resources may participate in a metadata change or revocation.
func (r *Repository) LockGovernedWorkspace(ctx context.Context, id string) (*d.ConfiguredWorkspace, error) {
	var row model.Workspace
	if e := dal.FromContext(ctx, r.db).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&row).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil, d.ErrNotFound
		}
		return nil, e
	}
	return r.GetGoverned(ctx, id)
}

func (r *Repository) ListInOrganization(ctx context.Context, organization, after string, limit int) ([]d.ConfiguredWorkspace, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	var rows []model.Workspace
	if e := dal.FromContext(ctx, r.db).Where("organization_id=? AND id>? AND desired_state<>'deleted'", organization, after).Order("id").Limit(limit).Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.ConfiguredWorkspace, 0, len(rows))
	for _, row := range rows {
		v, e := r.GetGoverned(ctx, row.ID)
		if e != nil {
			return nil, e
		}
		out = append(out, *v)
	}
	return out, nil
}
