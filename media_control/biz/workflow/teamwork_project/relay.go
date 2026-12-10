package teamwork_project

import (
	"context"
	"errors"
	d "media_agent/media_control/biz/domain/teamwork"
	"time"
)

type ProjectPublisher interface {
	PublishProject(context.Context, string, string, string, string, int64, string) error
}
type Relay struct {
	Outbox    d.ProjectOutboxRepository
	Publisher ProjectPublisher
}

func (r *Relay) Flush(ctx context.Context, limit int) error {
	events, e := r.Outbox.PendingProjectEvents(ctx, limit)
	if e != nil {
		return e
	}
	for _, event := range events {
		if e = r.Publisher.PublishProject(ctx, event.ID, event.ProjectID, event.OrganizationID, event.CoordinatorWorkspaceID, event.Version, event.State); e != nil {
			return errors.Join(e, r.Outbox.ProjectEventFailed(ctx, event.ID, "gateway_project_delivery_failed", time.Now().UTC()))
		}
		if e = r.Outbox.ProjectEventDelivered(ctx, event.ID, time.Now().UTC()); e != nil {
			return e
		}
	}
	return nil
}
func (r *Relay) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		_ = r.Flush(ctx, 100)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
