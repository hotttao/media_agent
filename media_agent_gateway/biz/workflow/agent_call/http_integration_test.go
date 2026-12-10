package agent_call_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"media_agent/hertz_gen/config"
	"media_agent/media_agent_gateway/biz/dal"
	cr "media_agent/media_agent_gateway/biz/dal/repo/agent_call"
	sr "media_agent/media_agent_gateway/biz/dal/repo/agent_session"
	tr "media_agent/media_agent_gateway/biz/dal/repo/agent_task"
	catalogrepo "media_agent/media_agent_gateway/biz/dal/repo/mcp_catalog"
	d "media_agent/media_agent_gateway/biz/domain/agent_call"
	session "media_agent/media_agent_gateway/biz/service/agent_session"
	task "media_agent/media_agent_gateway/biz/service/agent_task"
	catalog "media_agent/media_agent_gateway/biz/service/mcp_catalog"
	"media_agent/media_agent_gateway/biz/shared/client"
	gateway "media_agent/media_agent_gateway/biz/workflow"
	flow "media_agent/media_agent_gateway/biz/workflow/agent_call"
	dispatch "media_agent/media_agent_gateway/biz/workflow/agent_task_dispatch"
)

type httpRuntimeFixture struct {
	mu                sync.Mutex
	turns             map[string]client.Turn
	messages          map[string][]client.Message
	requests          map[string][]client.AgentRequest
	paused            map[string]bool
	pauseOnSubmit     string
	receiptRuntimeURL string
	receipts          map[string]client.ToolResultReceipt
	submissions       int
}

