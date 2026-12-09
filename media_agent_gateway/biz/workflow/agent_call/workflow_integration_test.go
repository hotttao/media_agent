package agent_call_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"media_agent/hertz_gen/config"
	"media_agent/media_agent_gateway/biz/dal"
	callsrepo "media_agent/media_agent_gateway/biz/dal/repo/agent_call"
	sessionsrepo "media_agent/media_agent_gateway/biz/dal/repo/agent_session"
	tasksrepo "media_agent/media_agent_gateway/biz/dal/repo/agent_task"
	d "media_agent/media_agent_gateway/biz/domain/agent_call"
	sessionsvc "media_agent/media_agent_gateway/biz/service/agent_session"
	tasksvc "media_agent/media_agent_gateway/biz/service/agent_task"
	"media_agent/media_agent_gateway/biz/shared/client"
	flow "media_agent/media_agent_gateway/biz/workflow/agent_call"
	dispatch "media_agent/media_agent_gateway/biz/workflow/agent_task_dispatch"
)

type contexts struct{}

func (contexts) Default(context.Context, string) (sessionsvc.AgentContext, error) {
	return sessionsvc.AgentContext{}, errors.New("unused")
}
func (contexts) Resolve(_ context.Context, owner, workspace, _ string) (sessionsvc.AgentContext, error) {
	return sessionsvc.AgentContext{WorkspaceID: workspace, AgentID: workspace, AgentConfigID: workspace, AgentType: "fixture", ContextVersion: 1}, nil
}

type authority struct{ Owner string }

func (a authority) ResolveAgentIdentity(_ context.Context, id string) (client.AgentIdentity, error) {
	return client.AgentIdentity{ConfigurationID: id, WorkspaceID: id, OwnerUserID: a.Owner, OrganizationID: "org", OwnerAuthorized: true}, nil
}

type runtime struct {
	client.Runtime
	mu          sync.Mutex
	turns       map[string]*client.Turn
	messages    map[string][]client.Message
	submissions int
}

func (r *runtime) RegisterRuntimeSession(_ context.Context, in client.RegisterRuntimeSessionInput) (*client.RuntimeSession, error) {
	return &client.RuntimeSession{SessionID: in.SessionID, ContextVersion: in.ContextVersion, Status: "active"}, nil
}
func (r *runtime) GetRuntimeSession(_ context.Context, id string) (*client.RuntimeSession, error) {
	return &client.RuntimeSession{SessionID: id, Status: "active"}, nil
}
func (r *runtime) SubmitTurn(_ context.Context, in client.SubmitTurnInput) (*client.Turn, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range r.turns {
		if v.SessionID == in.SessionID && v.IdempotencyKey == in.IdempotencyKey {
			x := *v
			return &x, nil
		}
	}
	v := &client.Turn{SessionID: in.SessionID, TurnID: uuid.NewString(), IdempotencyKey: in.IdempotencyKey, Status: "queued"}
	r.turns[v.TurnID] = v
	r.submissions++
	x := *v
	return &x, nil
}
func (r *runtime) GetTurn(_ context.Context, s, id string) (*client.Turn, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.turns[id]
	if v == nil || v.SessionID != s {
		return nil, errors.New("missing turn")
	}
	x := *v
	return &x, nil
}
func (r *runtime) ListAgentRequests(context.Context, string, string) ([]client.AgentRequest, error) {
	return nil, nil
}
func (r *runtime) ListTurnMessages(_ context.Context, s, id string, after int64) ([]client.Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []client.Message
	for _, v := range r.messages[id] {
		if v.SessionID == s && v.Sequence > after {
			out = append(out, v)
		}
	}
	return out, nil
}
func (r *runtime) complete(t *testing.T, taskID, body string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range r.turns {
		if v.IdempotencyKey == taskID {
			v.Status = "completed"
			raw, _ := json.Marshal(map[string]any{"text": body})
			r.messages[v.TurnID] = []client.Message{{MessageID: uuid.NewString(), SessionID: v.SessionID, TurnID: v.TurnID, Role: "assistant", Sequence: 1, ContentRef: raw}}
			return
		}
	}
	t.Fatal("task not submitted", taskID)
}

