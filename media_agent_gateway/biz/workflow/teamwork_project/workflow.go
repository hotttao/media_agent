package teamwork_project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	sessions "media_agent/media_agent_gateway/biz/domain/agent_session"
	tasks "media_agent/media_agent_gateway/biz/domain/agent_task"
	d "media_agent/media_agent_gateway/biz/domain/teamwork_runtime"
	taskservice "media_agent/media_agent_gateway/biz/service/agent_task"
	"media_agent/media_agent_gateway/biz/shared/client"
	"strings"
	"time"
)

type TxRunner interface {
	RunInTx(context.Context, func(context.Context) error) error
}
type Control interface {
	Current(context.Context, string, string) (client.TeamworkProject, error)
	Inspect(context.Context, string, string) (client.TeamworkProject, error)
}
type Sessions interface {
	Prepare(context.Context, string, string, string, string) (*sessions.Session, error)
	Authorize(context.Context, string, string) (*sessions.Session, error)
}
type Tasks interface {
	Create(context.Context, taskservice.CreateCommand) (*tasks.Task, error)
	Get(context.Context, string, string) (*tasks.Task, error)
}
type ProjectTaskCancellation interface {
	CancelStaleProject(context.Context, string, int64, string, time.Time) ([]tasks.Task, error)
}
type Workflow struct {
	Markers       tasks.SubmissionMarkerRepository
	TaskFacts     TaskFacts
	CallFacts     CallFacts
	Cancellations ProjectTaskCancellation
	TaskOutbox    tasks.OutboxRepository
	Store         d.ProjectRepository
	Control       Control
	Sessions      Sessions
	Registrations sessions.Repository
	Tasks         Tasks
	Tx            TxRunner
}
type CreateCommand struct{ Actor, ProjectID, RequestKey, SessionID, Title string }
type ChatCommand struct{ Actor, RunID, RequestKey, Message string }

