package teamwork_project_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"media_agent/hertz_gen/config"
	"media_agent/media_agent_gateway/biz/dal"
	callrepo "media_agent/media_agent_gateway/biz/dal/repo/agent_call"
	sessionrepo "media_agent/media_agent_gateway/biz/dal/repo/agent_session"
	taskrepo "media_agent/media_agent_gateway/biz/dal/repo/agent_task"
	runrepo "media_agent/media_agent_gateway/biz/dal/repo/teamwork_runtime"
	calls "media_agent/media_agent_gateway/biz/domain/agent_call"
	tasks "media_agent/media_agent_gateway/biz/domain/agent_task"
	d "media_agent/media_agent_gateway/biz/domain/teamwork_runtime"
	sessionservice "media_agent/media_agent_gateway/biz/service/agent_session"
	taskservice "media_agent/media_agent_gateway/biz/service/agent_task"
	"media_agent/media_agent_gateway/biz/shared/client"
	callflow "media_agent/media_agent_gateway/biz/workflow/agent_call"
	dispatch "media_agent/media_agent_gateway/biz/workflow/agent_task_dispatch"
	flow "media_agent/media_agent_gateway/biz/workflow/teamwork_project"
)

type projectAuthority struct{ owner string }

func (a projectAuthority) ResolveAgentIdentity(_ context.Context, config string) (client.AgentIdentity, error) {
	return client.AgentIdentity{ConfigurationID: config, WorkspaceID: strings.TrimPrefix(config, "config-"), OwnerUserID: a.owner, OrganizationID: "org", OwnerAuthorized: true}, nil
}

type noInvoke struct{}

func (noInvoke) ResolveInvocation(context.Context, string, string, string) (client.InvocationDecision, error) {
	return client.InvocationDecision{}, nil
}
func (noInvoke) WorkspaceActive(context.Context, string) (bool, error) { return true, nil }

type rejectLinks struct{ d.ProjectRepository }

func (rejectLinks) LinkSession(context.Context, *d.ProjectSessionLink) error {
	return errors.New("injected member link failure")
}

type gatedProjectControl struct {
	flow.Control
	read    chan struct{}
	release chan struct{}
}

func (g gatedProjectControl) Current(ctx context.Context, actor, id string) (client.TeamworkProject, error) {
	p, e := g.Control.Current(ctx, actor, id)
	close(g.read)
	select {
	case <-g.release:
		return p, e
	case <-ctx.Done():
		return client.TeamworkProject{}, ctx.Err()
	}
}

type projectRuntime struct {
	client.Runtime
	mu        sync.Mutex
	submitted int
	last      *client.Turn
	before    func()
}

func (r *projectRuntime) RegisterRuntimeSession(_ context.Context, in client.RegisterRuntimeSessionInput) (*client.RuntimeSession, error) {
	return &client.RuntimeSession{SessionID: in.SessionID, ContextVersion: in.ContextVersion, Status: "active"}, nil
}
func (r *projectRuntime) SubmitTurn(_ context.Context, in client.SubmitTurnInput) (*client.Turn, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.before != nil {
		r.before()
	}
	r.submitted++
	r.last = &client.Turn{SessionID: in.SessionID, TurnID: uuid.NewString(), IdempotencyKey: in.IdempotencyKey, Status: "running"}
	return r.last, nil
}

