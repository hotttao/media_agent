package agent_task

import (
	"context"
	"media_agent/media_agent_gateway/biz/dal"
	"media_agent/media_agent_gateway/biz/dal/model"
	d "media_agent/media_agent_gateway/biz/domain/agent_task"
	"time"
)

// Only inputs without a durable remote submission intent may be cancelled by
// project configuration. An accepted or uncertain Turn keeps its lifecycle.
func (r *Repository) CancelStaleProject(ctx context.Context, project string, version int64, state string, now time.Time) ([]d.Task, error) {
	var rows []model.AgentTask
	e := dal.FromContext(ctx, r.db).Raw(`UPDATE media_agent_gateway.agent_tasks AS t
 SET status='cancelled',error_code='teamwork_project_changed',error_message='',finished_at=?,updated_at=?
 WHERE COALESCE(t.submission_started,false)=false AND COALESCE(t.turn_id,'')=''
 AND t.status IN('queued','retry_wait','running') AND (
 (t.source='teamwork_chat' AND EXISTS(SELECT 1 FROM media_agent_gateway.teamwork_project_inputs i
 JOIN media_agent_gateway.teamwork_project_runs r ON r.id=i.run_id
 WHERE i.task_id=t.id AND r.project_id=? AND (i.roster_version<? OR ?<>'active')))
 OR(t.source='agent_call' AND EXISTS(SELECT 1 FROM media_agent_gateway.agent_calls c
 JOIN media_agent_gateway.teamwork_project_runs r ON r.id=c.project_run_id
 WHERE c.initial_task_id=t.id::text AND r.project_id=? AND (c.project_roster_version<? OR ?<>'active')))) RETURNING t.*`, now, now, project, version, state, project, version, state).Scan(&rows).Error
	if e != nil {
		return nil, e
	}
	out := make([]d.Task, 0, len(rows))
	for _, v := range rows {
		out = append(out, *toDomain(v))
	}
	return out, nil
}

func (r *Repository) CancelBeforeSubmission(ctx context.Context, id, code string, now time.Time) (*d.Task, error) {
	var rows []model.AgentTask
	e := dal.FromContext(ctx, r.db).Raw(`UPDATE media_agent_gateway.agent_tasks SET status='cancelled',error_code=?,error_message='',finished_at=?,updated_at=?
 WHERE id=? AND status IN('queued','retry_wait','running') AND COALESCE(submission_started,false)=false AND COALESCE(turn_id,'')='' RETURNING *`, code, now, now, id).Scan(&rows).Error
	if e != nil {
		return nil, e
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return toDomain(rows[0]), nil
}