func hash(fields ...string) string {
	raw, _ := json.Marshal(fields)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func commandError(e error) error {
	if errors.Is(e, client.ErrTeamworkControlForbidden) {
		return d.ErrProjectForbidden
	}
	return e
}
func (w *Workflow) inspect(ctx context.Context, actor, project string) (client.TeamworkProject, error) {
	p, e := w.Control.Inspect(ctx, actor, project)
	if e != nil {
		return p, commandError(e)
	}
	if actor == "" || p.OwnerUserID != actor || p.ID != project {
		return p, d.ErrProjectForbidden
	}
	return p, nil
}
func snapshotEvent(p client.TeamworkProject) d.ProjectEvent {
	return d.ProjectEvent{ID: uuid.NewSHA1(uuid.NameSpaceURL, []byte("teamwork-snapshot:"+p.ID+":"+hash(p.ID, p.State, jsonNumber(p.Version)))).String(), ProjectID: p.ID, OrganizationID: p.OrganizationID, CoordinatorWorkspaceID: p.CoordinatorWorkspaceID, Version: p.Version, State: p.State}
}
func jsonNumber(v int64) string { b, _ := json.Marshal(v); return string(b) }
func (w *Workflow) allowSnapshot(ctx context.Context, p client.TeamworkProject) error {
	if _, _, e := w.applyEvent(ctx, snapshotEvent(p)); e != nil {
		return e
	}
	current, e := w.Store.ProjectAdmission(ctx, p.ID)
	if e != nil {
		return e
	}
	if current.State != "active" || current.Version != p.Version || current.OrganizationID != p.OrganizationID || current.CoordinatorWorkspaceID != p.CoordinatorWorkspaceID {
		return d.ErrProjectConflict
	}
	return nil
}
func (w *Workflow) Create(ctx context.Context, c CreateCommand) (*d.ProjectRun, error) {
	c.RequestKey = strings.TrimSpace(c.RequestKey)
	c.Title = strings.TrimSpace(c.Title)
	if e := d.ValidateRunKey(c.ProjectID, c.RequestKey); e != nil {
		return nil, e
	}
	if len(c.Title) > 500 {
		return nil, d.ErrProjectInvalid
	}
	if c.SessionID != "" {
		if _, e := uuid.Parse(c.SessionID); e != nil {
			return nil, d.ErrProjectInvalid
		}
	}
	if _, e := w.inspect(ctx, c.Actor, c.ProjectID); e != nil {
		return nil, e
	}
	requestHash := hash(c.ProjectID, c.SessionID, c.Title)
	if existing, e := w.Store.FindRunByKey(ctx, c.Actor, c.RequestKey); e == nil {
		return sameRun(existing, requestHash)
	} else if !errors.Is(e, d.ErrProjectNotFound) {
		return nil, e
	}
	p, e := w.Control.Current(ctx, c.Actor, c.ProjectID)
	if e != nil {
		return nil, commandError(e)
	}
	if p.SharedEnabled && p.ResourceState != "ready" {
		return nil, d.ErrProjectNotReady
	}
	coordinator := ""
	for _, m := range p.Members {
		if m.WorkspaceID == p.CoordinatorWorkspaceID && m.OwnerUserID == c.Actor {
			coordinator = m.ID
			break
		}
	}
	if coordinator == "" {
		return nil, d.ErrProjectForbidden
	}
	var session *sessions.Session
	if c.SessionID != "" {
		session, e = w.Sessions.Authorize(ctx, c.SessionID, c.Actor)
	} else {
		title := c.Title
		if title == "" {
			title = "Teamwork: " + p.Name
		}
		session, e = w.Sessions.Prepare(ctx, c.Actor, p.CoordinatorWorkspaceID, title, "")
	}
	if e != nil {
		return nil, e
	}
	if session.WorkspaceID != p.CoordinatorWorkspaceID || session.UserID != c.Actor || session.Status != sessions.StatusActive && session.Status != sessions.StatusStarting {
		return nil, d.ErrProjectForbidden
	}
	now := time.Now().UTC()
	run := &d.ProjectRun{ID: uuid.NewString(), ProjectID: p.ID, OrganizationID: p.OrganizationID, OwnerUserID: c.Actor, CoordinatorWorkspaceID: p.CoordinatorWorkspaceID, CoordinatorSessionID: session.ID, RequestKey: c.RequestKey, RequestHash: requestHash, RosterVersion: p.Version, State: "active", Version: 1, CreatedAt: now, UpdatedAt: now}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.Store.LockProject(tx, p.ID); e != nil {
			return e
		}
		if e := w.allowSnapshot(tx, p); e != nil {
			return e
		}
		if found, e := w.Store.FindRunByKey(tx, c.Actor, c.RequestKey); e == nil {
			matched, e := sameRun(found, requestHash)
			if e == nil {
				run = matched
			}
			return e
		} else if !errors.Is(e, d.ErrProjectNotFound) {
			return e
		}
		if c.SessionID == "" {
			if e := w.Registrations.CreateSession(tx, session); e != nil {
				return e
			}
		}
		return w.Store.CreateRun(tx, run, &d.ProjectSessionLink{RunID: run.ID, MemberID: coordinator, WorkspaceID: p.CoordinatorWorkspaceID, SessionID: session.ID, Role: "coordinator", CreatedAt: now})
	})
	if errors.Is(e, d.ErrProjectConflict) {
		if existing, findErr := w.Store.FindRunByKey(ctx, c.Actor, c.RequestKey); findErr == nil {
			return sameRun(existing, requestHash)
		}
	}
	return run, e
}
func sameRun(v *d.ProjectRun, hash string) (*d.ProjectRun, error) {
	if v.RequestHash != hash {
		return nil, d.ErrProjectConflict
	}
	return v, nil
}
func (w *Workflow) Get(ctx context.Context, actor, id string) (*d.ProjectRun, []d.ProjectSessionLink, error) {
	run, e := w.Store.GetRun(ctx, id, false)
	if e != nil {
		return nil, nil, e
	}
	if run.OwnerUserID != actor {
		return nil, nil, d.ErrProjectForbidden
	}
	if _, e = w.inspect(ctx, actor, run.ProjectID); e != nil {
		return nil, nil, e
	}
	links, e := w.Store.Links(ctx, run.ID)
	return run, links, e
}
func (w *Workflow) List(ctx context.Context, actor, project, after string, limit int) ([]d.ProjectRun, error) {
	if _, e := w.inspect(ctx, actor, project); e != nil {
		return nil, e
	}
	return w.Store.RunsForProject(ctx, actor, project, after, limit)
}
func (w *Workflow) Close(ctx context.Context, actor, id string, expected int64) (*d.ProjectRun, error) {
	run, _, e := w.Get(ctx, actor, id)
	if e != nil {
		return nil, e
	}
	if run.State == "closed" {
		return run, nil
	}
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		current, e := w.Store.GetRun(tx, id, true)
		if e != nil {
			return e
		}
		if current.Version != expected {
			return d.ErrProjectConflict
		}
		current.State = "closed"
		current.UpdatedAt = time.Now().UTC()
		if e = w.Store.SaveRun(tx, current, expected); e != nil {
			return e
		}
		run = current
		return nil
	})
	return run, e
}

