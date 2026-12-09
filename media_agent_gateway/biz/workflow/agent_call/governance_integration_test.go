package agent_call_test

import (
	"context"
	"errors"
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
	"os"
	"testing"
)

type invocationAuthority struct {
	privateTarget                  string
	owner, root, initiator, target string
	allowed                        bool
	inactive                       string
}

func (a *invocationAuthority) ResolveInvocation(_ context.Context, user, root, target string) (client.InvocationDecision, error) {
	if target == a.privateTarget {
		return client.InvocationDecision{Allowed: true, TargetWorkspaceID: target, ExecutionUserID: a.initiator, OrganizationID: "org", GrantID: "owner", GrantRevision: 1}, nil
	}
	return client.InvocationDecision{Allowed: a.allowed && user == a.initiator && root == a.root && target == a.target, ExecutionUserID: a.owner, TargetWorkspaceID: target, OrganizationID: "org", GrantID: "explicit-grant", GrantRevision: 1}, nil
}
func (a *invocationAuthority) WorkspaceActive(_ context.Context, id string) (bool, error) {
	return id != a.inactive, nil
}
func (a *invocationAuthority) ValidateInvocation(ctx context.Context, user, root, target, owner, grant string, revision int64) error {
	v, e := a.ResolveInvocation(ctx, user, root, target)
	if e != nil {
		return e
	}
	if !v.Allowed || v.ExecutionUserID != owner || grant != v.GrantID || revision != v.GrantRevision {
		return errors.New("delegation revoked")
	}
	return nil
}
func TestPostgresCrossUserPrincipalsAndRevocation(t *testing.T) {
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
	t.Cleanup(func() { _ = sql.Close() })
	ctx := context.Background()
	origin, execution := uuid.NewString(), uuid.NewString()
	target := uuid.NewString()
	tx := dal.NewTxRunner(db)
	ss, ts, cs := sessionsrepo.New(db), tasksrepo.New(db), callsrepo.New(db)
	a := &invocationAuthority{owner: execution, initiator: origin, target: target, allowed: true}
	sessions := sessionsvc.New(ss, contexts{}).WithInvocationGuard(a)
	tasks := tasksvc.New(ts, ts, tx, ss, nil, nil)
	root, e := sessions.Create(ctx, origin, uuid.NewString(), "root", "")
	if e != nil {
		t.Fatal(e)
	}
	a.root = root.WorkspaceID
	t.Cleanup(func() {
		for _, table := range []string{"agent_call_deliveries", "agent_call_results", "agent_call_executions"} {
			db.Exec("DELETE FROM media_agent_gateway."+table+" WHERE call_id IN(SELECT id FROM media_agent_gateway.agent_calls WHERE initiator_user_id=?)", origin)
		}
		db.Exec("DELETE FROM media_agent_gateway.agent_calls WHERE initiator_user_id=?", origin)
		db.Exec("DELETE FROM media_agent_gateway.workspace_call_fences WHERE workspace_id=?", target)
		db.Exec("DELETE FROM media_agent_gateway.agent_task_outbox WHERE aggregate_id IN(SELECT id FROM media_agent_gateway.agent_tasks WHERE requested_by IN (?,?))", origin, execution)
		db.Exec("DELETE FROM media_agent_gateway.agent_tasks WHERE requested_by IN (?,?)", origin, execution)
		db.Exec("DELETE FROM media_agent_gateway.agent_sessions WHERE user_id IN (?,?)", origin, execution)
	})
	w := &flow.Workflow{Invocations: a, Calls: cs, Sessions: sessions, Registrations: ss, Tasks: tasks, Authority: authority{Owner: execution}, Tx: tx}
	caller := flow.Caller{UserID: origin, OrganizationID: "org", WorkspaceID: root.WorkspaceID, SessionID: root.ID}
	call, e := w.Create(ctx, caller, d.Request{TargetWorkspaceID: target, Prompt: "delegated", RequestKey: "grant", DeliveryPolicy: "automatic"})
	if e != nil {
		t.Fatal(e)
	}
	if call.OwnerUserID != origin || call.InitiatorUserID != origin || call.ExecutionOwner() != execution {
		t.Fatal("principal boundary lost", call)
	}
	child, e := ss.GetOwned(ctx, call.ChildSessionID, execution)
	if e != nil || child.InitiatorUserID != origin || child.RootCallerWorkspaceID != root.WorkspaceID {
		t.Fatal("delegation provenance missing", e)
	}
	if _, e = ss.GetOwned(ctx, call.ChildSessionID, origin); e == nil {
		t.Fatal("caller gained direct target Session access")
	}
	if _, e = tasks.Get(ctx, call.InitialTaskID, origin); e == nil {
		t.Fatal("caller gained direct execution Task access")
	}
	rt := &runtime{turns: map[string]*client.Turn{}, messages: map[string][]client.Message{}}
	dispatcher := dispatch.NewDispatcher(ts, ts, tx, sessions, client.Registry{"fixture": rt})
	r := &flow.Reconciler{Workflow: w, Runtimes: client.Registry{"fixture": rt}}
	if e = dispatcher.Process(ctx, "agent_task.dispatch", call.InitialTaskID); e != nil {
		t.Fatal(e)
	}
	a.privateTarget = uuid.NewString()
	if _, e = w.Create(ctx, flow.Caller{UserID: execution, OrganizationID: "org", WorkspaceID: target, SessionID: child.ID}, d.Request{TargetWorkspaceID: a.privateTarget, Prompt: "read origin private agent", RequestKey: "origin-private"}); !errors.Is(e, d.ErrForbidden) {
		t.Fatal("foreign delegate borrowed originator's implicit owner permission", e)
	}
	rt.complete(t, call.InitialTaskID, "delegated result")
	if e = dispatcher.Process(ctx, "agent_task.dispatch", call.InitialTaskID); e != nil {
		t.Fatal(e)
	}
	if e = r.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	final, e := w.Get(ctx, caller, call.ID)
	if e != nil || final.Phase != d.Completed {
		t.Fatal("foreign execution did not settle", e)
	}
	deliveries, e := cs.Deliveries(ctx, call.ID)
	if e != nil || len(deliveries) != 1 {
		t.Fatal(e)
	}
	if _, e = tasks.Get(ctx, deliveries[0].ParentTaskID, origin); e != nil {
		t.Fatal("delivery did not return to original parent", e)
	}
	pending, e := w.Create(ctx, caller, d.Request{TargetWorkspaceID: target, Prompt: "cancel on revoke", RequestKey: "pending", DeliveryPolicy: "poll"})
	if e != nil {
		t.Fatal(e)
	}
	a.allowed = false
	// Claiming a task whose credentials are revoked must not count as SubmitTurn.
	if e = dispatcher.Process(ctx, "agent_task.dispatch", pending.InitialTaskID); e == nil {
		t.Fatal("revoked credentials were accepted by dispatcher")
	}
	claimed, e := tasks.Get(ctx, pending.InitialTaskID, execution)
	if e != nil || claimed.Attempt == 0 || claimed.SubmissionStarted {
		t.Fatal("claim/submission boundary lost", e)
	}
	if e = r.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	cancelled, e := w.Get(ctx, caller, pending.ID)
	if e != nil || cancelled.Phase != d.Cancelled {
		t.Fatal("grant revocation did not cancel queued execution", cancelled, e)
	}
	if _, e = sessions.RuntimeContext(ctx, child, ""); e == nil {
		t.Fatal("revoked invocation received runtime credentials")
	}
	if _, e = w.Create(ctx, caller, d.Request{TargetWorkspaceID: target, Prompt: "revoked", RequestKey: "revoked"}); e == nil {
		t.Fatal("revoked grant admitted new call")
	}
	// Quiescence is private and refuses to cancel a still-active Workspace.
	if _, e = r.QuiesceWorkspace(ctx, target); e == nil {
		t.Fatal("active workspace accepted lifecycle cancellation")
	}
	a.inactive = target
	if done, e := r.QuiesceWorkspace(ctx, target); e != nil || !done {
		t.Fatal("settled workspace did not quiesce", e)
	}
	// A stale remote decision must not cross the locally committed lifecycle fence.
	a.inactive = ""
	a.allowed = true
	if _, e = w.Create(ctx, caller, d.Request{TargetWorkspaceID: target, Prompt: "stale admission", RequestKey: "after-fence"}); !errors.Is(e, d.ErrForbidden) {
		t.Fatal("stale authorization crossed the workspace admission fence", e)
	}

}
