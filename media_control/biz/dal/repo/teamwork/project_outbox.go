package teamwork

import (
	"context"
	"gorm.io/gorm"
	"media_agent/media_control/biz/dal"
	"media_agent/media_control/biz/dal/model"
	d "media_agent/media_control/biz/domain/teamwork"
	"time"
)

func (r *Repository) PendingProjectEvents(ctx context.Context, limit int) ([]d.ProjectChange, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	var rows []model.TeamworkProjectOutbox
	e := dal.FromContext(ctx, r.db).Table("teamwork_project_outbox o").Select("o.*").Where("o.delivered_at IS NULL AND o.available_at<=?", time.Now().UTC()).Where("NOT EXISTS(SELECT 1 FROM teamwork_project_outbox old WHERE old.project_id=o.project_id AND old.delivered_at IS NULL AND old.project_version<o.project_version)").Order("o.created_at,o.id").Limit(limit).Find(&rows).Error
	if e != nil {
		return nil, e
	}
	out := make([]d.ProjectChange, 0, len(rows))
	for _, v := range rows {
		out = append(out, d.ProjectChange{ID: v.ID, ProjectID: v.ProjectID, OrganizationID: v.OrganizationID, CoordinatorWorkspaceID: v.CoordinatorWorkspaceID, Version: v.ProjectVersion, State: v.State, Attempts: v.Attempts, AvailableAt: v.AvailableAt, CreatedAt: v.CreatedAt})
	}
	return out, nil
}
func (r *Repository) ProjectEventDelivered(ctx context.Context, id string, now time.Time) error {
	return dal.FromContext(ctx, r.db).Model(&model.TeamworkProjectOutbox{}).Where("id=? AND delivered_at IS NULL", id).Updates(map[string]any{"delivered_at": now, "last_error": ""}).Error
}
func (r *Repository) ProjectEventFailed(ctx context.Context, id, message string, now time.Time) error {
	return dal.FromContext(ctx, r.db).Model(&model.TeamworkProjectOutbox{}).Where("id=? AND delivered_at IS NULL", id).Updates(map[string]any{"attempts": gorm.Expr("attempts+1"), "available_at": now.Add(time.Second), "last_error": message}).Error
}