// Chat persists the exact user input key/hash alongside its existing AgentTask
// and Outbox. HTTP delivery and model completion do not share a lifecycle.
func (w *Workflow) Chat(ctx context.Context, c ChatCommand) (*tasks.Task, error) {
	c.RequestKey = strings.TrimSpace(c.RequestKey)
	if strings.TrimSpace(c.Message) == "" || len(c.Message) > 256<<10 {
		return nil, d.ErrProjectInvalid
	}
	if e := d.ValidateRunKey(c.RunID, c.RequestKey); e != nil {
		return nil, e
	}
	run, _, e := w.Get(ctx, c.Actor, c.RunID)
	if e != nil {
		return nil, e
	}
	inputHash := hash(c.Message)
	if existing, e := w.Store.FindInput(ctx, run.ID, c.RequestKey); e == nil {
		if existing.InputHash != inputHash {
			return nil, d.ErrProjectConflict
		}
		return w.Tasks.Get(ctx, existing.TaskID, c.Actor)
	} else if !errors.Is(e, d.ErrProjectNotFound) {
		return nil, e
	}
	p, e := w.Control.Current(ctx, c.Actor, run.ProjectID)
	if e != nil {
		return nil, commandError(e)
	}
	if p.SharedEnabled && p.ResourceState != "ready" {
		return nil, d.ErrProjectNotReady
	}
	if p.CoordinatorWorkspaceID != run.CoordinatorWorkspaceID || p.OrganizationID != run.OrganizationID {
		return nil, d.ErrProjectForbidden
	}
	input, _ := json.Marshal(map[string]any{"message": c.Message})
	var created *tasks.Task
	e = w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.Store.LockProject(tx, p.ID); e != nil {
			return e
		}
		if e := w.allowSnapshot(tx, p); e != nil {
			return e
		}
		current, e := w.Store.GetRun(tx, run.ID, true)
		if e != nil {
			return e
		}
		if current.State != "active" {
			return d.ErrProjectForbidden
		}
		if existing, e := w.Store.FindInput(tx, run.ID, c.RequestKey); e == nil {
			if existing.InputHash != inputHash {
				return d.ErrProjectConflict
			}
			created, e = w.Tasks.Get(tx, existing.TaskID, c.Actor)
			return e
		} else if !errors.Is(e, d.ErrProjectNotFound) {
			return e
		}
		created, e = w.Tasks.Create(tx, taskservice.CreateCommand{Internal: true, Owner: c.Actor, WorkspaceID: run.CoordinatorWorkspaceID, SessionID: run.CoordinatorSessionID, Source: "teamwork_chat", SourceResourceID: run.ID, IdempotencyKey: c.RequestKey, InputJSON: string(input)})
		if e != nil {
			return e
		}
		return w.Store.AddInput(tx, &d.ProjectInput{RunID: run.ID, RequestKey: c.RequestKey, InputHash: inputHash, TaskID: created.ID, RosterVersion: p.Version, CreatedAt: time.Now().UTC()})
	})
	return created, e
}

func (w *Workflow) ProjectSessions(ctx context.Context, actor, project, after string, limit int) ([]d.ProjectSessionLink, string, error) {
	if limit < 1 {
		limit = 100
	}
	if limit > 200 {
		limit = 200
	}
	runs, e := w.List(ctx, actor, project, after, limit)
	if e != nil {
		return nil, "", e
	}
	out := []d.ProjectSessionLink{}
	for _, run := range runs {
		links, e := w.Store.Links(ctx, run.ID)
		if e != nil {
			return nil, "", e
		}
		out = append(out, links...)
	}
	next := ""
	if len(runs) == limit {
		next = runs[len(runs)-1].ID
	}
	return out, next, nil
}
