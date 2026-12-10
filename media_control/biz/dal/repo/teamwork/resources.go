package teamwork

import (
	"context"
	"media_agent/media_control/biz/dal"
	"media_agent/media_control/biz/dal/model"
	d "media_agent/media_control/biz/domain/teamwork"
	"time"
)

var _ d.ResourceRepository = (*Repository)(nil)

func (r *Repository) ResourceProjects(ctx context.Context, after string, limit int) ([]d.Project, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	var rows []model.TeamworkProject
	if e := dal.FromContext(ctx, r.db).Where("shared_enabled=true AND state<>'deleted' AND id>?", after).Order("id").Limit(limit).Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.Project, 0, len(rows))
	for _, row := range rows {
		out = append(out, *projectDomain(row))
	}
	return out, nil
}
func (r *Repository) SaveResources(ctx context.Context, p *d.Project, version, resourceVersion int64) error {
	result := dal.FromContext(ctx, r.db).Model(&model.TeamworkProject{}).Where("id=? AND version=? AND resource_version=?", p.ID, version, resourceVersion).Updates(map[string]any{"shared_binding_id": p.SharedBindingID, "resource_state": p.ResourceState, "resource_error_code": p.ResourceErrorCode, "resource_version": resourceVersion + 1, "updated_at": time.Now().UTC()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return d.ErrConflict
	}
	p.ResourceVersion = resourceVersion + 1
	return nil
}
func (r *Repository) SetMemberMount(ctx context.Context, project, member, previous, mount string) error {
	result := dal.FromContext(ctx, r.db).Model(&model.TeamworkProjectMember{}).Where("project_id=? AND id=? AND state='active' AND mount_consent=true AND mount_id=?", project, member, previous).Updates(map[string]any{"mount_id": mount, "updated_at": time.Now().UTC()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return d.ErrConflict
	}
	return nil
}