func (f *httpRuntimeFixture) serve(w http.ResponseWriter, r *http.Request) {
	if f.receiptRuntimeURL != "" && strings.Contains(r.URL.Path, "/tool-result-receipts/") {
		// Two deliberately invalid scenarios remain fixture-driven; all others
		// query the actual Python Runtime API with its PostgreSQL receipt store.
		f.mu.Lock()
		var bad bool
		for token, proof := range f.receipts {
			if strings.HasSuffix(r.URL.Path, "/"+token) && proof.ResultRevision == 2 {
				bad = true
			}
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) > 5 {
			if _, ok := f.turns[parts[5]]; !ok {
				bad = true
			}
		}
		f.mu.Unlock()
		if !bad {
			target, _ := url.Parse(f.receiptRuntimeURL)
			httputil.NewSingleHostReverseProxy(target).ServeHTTP(w, r)
			return
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	w.Header().Set("Content-Type", "application/json")
	write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if len(parts) == 3 && r.Method == "POST" {
		var v client.RegisterRuntimeSessionInput
		_ = json.NewDecoder(r.Body).Decode(&v)
		write(client.RuntimeSession{SessionID: v.SessionID, ContextVersion: v.ContextVersion, Status: "active"})
		return
	}
	if len(parts) < 4 {
		w.WriteHeader(404)
		return
	}
	sid := parts[3]
	if len(parts) == 4 {
		state := "active"
		if f.paused[sid] {
			state = "paused"
		}
		write(client.RuntimeSession{SessionID: sid, Status: state})
		return
	}
	switch parts[4] {
	case "turns":
		if len(parts) == 5 && r.Method == "POST" {
			var v client.SubmitTurnInput
			_ = json.NewDecoder(r.Body).Decode(&v)
			for _, turn := range f.turns {
				if turn.SessionID == sid && turn.IdempotencyKey == v.IdempotencyKey {
					write(turn)
					return
				}
			}
			if f.pauseOnSubmit == sid {
				f.paused[sid] = true
				f.pauseOnSubmit = ""
			}
			if f.paused[sid] {
				w.WriteHeader(423)
				write(map[string]any{"detail": map[string]any{"code": "runtime_session_paused"}})
				return
			}
			turn := client.Turn{SessionID: sid, TurnID: uuid.NewString(), IdempotencyKey: v.IdempotencyKey, Status: "completed"}
			f.submissions++
			if v.Input["message"] == "needs input" {
				turn.Status = "running"
				f.requests[turn.TurnID] = []client.AgentRequest{{RequestID: "request-1", SessionID: sid, TurnID: turn.TurnID, Status: "pending", RequestType: "input", Payload: json.RawMessage(`{"question":"which file?"}`)}}
			}
			f.turns[turn.TurnID] = turn
			f.messages[turn.TurnID] = []client.Message{{MessageID: uuid.NewString(), SessionID: sid, TurnID: turn.TurnID, Role: "assistant", Sequence: 1, ContentRef: json.RawMessage(`{"text":"exact invocation output"}`)}}
			write(turn)
			return
		}
		if len(parts) >= 6 {
			turn, ok := f.turns[parts[5]]
			if !ok || turn.SessionID != sid {
				w.WriteHeader(404)
				return
			}
			if len(parts) == 8 && parts[6] == "tool-result-receipts" {
				if proof, ok := f.receipts[parts[7]]; ok {
					write(proof)
					return
				}
				state := "pending"
				if turn.Status != "running" && turn.Status != "queued" {
					state = "closed"
				}
				write(client.ToolResultReceipt{Status: state, ReceiptID: parts[7], ParentSessionID: sid, ParentTurnID: turn.TurnID})
				return
			}
			if len(parts) == 7 && parts[6] == "interrupt" {
				turn.Status = "interrupted"
				f.turns[turn.TurnID] = turn
				write(map[string]bool{"interrupted": true})
				return
			}
			if len(parts) == 9 && parts[8] == "resolve" {
				turn.Status = "completed"
				f.turns[turn.TurnID] = turn
				requests := f.requests[turn.TurnID]
				requests[0].Status = "resolved"
				f.requests[turn.TurnID] = requests
				write(requests[0])
				return
			}
			write(turn)
			return
		}
	case "submissions":
		for _, turn := range f.turns {
			if turn.SessionID == sid && turn.IdempotencyKey == parts[5] {
				write(turn)
				return
			}
		}
		w.WriteHeader(404)
		return
	case "requests":
		write(f.requests[r.URL.Query().Get("turn_id")])
		return
	case "messages":
		if r.URL.Query().Get("turn_id") == "" {
			w.WriteHeader(400)
			return
		}
		if r.URL.Query().Get("after_sequence") != "0" {
			write([]client.Message{})
			return
		}
		write(f.messages[r.URL.Query().Get("turn_id")])
		return
	}
	w.WriteHeader(404)
}

type fixedCallIdentity struct{ scope gateway.MCPContext }

func (f fixedCallIdentity) Authorize(context.Context, gateway.MCPCredentials) (gateway.MCPContext, error) {
	return f.scope, nil
}
func TestHTTPMCPNeedsInputPauseRecoveryAndQueuedCancel(t *testing.T) {
	dsn := os.Getenv("MEDIA_GATEWAY_CALL_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated Gateway PostgreSQL required")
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
	owner := uuid.NewString()
	ctx := context.Background()
	tx := dal.NewTxRunner(db)
	sessions, tasks, calls := sr.New(db), tr.New(db), cr.New(db)
	t.Cleanup(func() {
		scope := "SELECT id FROM media_agent_gateway.agent_calls WHERE owner_user_id=?"
		db.Exec("DELETE FROM media_agent_gateway.agent_call_deliveries WHERE call_id IN("+scope+")", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_call_results WHERE call_id IN("+scope+")", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_call_executions WHERE call_id IN("+scope+")", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_calls WHERE owner_user_id=?", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_task_outbox WHERE aggregate_id IN(SELECT id FROM media_agent_gateway.agent_tasks WHERE requested_by=?)", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_tasks WHERE requested_by=?", owner)
		db.Exec("DELETE FROM media_agent_gateway.agent_sessions WHERE user_id=?", owner)
	})
	ss := session.New(sessions, contexts{})
	ts := task.New(tasks, tasks, tx, sessions, nil, nil)
	w := &flow.Workflow{Calls: calls, Sessions: ss, Registrations: sessions, Tasks: ts, Authority: authority{Owner: owner}, Tx: tx}
	fixture := &httpRuntimeFixture{turns: map[string]client.Turn{}, messages: map[string][]client.Message{}, requests: map[string][]client.AgentRequest{}, paused: map[string]bool{}}
	remote := httptest.NewServer(http.HandlerFunc(fixture.serve))
	defer remote.Close()
	runtime := &client.HTTPRuntime{BaseURL: remote.URL, HTTP: remote.Client()}
	registry := client.Registry{"fixture": runtime}
	dispatcher := dispatch.NewDispatcher(tasks, tasks, tx, ss, registry)
	reconciler := &flow.Reconciler{Workflow: w, Runtimes: registry}
	parent, e := ss.Create(ctx, owner, uuid.NewString(), "parent", "")
	if e != nil {
		t.Fatal(e)
	}
	caller := flow.Caller{UserID: owner, OrganizationID: "org", WorkspaceID: parent.WorkspaceID, SessionID: parent.ID}
	g := gateway.NewMCPGateway(fixedCallIdentity{gateway.MCPContext{Kind: "managed_agent", UserID: owner, OrganizationID: "org", WorkspaceID: parent.WorkspaceID, SessionID: parent.ID}}, catalog.New(catalogrepo.New(db), tx, nil), nil, nil, nil, nil).WithAgentCalls(w)
	args, _ := json.Marshal(map[string]any{"name": "platform__call_agent", "arguments": map[string]any{"target_workspace_id": uuid.NewString(), "prompt": "compute", "request_key": "http-call", "background": true}})
	raw, handled, e := g.Call(ctx, gateway.MCPCredentials{}, "tools/call", args)
	if e != nil || !handled {
		t.Fatal("MCP invocation rejected", e)
	}
	var response struct {
		Structured map[string]any `json:"structuredContent"`
	}
	if e = json.Unmarshal(raw, &response); e != nil {
		t.Fatal(e)
	}
	id, _ := response.Structured["call_id"].(string)
	call, e := w.Get(ctx, caller, id)
	if e != nil {
		t.Fatal(e)
	}
	if e = dispatcher.Process(ctx, "agent_task.dispatch", call.InitialTaskID); e != nil {
		t.Fatal(e)
	}
	fixture.mu.Lock()
	fixture.pauseOnSubmit = parent.ID
	fixture.mu.Unlock()
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	deliveries, e := calls.Deliveries(ctx, id)
	if e != nil || len(deliveries) != 1 {
		t.Fatal(e)
	}
	delivery := deliveries[0]
	if e = dispatcher.Process(ctx, "agent_task.dispatch", delivery.ParentTaskID); e == nil {
		t.Fatal("pause race was not observed")
	}
	parentTask, e := ts.Get(ctx, delivery.ParentTaskID, owner)
	if e != nil || parentTask.Status != "retry_wait" {
		t.Fatal("pause became permanent failure", parentTask, e)
	}
	fixture.mu.Lock()
	fixture.paused[parent.ID] = false
	fixture.mu.Unlock()
	db.Exec("UPDATE media_agent_gateway.agent_tasks SET updated_at=? WHERE id=?", time.Now().Add(-time.Minute), delivery.ParentTaskID)
	if e = dispatcher.Reconcile(ctx, 100); e != nil {
		t.Fatal("durable recovery after queue attempt", e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	deliveries, e = calls.Deliveries(ctx, id)
	if e != nil || deliveries[0].Status != "delivered" {
		t.Fatal("delivery did not recover", e)
	}
	fixture.mu.Lock()
	before := fixture.submissions
	fixture.mu.Unlock()
	if e = dispatcher.Process(ctx, "agent_task.dispatch", delivery.ParentTaskID); e != nil {
		t.Fatal(e)
	}
	fixture.mu.Lock()
	after := fixture.submissions
	fixture.mu.Unlock()
	if after != before {
		t.Fatal("duplicate accepted input")
	}
	waiting, e := w.Create(ctx, caller, d.Request{TargetWorkspaceID: uuid.NewString(), Prompt: "needs input", RequestKey: "question", DeliveryPolicy: "poll"})
	if e != nil {
		t.Fatal(e)
	}
	if e = dispatcher.Process(ctx, "agent_task.dispatch", waiting.InitialTaskID); e != nil {
		t.Fatal(e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	waiting, e = w.Get(ctx, caller, waiting.ID)
	if e != nil || waiting.Phase != d.WaitingInput || waiting.ResultRevision != 1 {
		t.Fatal("needs_input was lost", waiting, e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	results, _ := calls.Results(ctx, waiting.ID)
	if len(results) != 1 {
		t.Fatal("duplicate input notification")
	}
	childTask, _ := ts.Get(ctx, waiting.InitialTaskID, owner)
	if _, e = runtime.ResolveAgentRequest(ctx, waiting.ChildSessionID, childTask.TurnID, "request-1", map[string]any{"value": "spec.md"}); e != nil {
		t.Fatal(e)
	}
	if e = dispatcher.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	waiting, e = w.Get(ctx, caller, waiting.ID)
	if e != nil || waiting.Phase != d.Completed || waiting.ResultRevision != 2 {
		t.Fatal("input resume not settled", waiting, e)
	}
	cancelled, e := w.Create(ctx, caller, d.Request{TargetWorkspaceID: uuid.NewString(), Prompt: "do not execute", RequestKey: "cancel", DeliveryPolicy: "poll"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = w.Cancel(ctx, caller, cancelled.ID); e != nil {
		t.Fatal(e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	cancelled, e = w.Get(ctx, caller, cancelled.ID)
	if e != nil || cancelled.Phase != d.Cancelled {
		t.Fatal("unsubmitted cancellation not settled", cancelled, e)
	}
	running, e := w.Create(ctx, caller, d.Request{TargetWorkspaceID: uuid.NewString(), Prompt: "needs input", RequestKey: "cancel-running", DeliveryPolicy: "poll"})
	if e != nil {
		t.Fatal(e)
	}
	if e = dispatcher.Process(ctx, "agent_task.dispatch", running.InitialTaskID); e != nil {
		t.Fatal(e)
	}
	if _, e = w.Cancel(ctx, caller, running.ID); e != nil {
		t.Fatal(e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	pending, e := w.Get(ctx, caller, running.ID)
	if e != nil || pending.Phase != d.Settling {
		t.Fatal("unacknowledged cancellation became terminal", pending, e)
	}
	if e = dispatcher.Process(ctx, "agent_task.cancel", running.InitialTaskID); e != nil {
		t.Fatal(e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	pending, e = w.Get(ctx, caller, running.ID)
	if e != nil || pending.Phase != d.Cancelled {
		t.Fatal("confirmed cancellation did not settle", pending, e)
	}

	body, _ := io.ReadAll(strings.NewReader(string(raw)))
	if strings.Contains(string(body), "api_key") {
		t.Fatal("MCP response leaked runtime credentials")
	}
}
