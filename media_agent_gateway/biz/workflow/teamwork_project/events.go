package teamwork_project

import (
	"context"
	"encoding/json"
	tasks "media_agent/media_agent_gateway/biz/domain/agent_task"
	d "media_agent/media_agent_gateway/biz/domain/teamwork_runtime"
	"time"
)

func (w *Workflow) Apply(ctx context.Context, event d.ProjectEvent) (bool, int, error) {
	var advanced bool
	var count int
	e := w.Tx.RunInTx(ctx, func(tx context.Context) error { var e error; advanced, count, e = w.applyEvent(tx, event); return e })
	return advanced, count, e
}
func (w *Workflow) applyEvent(ctx context.Context, event d.ProjectEvent) (bool, int, error) {
	now := time.Now().UTC()
	advanced, e := w.Store.ApplyProjectEvent(ctx, event, now)
	if e != nil {
		return false, 0, e
	}
	if !advanced {
		return false, 0, nil
	}
	if w.Cancellations == nil || w.TaskOutbox == nil {
		return false, 0, d.ErrProjectInvalid
	}
	cancelled, e := w.Cancellations.CancelStaleProject(ctx, event.ProjectID, event.Version, event.State, now)
	if e != nil {
		return false, 0, e
	}
	for _, task := range cancelled {
		raw, _ := json.Marshal(map[string]any{"task_id": task.ID, "status": "cancelled", "reason": "teamwork_project_changed"})
		if e = w.TaskOutbox.Enqueue(ctx, &tasks.OutboxEvent{AggregateID: task.ID, EventType: "agent_task.cancelled", PayloadJSON: string(raw), AvailableAt: now, CreatedAt: now, UpdatedAt: now}); e != nil {
			return false, 0, e
		}
	}
	return true, len(cancelled), nil
}
