package teamwork_project

import (
	"context"
	"encoding/json"
	"errors"
	tasks "media_agent/media_agent_gateway/biz/domain/agent_task"
	d "media_agent/media_agent_gateway/biz/domain/teamwork_runtime"
	"media_agent/media_agent_gateway/biz/shared/client"
	"time"
)

type taskCanceller interface {
	CancelBeforeSubmission(context.Context, string, string, time.Time) (*tasks.Task, error)
}

// BeginSubmission is the last local fence before Runtime SubmitTurn. Remote
// authorization is read outside the tx, then serialized with Project events and
// the durable submission marker. Already recorded submission intents continue.
func (w *Workflow) BeginSubmission(ctx context.Context, task *tasks.Task) error {
	if w.Markers == nil || w.TaskFacts == nil {
		return d.ErrProjectInvalid
	}
	current, e := w.TaskFacts.Get(ctx, task.ID)
	if e != nil {
		return e
	}
	if tasks.IsTerminal(current.Status) {
		return tasks.ErrCancelled
	}
	if current.SubmissionStarted || current.TurnID != "" {
		return w.Markers.MarkSubmissionStarted(ctx, current.ID)
	}
	runID, requiredVersion, member, target, executionOwner := "", int64(0), "", "", ""
	switch current.Source {
	case "teamwork_chat":
		runID = current.SourceResourceID
		input, e := w.Store.FindInput(ctx, runID, current.IdempotencyKey)
		if e != nil {
			return e
		}
		if input.TaskID != current.ID {
			return d.ErrProjectForbidden
		}
		requiredVersion = input.RosterVersion
	case "agent_call":
		if w.CallFacts == nil {
			return d.ErrProjectInvalid
		}
		call, e := w.CallFacts.Get(ctx, current.SourceResourceID)
		if e != nil {
			return e
		}
		if call.ProjectRunID == "" {
			return w.Markers.MarkSubmissionStarted(ctx, current.ID)
		}
		if call.InitialTaskID != current.ID {
			return d.ErrProjectForbidden
		}
		runID = call.ProjectRunID
		requiredVersion = call.ProjectRosterVersion
		member = call.ProjectMemberID
		target = call.TargetWorkspaceID
		executionOwner = call.ExecutionOwner()
	default:
		// Result continuations keep the Call's already accepted delivery contract.
		return w.Markers.MarkSubmissionStarted(ctx, current.ID)
	}
	run, e := w.Store.GetRun(ctx, runID, false)
	if e != nil {
		return e
	}
	p, e := w.Control.Current(ctx, run.OwnerUserID, run.ProjectID)
	denied := errors.Is(e, client.ErrTeamworkControlForbidden)
	if e != nil && !denied {
		return e
	}
	var cancelled bool
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.Store.LockProject(tx, run.ProjectID); e != nil {
			return e
		}
		latest, e := w.TaskFacts.Get(tx, current.ID)
		if e != nil {
			return e
		}
		if tasks.IsTerminal(latest.Status) {
			cancelled = true
			return nil
		}
		if latest.SubmissionStarted || latest.TurnID != "" {
			return w.Markers.MarkSubmissionStarted(tx, latest.ID)
		}
		liveRun, e := w.Store.GetRun(tx, run.ID, true)
		if e != nil {
			return e
		}
		if denied || liveRun.State != "active" {
			cancelled = true
			return w.cancelUnsubmitted(tx, latest, "teamwork_admission_denied")
		}
		if p.ID != run.ProjectID || p.OrganizationID != run.OrganizationID || p.CoordinatorWorkspaceID != run.CoordinatorWorkspaceID || p.OwnerUserID != run.OwnerUserID {
			return d.ErrProjectForbidden
		}
		if e = w.allowSnapshot(tx, p); e != nil {
			return e
		}
		// Snapshot advancement may already have cancelled this old queued input.
		latest, e = w.TaskFacts.Get(tx, current.ID)
		if e != nil {
			return e
		}
		if tasks.IsTerminal(latest.Status) {
			cancelled = true
			return nil
		}
		if p.Version != requiredVersion {
			cancelled = true
			return w.cancelUnsubmitted(tx, latest, "teamwork_project_changed")
		}
		if member != "" {
			allowed := false
			for _, m := range p.Members {
				if m.ID == member && m.WorkspaceID == target && m.OwnerUserID == executionOwner {
					allowed = true
					break
				}
			}
			if !allowed {
				cancelled = true
				return w.cancelUnsubmitted(tx, latest, "teamwork_member_removed")
			}
		} else if current.RequestedBy != run.OwnerUserID || current.SessionID != run.CoordinatorSessionID || current.WorkspaceID != run.CoordinatorWorkspaceID {
			return d.ErrProjectForbidden
		}
		if p.SharedEnabled && p.ResourceState != "ready" {
			return d.ErrProjectNotReady
		}
		return w.Markers.MarkSubmissionStarted(tx, current.ID)
	})
	if e != nil {
		return e
	}
	if cancelled {
		return tasks.ErrCancelled
	}
	return nil
}
func (w *Workflow) cancelUnsubmitted(ctx context.Context, t *tasks.Task, code string) error {
	store, ok := w.Cancellations.(taskCanceller)
	if !ok || w.TaskOutbox == nil {
		return d.ErrProjectInvalid
	}
	now := time.Now().UTC()
	cancelled, e := store.CancelBeforeSubmission(ctx, t.ID, code, now)
	if e != nil {
		return e
	}
	if cancelled == nil {
		return nil
	}
	payload, _ := json.Marshal(map[string]any{"task_id": t.ID, "status": "cancelled", "reason": code})
	return w.TaskOutbox.Enqueue(ctx, &tasks.OutboxEvent{AggregateID: t.ID, EventType: "agent_task.cancelled", PayloadJSON: string(payload), AvailableAt: now, CreatedAt: now, UpdatedAt: now})
}