func TestPostgresTrustedProjectCallsAndSubmissionFence(t *testing.T) {
	dsn := os.Getenv("MEDIA_GATEWAY_CALL_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated Gateway PostgreSQL required")
	}
	cfg := &config.DatabaseConfig{Enabled: true, Driver: "postgres", Dsn: dsn, MigrateOnStart: true}
	if e := dal.Migrate("../../../migrations", cfg); e != nil {
		t.Fatal(e)
	}
	db, e := dal.NewDB(cfg)
	if e != nil {
		t.Fatal(e)
	}
	pool, _ := db.DB()
	defer pool.Close()
	ctx := context.Background()
	owner, project, workspace, target := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	member := uuid.NewString()
	defer func() {
		statements := []string{
			"DELETE FROM media_agent_gateway.teamwork_project_inputs WHERE run_id IN(SELECT id FROM media_agent_gateway.teamwork_project_runs WHERE owner_user_id=?)",
			"DELETE FROM media_agent_gateway.teamwork_project_session_links WHERE run_id IN(SELECT id FROM media_agent_gateway.teamwork_project_runs WHERE owner_user_id=?)",
			"DELETE FROM media_agent_gateway.agent_call_deliveries WHERE call_id IN(SELECT id FROM media_agent_gateway.agent_calls WHERE owner_user_id=?)",
			"DELETE FROM media_agent_gateway.agent_call_results WHERE call_id IN(SELECT id FROM media_agent_gateway.agent_calls WHERE owner_user_id=?)",
			"DELETE FROM media_agent_gateway.agent_call_executions WHERE call_id IN(SELECT id FROM media_agent_gateway.agent_calls WHERE owner_user_id=?)",
			"DELETE FROM media_agent_gateway.agent_calls WHERE owner_user_id=?",
			"DELETE FROM media_agent_gateway.teamwork_project_runs WHERE owner_user_id=?",
			"DELETE FROM media_agent_gateway.agent_task_outbox WHERE aggregate_id IN(SELECT id FROM media_agent_gateway.agent_tasks WHERE requested_by=?)",
			"DELETE FROM media_agent_gateway.agent_tasks WHERE requested_by=?",
			"DELETE FROM media_agent_gateway.agent_sessions WHERE user_id=?",
		}
		for _, sql := range statements {
			if e := db.Exec(sql, owner).Error; e != nil {
				t.Error(e)
			}
		}
		db.Exec("DELETE FROM media_agent_gateway.teamwork_project_inbox WHERE project_id=?", project)
		db.Exec("DELETE FROM media_agent_gateway.teamwork_project_admissions WHERE project_id=?", project)
	}()
	source := &controlFixture{value: client.TeamworkProject{ID: project, OwnerUserID: owner, OrganizationID: "org", CoordinatorWorkspaceID: workspace, Name: "team", Description: "private brief", State: "active", Version: 1, Members: []client.TeamworkMember{{ID: uuid.NewString(), WorkspaceID: workspace, OwnerUserID: owner}, {ID: member, WorkspaceID: target, OwnerUserID: owner}}}}
	remote := httptest.NewServer(source)
	defer remote.Close()
	ssrepo, tsrepo, csrepo, store := sessionrepo.New(db), taskrepo.New(db), callrepo.New(db), runrepo.New(db)
	tx := dal.NewTxRunner(db)
	ss := sessionservice.New(ssrepo, contexts{})
	ts := taskservice.New(tsrepo, tsrepo, tx, ssrepo, nil, nil)
	w := &flow.Workflow{Store: store, Control: client.TeamworkControl{BaseURL: remote.URL, ServiceToken: "control-fixture"}, Sessions: ss, Registrations: ssrepo, Tasks: ts, Tx: tx, Cancellations: tsrepo, TaskOutbox: tsrepo, TaskFacts: tsrepo, CallFacts: csrepo, Markers: tsrepo}
	cf := &callflow.Workflow{ProjectCalls: w, Calls: csrepo, Sessions: ss, Registrations: ssrepo, Tasks: ts, Authority: projectAuthority{owner}, Tx: tx}
	run, e := w.Create(ctx, flow.CreateCommand{Actor: owner, ProjectID: project, RequestKey: "root"})
	if e != nil {
		t.Fatal(e)
	}
	root, e := w.Chat(ctx, flow.ChatCommand{Actor: owner, RunID: run.ID, RequestKey: "root", Message: "coordinate"})
	if e != nil {
		t.Fatal(e)
	}
	rt := &projectRuntime{}
	dispatcher := dispatch.NewDispatcher(tsrepo, tsrepo, tx, ss, client.Registry{"fixture": rt}).WithSubmissionAdmission(w)
	if e = dispatcher.Process(ctx, "agent_task.dispatch", root.ID); e != nil {
		t.Fatal(e)
	}
	root, e = tsrepo.Get(ctx, root.ID)
	if e != nil || !root.SubmissionStarted || root.TurnID == "" {
		t.Fatal(root, e)
	}
	caller := callflow.Caller{UserID: owner, OrganizationID: "org", WorkspaceID: workspace, SessionID: run.CoordinatorSessionID, TaskID: root.ID, TurnID: root.TurnID}
	trusted, e := w.ContextForTurn(ctx, caller)
	if e != nil || trusted == nil || trusted.Run.ID != run.ID || trusted.Project.Description != "private brief" {
		t.Fatal(trusted, e)
	}
	unproven := caller
	unproven.TaskID = ""
	if v, e := w.ContextForTurn(ctx, unproven); e != nil || v != nil {
		t.Fatal("session alone inherited project", v, e)
	}
	wrong := caller
	wrong.TurnID = uuid.NewString()
	if _, e = w.ContextForTurn(ctx, wrong); !errors.Is(e, d.ErrProjectForbidden) {
		t.Fatal("wrong Turn inherited project", e)
	}
	ordinary, e := ts.Create(ctx, taskservice.CreateCommand{Owner: owner, WorkspaceID: workspace, SessionID: run.CoordinatorSessionID, Source: "user", SourceResourceID: uuid.NewString(), IdempotencyKey: "user", InputJSON: `{"message":"ordinary"}`})
	if e != nil {
		t.Fatal(e)
	}
	unproven.TaskID = ordinary.ID
	if v, e := w.ContextForTurn(ctx, unproven); e != nil || v != nil {
		t.Fatal("ordinary task inherited project", v, e)
	}
	request := calls.Request{TargetWorkspaceID: target, Prompt: "research", RequestKey: "member", DeliveryPolicy: "automatic"}
	denied := *cf
	denied.Invocations = noInvoke{}
	if _, e = denied.Create(ctx, caller, request); !errors.Is(e, calls.ErrForbidden) {
		t.Fatal("roster replaced invoke authorization", e)
	}
	brokenProject := *w
	brokenProject.Store = rejectLinks{store}
	broken := *cf
	broken.ProjectCalls = &brokenProject
	if _, e = broken.Create(ctx, caller, request); e == nil {
		t.Fatal("link transaction failure ignored")
	}
	var count int64
	db.Table("media_agent_gateway.agent_calls").Where("owner_user_id=?", owner).Count(&count)
	if count != 0 {
		t.Fatal("Call survived failed member link", count)
	}
	call, e := cf.Create(ctx, caller, request)
	if e != nil || call.ProjectRunID != run.ID || call.ProjectMemberID != member || call.ProjectRosterVersion != 1 {
		t.Fatal(call, e)
	}
	_, links, e := w.Get(ctx, owner, run.ID)
	if e != nil || len(links) != 2 {
		t.Fatal(links, e)
	}
	if v, e := cf.Create(ctx, caller, request); e != nil || v.ID != call.ID {
		t.Fatal("call retry duplicated link", v, e)
	}
	timeline, _, e := w.Timeline(ctx, owner, run.ID, "", 1)
	if e != nil || len(timeline) != 1 || timeline[0].CallID != call.ID {
		t.Fatal(timeline, e)
	}
	if _, _, e = w.Timeline(ctx, uuid.NewString(), run.ID, "", 100); !errors.Is(e, d.ErrProjectForbidden) {
		t.Fatal("foreign timeline read allowed", e)
	}
	// Runtime is reached only after a durable project-serialized submission marker.
	rt.before = func() {
		task, e := tsrepo.Get(ctx, call.InitialTaskID)
		if e != nil || !task.SubmissionStarted {
			t.Error("submit preceded marker", e)
		}
	}
	if e = dispatcher.Process(ctx, "agent_task.dispatch", call.InitialTaskID); e != nil {
		t.Fatal(e)
	}
	rt.before = nil
	queued, e := cf.Create(ctx, caller, calls.Request{TargetWorkspaceID: target, Prompt: "queued", RequestKey: "queued"})
	if e != nil {
		t.Fatal(e)
	}
	// Run closure can commit while the remote admission read is in flight.
	// The last local fence then cancels the unsubmitted task, without a Runtime call.
	raceRun, e := w.Create(ctx, flow.CreateCommand{Actor: owner, ProjectID: project, RequestKey: "race-run"})
	if e != nil {
		t.Fatal(e)
	}
	raceTask, e := w.Chat(ctx, flow.ChatCommand{Actor: owner, RunID: raceRun.ID, RequestKey: "race-input", Message: "must not submit after close"})
	if e != nil {
		t.Fatal(e)
	}
	gate := gatedProjectControl{Control: w.Control, read: make(chan struct{}), release: make(chan struct{})}
	gated := *w
	gated.Control = gate
	raceDispatcher := dispatch.NewDispatcher(tsrepo, tsrepo, tx, ss, client.Registry{"fixture": rt}).WithSubmissionAdmission(&gated)
	result := make(chan error, 1)
	go func() { result <- raceDispatcher.Process(ctx, "agent_task.dispatch", raceTask.ID) }()
	select {
	case <-gate.read:
	case <-time.After(5 * time.Second):
		t.Fatal("admission did not reach remote read")
	}
	if _, e = w.Close(ctx, owner, raceRun.ID, raceRun.Version); e != nil {
		close(gate.release)
		t.Fatal(e)
	}
	close(gate.release)
	select {
	case e = <-result:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("admission deadlocked")
	}
	raced, e := tsrepo.Get(ctx, raceTask.ID)
	if e != nil || raced.Status != tasks.StatusCancelled || raced.SubmissionStarted {
		t.Fatal("closed Run submitted stale snapshot", raced, e)
	}
	// Resource recovery is retryable and never fabricates an accepted submission.
	source.mu.Lock()
	source.value.SharedEnabled = true
	source.value.ResourceState = "degraded"
	source.mu.Unlock()
	if e = dispatcher.Process(ctx, "agent_task.dispatch", queued.InitialTaskID); !errors.Is(e, d.ErrProjectNotReady) {
		t.Fatal("degraded share admitted Call", e)
	}
	task, e := tsrepo.Get(ctx, queued.InitialTaskID)
	if e != nil || task.SubmissionStarted || task.Status != tasks.StatusRetryWait {
		t.Fatal(task, e)
	}
	source.mu.Lock()
	source.value.SharedEnabled = false
	source.value.ResourceState = ""
	source.value.Version = 2
	source.value.Members = source.value.Members[:1]
	source.mu.Unlock()
	// No event delivery is needed for final admission to discover removal.
	if e = dispatcher.Process(ctx, "agent_task.dispatch", queued.InitialTaskID); e != nil {
		t.Fatal(e)
	}
	task, e = tsrepo.Get(ctx, queued.InitialTaskID)
	if e != nil || task.Status != tasks.StatusCancelled || task.SubmissionStarted {
		t.Fatal("removed member submitted", task, e)
	}
	if rt.submitted != 2 {
		t.Fatal("denied work reached Runtime", rt.submitted)
	}
	// Accepted child remains accepted under deletion; queued ordinary work is unrelated.
	source.mu.Lock()
	source.value.State = "deleting"
	source.value.Version = 3
	source.mu.Unlock()
	if _, _, e = w.Apply(ctx, d.ProjectEvent{ID: uuid.NewString(), ProjectID: project, OrganizationID: "org", CoordinatorWorkspaceID: workspace, Version: 3, State: "deleting"}); e != nil {
		t.Fatal(e)
	}
	task, e = tsrepo.Get(ctx, call.InitialTaskID)
	if e != nil || task.Status != tasks.StatusWaitingTurn {
		t.Fatal("deletion cancelled accepted Call", task, e)
	}
	if _, e = w.ContextForTurn(ctx, caller); !errors.Is(e, d.ErrProjectForbidden) {
		t.Fatal("deleted project context remained usable", e)
	}
	// Existing result continuations bypass new project admission and preserve delivery.
	continuation, e := ts.Create(ctx, taskservice.CreateCommand{Internal: true, Owner: owner, WorkspaceID: workspace, SessionID: run.CoordinatorSessionID, Source: "agent_call_result", SourceResourceID: uuid.NewString(), IdempotencyKey: "result", InputJSON: `{"message":"result"}`})
	if e != nil {
		t.Fatal(e)
	}
	if e = dispatcher.Process(ctx, "agent_task.dispatch", continuation.ID); e != nil {
		t.Fatal("accepted delivery blocked by deletion", e)
	}
	if rt.submitted != 3 {
		t.Fatal("result continuation not submitted", rt.submitted)
	}
}