func TestPostgresInvocationAtomicityNestedSummaryAndDeliveryRecovery(t *testing.T) {
	dsn := os.Getenv("MEDIA_GATEWAY_CALL_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	cfg := &config.DatabaseConfig{Enabled: true, Driver: "postgres", Dsn: dsn, MigrateOnStart: true}
	if e := dal.Migrate("../../../migrations", cfg); e != nil {
		t.Fatal(e)
	}
	db, e := dal.NewDB(cfg)
	if e != nil {
		t.Fatal(e)
	}
	sql, _ := db.DB()
	defer sql.Close()
	owner := "call-test-" + uuid.NewString()
	ctx := context.Background()
	tx := dal.NewTxRunner(db)
	ss := sessionsrepo.New(db)
	ts := tasksrepo.New(db)
	cs := callsrepo.New(db)
	sessionService := sessionsvc.New(ss, contexts{})
	taskService := tasksvc.New(ts, ts, tx, ss, nil, nil)
	w := &flow.Workflow{Calls: cs, Sessions: sessionService, Registrations: ss, Tasks: taskService, Authority: authority{Owner: owner}, Tx: tx}
	rt := &runtime{turns: map[string]*client.Turn{}, messages: map[string][]client.Message{}}
	dispatcher := dispatch.NewDispatcher(ts, ts, tx, sessionService, client.Registry{"fixture": rt})
	reconciler := &flow.Reconciler{Workflow: w, Runtimes: client.Registry{"fixture": rt}}
	root, e := sessionService.Create(ctx, owner, uuid.NewString(), "root", "")
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		scope := "SELECT id FROM media_agent_gateway.agent_calls WHERE owner_user_id=?"
		db.Exec("DELETE FROM media_agent_gateway.agent_call_deliveries WHERE call_id IN ("+scope+")", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_call_results WHERE call_id IN ("+scope+")", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_call_executions WHERE call_id IN ("+scope+")", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_calls WHERE owner_user_id=?", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_task_outbox WHERE aggregate_id IN (SELECT id FROM media_agent_gateway.agent_tasks WHERE requested_by=?)", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_tasks WHERE requested_by=?", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_sessions WHERE user_id=?", owner)
	}()
	caller := flow.Caller{UserID: owner, OrganizationID: "org", WorkspaceID: root.WorkspaceID, SessionID: root.ID}
	request := d.Request{TargetWorkspaceID: uuid.NewString(), Prompt: "research", RequestKey: "k", DeliveryPolicy: "automatic"}
	first, e := w.Create(ctx, caller, request)
	if e != nil {
		t.Fatal(e)
	}
	duplicate, e := w.Create(ctx, caller, request)
	if e != nil || duplicate.ID != first.ID {
		t.Fatal("retry duplicated invocation", duplicate, e)
	}
	changed := request
	changed.Prompt = "changed"
	if _, e = w.Create(ctx, caller, changed); !errors.Is(e, d.ErrConflict) {
		t.Fatal("changed retry accepted", e)
	}
	var sessionCount int64
	db.Table("media_agent_gateway.agent_sessions").Count(&sessionCount)
	if sessionCount != 2 {
		t.Fatal("orphan registration on retry", sessionCount)
	}
	foreign := caller
	foreign.OrganizationID = "other"
	if _, e = w.Get(ctx, foreign, first.ID); !errors.Is(e, d.ErrForbidden) {
		t.Fatal("cross-org result read", e)
	}
	if e = dispatcher.Process(ctx, "agent_task.dispatch", first.InitialTaskID); e != nil {
		t.Fatal(e)
	}
	nestedCaller := flow.Caller{UserID: owner, OrganizationID: "org", WorkspaceID: first.TargetWorkspaceID, SessionID: first.ChildSessionID}
	nested, e := w.Create(ctx, nestedCaller, d.Request{TargetWorkspaceID: uuid.NewString(), Prompt: "detail", RequestKey: "nested", DeliveryPolicy: "automatic"})
	if e != nil {
		t.Fatal(e)
	}
	if nested.ParentCallID != first.ID {
		t.Fatal("missing invocation ancestry")
	}
	if e = dispatcher.Process(ctx, "agent_task.dispatch", nested.InitialTaskID); e != nil {
		t.Fatal(e)
	}
	rt.complete(t, first.InitialTaskID, "initial draft")
	rt.complete(t, nested.InitialTaskID, "child detail")
	if e = dispatcher.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	current, e := cs.Get(ctx, first.ID)
	if e != nil || d.Terminal(current.Phase) {
		t.Fatal("parent finished before descendant summary", current, e)
	}
	deliveries, e := cs.Deliveries(ctx, nested.ID)
	if e != nil || len(deliveries) != 1 {
		t.Fatal(deliveries, e)
	}
	delivery := deliveries[0]
	if e = dispatcher.Process(ctx, "agent_task.dispatch", delivery.ParentTaskID); e != nil {
		t.Fatal(e)
	}
	// A new reconciler instance recovers from durable state after acceptance.
	recovered := &flow.Reconciler{Workflow: w, Runtimes: client.Registry{"fixture": rt}}
	if e = recovered.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	if e = dispatcher.Process(ctx, "agent_task.dispatch", delivery.ParentTaskID); e != nil {
		t.Fatal(e)
	}
	if rt.submissions != 3 {
		t.Fatal("duplicate parent input", rt.submissions)
	}
	rt.complete(t, delivery.ParentTaskID, "final summary from nested result")
	if e = dispatcher.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	if e = recovered.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	current, e = w.Get(ctx, caller, first.ID)
	if e != nil || current.Phase != d.Completed {
		t.Fatal(current, e)
	}
	var result struct {
		Summary string `json:"summary"`
		TurnID  string `json:"turn_id"`
	}
	if e = json.Unmarshal([]byte(current.ResultJSON), &result); e != nil {
		t.Fatal(e)
	}
	if result.Summary == "" || result.Summary == "initial draft" {
		t.Fatal("wrong final execution", result)
	}
	linked, e := cs.Executions(ctx, first.ID)
	if e != nil || len(linked) != 2 {
		t.Fatal(linked, e)
	}
	last, e := taskService.Get(ctx, linked[1].TaskID, owner)
	if e != nil || result.TurnID != last.TurnID {
		t.Fatal("result not pinned to summary turn", result, last, e)
	}
	// Exact results remain immutable when a Session receives later turns.
	snapshot := current.ResultJSON
	time.Sleep(time.Millisecond)
	if e = recovered.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	current, e = w.Get(ctx, caller, first.ID)
	if e != nil || current.ResultJSON != snapshot {
		t.Fatal("result changed after settlement", e)
	}
}
