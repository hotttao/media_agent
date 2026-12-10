package teamwork

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"media_agent/media_control/biz/dal"
	"media_agent/media_control/biz/dal/model"
	d "media_agent/media_control/biz/domain/teamwork"
)

func projectDomain(v model.TeamworkProject) *d.Project {
	return &d.Project{SharedEnabled: v.SharedEnabled, SharedBindingID: v.SharedBindingID, ResourceState: v.ResourceState, ResourceVersion: v.ResourceVersion, ResourceErrorCode: v.ResourceErrorCode, RequestKey: v.RequestKey, RequestHash: v.RequestHash, ID: v.ID, OrganizationID: v.OrganizationID, TeamID: v.TeamID, OwnerUserID: v.OwnerUserID, CoordinatorWorkspaceID: v.CoordinatorWorkspaceID, Name: v.Name, Description: v.Description, State: v.State, Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}
func (r *Repository) GetProject(ctx context.Context, id string, lock bool) (*d.Project, error) {
	var row model.TeamworkProject
	db := dal.FromContext(ctx, r.db)
	if lock {
		db = db.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if e := db.Where("id=?", id).Take(&row).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil, d.ErrNotFound
		}
		return nil, e
	}
	return projectDomain(row), nil
}
func (r *Repository) ListProjects(ctx context.Context, owner string) ([]d.Project, error) {
	var rows []model.TeamworkProject
	if e := dal.FromContext(ctx, r.db).Where("owner_user_id=?", owner).Order("id").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.Project, 0, len(rows))
	for _, v := range rows {
		out = append(out, *projectDomain(v))
	}
	return out, nil
}
func (r *Repository) ProjectsForWorkspace(ctx context.Context, workspace string) ([]d.Project, error) {
	var rows []model.TeamworkProject
	e := dal.FromContext(ctx, r.db).Table("teamwork_projects p").Select("p.*").Joins("JOIN teamwork_project_roster r ON r.project_id=p.id").Where("r.workspace_id=? AND r.state IN ('active','pending_consent') AND p.state='active'", workspace).Order("p.id").Find(&rows).Error
	if e != nil {
		return nil, e
	}
	out := make([]d.Project, 0, len(rows))
	for _, v := range rows {
		out = append(out, *projectDomain(v))
	}
	return out, nil
}
func (r *Repository) CreateProject(ctx context.Context, v *d.Project, m *d.ProjectMember) error {
	row := model.TeamworkProject{SharedEnabled: v.SharedEnabled, SharedBindingID: v.SharedBindingID, ResourceState: v.ResourceState, ResourceVersion: v.ResourceVersion, ResourceErrorCode: v.ResourceErrorCode, RequestKey: v.RequestKey, RequestHash: v.RequestHash, ID: v.ID, OrganizationID: v.OrganizationID, TeamID: v.TeamID, OwnerUserID: v.OwnerUserID, CoordinatorWorkspaceID: v.CoordinatorWorkspaceID, Name: v.Name, Description: v.Description, State: v.State, Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
	if e := dal.FromContext(ctx, r.db).Create(&row).Error; e != nil {
		var pg *pgconn.PgError
		if errors.As(e, &pg) && pg.Code == "23505" {
			return d.ErrConflict
		}
		return e
	}
	return r.SaveProjectMember(ctx, m)
}
func (r *Repository) SaveProject(ctx context.Context, v *d.Project, expected int64) error {
	res := dal.FromContext(ctx, r.db).Model(&model.TeamworkProject{}).Where("id=? AND version=?", v.ID, expected).Updates(map[string]any{"name": v.Name, "description": v.Description, "state": v.State, "version": expected + 1, "updated_at": v.UpdatedAt})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return d.ErrConflict
	}
	v.Version = expected + 1
	return nil
}
func (r *Repository) ProjectMembers(ctx context.Context, id string) ([]d.ProjectMember, error) {
	var rows []model.TeamworkProjectMember
	if e := dal.FromContext(ctx, r.db).Where("project_id=?", id).Order("id").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.ProjectMember, 0, len(rows))
	for _, v := range rows {
		out = append(out, d.ProjectMember{MountConsent: v.MountConsent, MountID: v.MountID, ID: v.ID, ProjectID: v.ProjectID, WorkspaceID: v.WorkspaceID, State: v.State, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt})
	}
	return out, nil
}
func (r *Repository) SaveProjectMember(ctx context.Context, v *d.ProjectMember) error {
	row := model.TeamworkProjectMember{MountConsent: v.MountConsent, MountID: v.MountID, ID: v.ID, ProjectID: v.ProjectID, WorkspaceID: v.WorkspaceID, State: v.State, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
	return dal.FromContext(ctx, r.db).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "project_id"}, {Name: "workspace_id"}}, DoUpdates: clause.AssignmentColumns([]string{"state", "updated_at", "mount_consent", "mount_id"})}).Create(&row).Error
}

func (r *Repository) FindProjectByKey(ctx context.Context, owner, key string) (*d.Project, error) {
	var row model.TeamworkProject
	if e := dal.FromContext(ctx, r.db).Where("owner_user_id=? AND request_key=? AND request_key<>''", owner, key).Take(&row).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil, d.ErrNotFound
		}
		return nil, e
	}
	return projectDomain(row), nil
}
func (r *Repository) EnqueueProjectChange(ctx context.Context, e *d.ProjectChange) error {
	return dal.FromContext(ctx, r.db).Create(&model.TeamworkProjectOutbox{ID: e.ID, ProjectID: e.ProjectID, OrganizationID: e.OrganizationID, CoordinatorWorkspaceID: e.CoordinatorWorkspaceID, ProjectVersion: e.Version, State: e.State, AvailableAt: e.AvailableAt, CreatedAt: e.CreatedAt}).Error
}
