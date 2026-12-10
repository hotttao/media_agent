package teamwork_runtime

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"media_agent/media_agent_gateway/biz/dal"
	"media_agent/media_agent_gateway/biz/dal/model"
	d "media_agent/media_agent_gateway/biz/domain/teamwork_runtime"
	"time"
)

var _ d.ProjectRepository = (*Repository)(nil)

func projectError(e error) error {
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return d.ErrProjectNotFound
	}
	var pg *pgconn.PgError
	if errors.As(e, &pg) && pg.Code == "23505" {
		return d.ErrProjectConflict
	}
	return e
}
func (r *Repository) LockProject(ctx context.Context, id string) error {
	return dal.FromContext(ctx, r.db).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", "teamwork-project:"+id).Error
}
func (r *Repository) ProjectAdmission(ctx context.Context, id string) (*d.ProjectAdmission, error) {
	var row model.TeamworkProjectAdmission
	if e := dal.FromContext(ctx, r.db).Where("project_id=?", id).Take(&row).Error; e != nil {
		return nil, projectError(e)
	}
	return &d.ProjectAdmission{ProjectID: row.ProjectID, OrganizationID: row.OrganizationID, CoordinatorWorkspaceID: row.CoordinatorWorkspaceID, Version: row.Version, State: row.State, UpdatedAt: row.UpdatedAt}, nil
}
func (r *Repository) ApplyProjectEvent(ctx context.Context, e d.ProjectEvent, now time.Time) (bool, error) {
	if err := e.Validate(); err != nil {
		return false, err
	}
	if err := r.LockProject(ctx, e.ProjectID); err != nil {
		return false, err
	}
	db := dal.FromContext(ctx, r.db)
	var prior model.TeamworkProjectInbox
	if err := db.Where("event_id=?", e.ID).Take(&prior).Error; err == nil {
		if prior.ProjectID != e.ProjectID || prior.OrganizationID != e.OrganizationID || prior.CoordinatorWorkspaceID != e.CoordinatorWorkspaceID || prior.ProjectVersion != e.Version || prior.State != e.State {
			return false, d.ErrProjectConflict
		}
		return false, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, err
	}
	current, err := r.ProjectAdmission(ctx, e.ProjectID)
	if errors.Is(err, d.ErrProjectNotFound) {
		current = &d.ProjectAdmission{}
	} else if err != nil {
		return false, err
	}
	next, advanced, err := current.Advance(e, now)
	if err != nil {
		return false, err
	}
	if advanced {
		row := model.TeamworkProjectAdmission{ProjectID: next.ProjectID, OrganizationID: next.OrganizationID, CoordinatorWorkspaceID: next.CoordinatorWorkspaceID, State: next.State, Version: next.Version, UpdatedAt: now}
		if err = db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "project_id"}}, DoUpdates: clause.AssignmentColumns([]string{"version", "state", "updated_at"})}).Create(&row).Error; err != nil {
			return false, err
		}
	}
	if err = db.Create(&model.TeamworkProjectInbox{EventID: e.ID, ProjectID: e.ProjectID, OrganizationID: e.OrganizationID, CoordinatorWorkspaceID: e.CoordinatorWorkspaceID, ProjectVersion: e.Version, State: e.State, ProcessedAt: now}).Error; err != nil {
		return false, projectError(err)
	}
	return advanced, nil
}
func runDomain(v model.TeamworkProjectRun) *d.ProjectRun {
	return &d.ProjectRun{ID: v.ID, ProjectID: v.ProjectID, OwnerUserID: v.OwnerUserID, OrganizationID: v.OrganizationID, CoordinatorWorkspaceID: v.CoordinatorWorkspaceID, CoordinatorSessionID: v.CoordinatorSessionID, RequestKey: v.RequestKey, RequestHash: v.RequestHash, RosterVersion: v.RosterVersion, State: v.State, Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}
func runRow(v *d.ProjectRun) *model.TeamworkProjectRun {
	return &model.TeamworkProjectRun{ID: v.ID, ProjectID: v.ProjectID, OwnerUserID: v.OwnerUserID, OrganizationID: v.OrganizationID, CoordinatorWorkspaceID: v.CoordinatorWorkspaceID, CoordinatorSessionID: v.CoordinatorSessionID, RequestKey: v.RequestKey, RequestHash: v.RequestHash, RosterVersion: v.RosterVersion, State: v.State, Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}
func (r *Repository) FindRunByKey(ctx context.Context, owner, key string) (*d.ProjectRun, error) {
	var row model.TeamworkProjectRun
	if e := dal.FromContext(ctx, r.db).Where("owner_user_id=? AND request_key=?", owner, key).Take(&row).Error; e != nil {
		return nil, projectError(e)
	}
	return runDomain(row), nil
}
func (r *Repository) GetRun(ctx context.Context, id string, lock bool) (*d.ProjectRun, error) {
	var row model.TeamworkProjectRun
	db := dal.FromContext(ctx, r.db)
	if lock {
		db = db.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if e := db.Where("id=?", id).Take(&row).Error; e != nil {
		return nil, projectError(e)
	}
	return runDomain(row), nil
}
func (r *Repository) CreateRun(ctx context.Context, v *d.ProjectRun, link *d.ProjectSessionLink) error {
	if e := dal.FromContext(ctx, r.db).Create(runRow(v)).Error; e != nil {
		return projectError(e)
	}
	return r.LinkSession(ctx, link)
}
func (r *Repository) RunsForProject(ctx context.Context, owner, project, after string, limit int) ([]d.ProjectRun, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	var rows []model.TeamworkProjectRun
	if e := dal.FromContext(ctx, r.db).Where("owner_user_id=? AND project_id=? AND id>?", owner, project, after).Order("id").Limit(limit).Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.ProjectRun, 0, len(rows))
	for _, row := range rows {
		out = append(out, *runDomain(row))
	}
	return out, nil
}
func (r *Repository) SaveRun(ctx context.Context, v *d.ProjectRun, expected int64) error {
	result := dal.FromContext(ctx, r.db).Model(&model.TeamworkProjectRun{}).Where("id=? AND version=?", v.ID, expected).Updates(map[string]any{"state": v.State, "version": expected + 1, "updated_at": v.UpdatedAt})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return d.ErrProjectConflict
	}
	v.Version = expected + 1
	return nil
}
func linkDomain(v model.TeamworkProjectSessionLink) *d.ProjectSessionLink {
	return &d.ProjectSessionLink{RunID: v.RunID, MemberID: v.MemberID, WorkspaceID: v.WorkspaceID, SessionID: v.SessionID, Role: v.Role, CallID: v.CallID, ParentSessionID: v.ParentSessionID, CreatedAt: v.CreatedAt}
}
func (r *Repository) LinkSession(ctx context.Context, v *d.ProjectSessionLink) error {
	if e := v.Validate(); e != nil {
		return e
	}
	previous, e := r.SessionLink(ctx, v.SessionID)
	if e == nil {
		if previous.RunID != v.RunID || previous.MemberID != v.MemberID || previous.WorkspaceID != v.WorkspaceID || previous.Role != v.Role || (v.Role != "member" && previous.CallID != v.CallID) || previous.ParentSessionID != v.ParentSessionID {
			return d.ErrProjectConflict
		}
		return nil
	} else if !errors.Is(e, d.ErrProjectNotFound) {
		return e
	}
	return projectError(dal.FromContext(ctx, r.db).Create(&model.TeamworkProjectSessionLink{RunID: v.RunID, MemberID: v.MemberID, WorkspaceID: v.WorkspaceID, SessionID: v.SessionID, Role: v.Role, CallID: v.CallID, ParentSessionID: v.ParentSessionID, CreatedAt: v.CreatedAt}).Error)
}
func (r *Repository) SessionLink(ctx context.Context, id string) (*d.ProjectSessionLink, error) {
	var row model.TeamworkProjectSessionLink
	if e := dal.FromContext(ctx, r.db).Where("session_id=?", id).Take(&row).Error; e != nil {
		return nil, projectError(e)
	}
	return linkDomain(row), nil
}
func (r *Repository) Links(ctx context.Context, run string) ([]d.ProjectSessionLink, error) {
	var rows []model.TeamworkProjectSessionLink
	if e := dal.FromContext(ctx, r.db).Where("run_id=?", run).Order("created_at,session_id").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.ProjectSessionLink, 0, len(rows))
	for _, row := range rows {
		out = append(out, *linkDomain(row))
	}
	return out, nil
}
func (r *Repository) FindInput(ctx context.Context, run, key string) (*d.ProjectInput, error) {
	var row model.TeamworkProjectInput
	if e := dal.FromContext(ctx, r.db).Where("run_id=? AND request_key=?", run, key).Take(&row).Error; e != nil {
		return nil, projectError(e)
	}
	return &d.ProjectInput{RunID: row.RunID, RequestKey: row.RequestKey, InputHash: row.InputHash, TaskID: row.TaskID, RosterVersion: row.RosterVersion, CreatedAt: row.CreatedAt}, nil
}
func (r *Repository) AddInput(ctx context.Context, v *d.ProjectInput) error {
	return projectError(dal.FromContext(ctx, r.db).Create(&model.TeamworkProjectInput{RunID: v.RunID, RequestKey: v.RequestKey, InputHash: v.InputHash, TaskID: v.TaskID, RosterVersion: v.RosterVersion, CreatedAt: v.CreatedAt}).Error)
}
func (r *Repository) Inputs(ctx context.Context, run string) ([]d.ProjectInput, error) {
	var rows []model.TeamworkProjectInput
	if e := dal.FromContext(ctx, r.db).Where("run_id=?", run).Order("created_at,task_id").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.ProjectInput, 0, len(rows))
	for _, v := range rows {
		out = append(out, d.ProjectInput{RunID: v.RunID, RequestKey: v.RequestKey, InputHash: v.InputHash, TaskID: v.TaskID, RosterVersion: v.RosterVersion, CreatedAt: v.CreatedAt})
	}
	return out, nil
}
