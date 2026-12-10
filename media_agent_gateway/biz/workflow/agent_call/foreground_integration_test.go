package agent_call_test

import (
	"bytes"
	"context"
	"io"

	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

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

func TestForegroundDurableConsumptionAndAutomaticFallback(t *testing.T) {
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
		db.Exec("DELETE FROM media_agent_gateway.agent_call_foreground_claims WHERE call_id IN("+scope+")", owner)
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

	fixture.receipts = map[string]client.ToolResultReceipt{}
	realURL := os.Getenv("MEDIA_AGENT_RECEIPT_RUNTIME_URL")
	fixture.receiptRuntimeURL = realURL
	fixturePost := func(path string, body any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(body)
		response, e := http.Post(realURL+path, "application/json", bytes.NewReader(raw))
		if e != nil {
			t.Fatal(e)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		if response.StatusCode != 200 {
			t.Fatalf("fixture %s: %s", path, data)
		}
		var out map[string]any
		if e = json.Unmarshal(data, &out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	for _, mode := range []string{"recorded", "needs_input", "lost_response", "waiting_closed", "timeout", "wrong_proof", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			if realURL != "" && (mode == "wrong_proof" || mode == "unavailable") {
				t.Skip("negative protocol cases run in the HTTP fixture variant")
			}
			turnID := uuid.NewString()
			if realURL != "" && mode != "wrong_proof" && mode != "unavailable" {
				created := fixturePost("/fixture/parent", map[string]any{"session_id": parent.ID, "request_key": mode})
				turnID = created["turn_id"].(string)
			}
			fixture.mu.Lock()
			fixture.turns[turnID] = client.Turn{TurnID: turnID, SessionID: parent.ID, Status: "running"}
			fixture.mu.Unlock()
			caller := flow.Caller{UserID: owner, OrganizationID: "org", WorkspaceID: parent.WorkspaceID, SessionID: parent.ID, TurnID: turnID}
			request := d.Request{TargetWorkspaceID: uuid.NewString(), Prompt: "compute", RequestKey: mode, DeliveryPolicy: "foreground_with_receipt"}
			if mode == "needs_input" {
				request.Prompt = "needs input"
			}
			call, e := w.Create(ctx, caller, request)
			if e != nil {
				t.Fatal(e)
			}
			if mode == "timeout" {
				marker, e := w.OfferForeground(ctx, caller, call)
				if e != nil || marker != nil {
					t.Fatal("pending response reserved result", marker, e)
				}
			}
			if e = dispatcher.Process(ctx, "agent_task.dispatch", call.InitialTaskID); e != nil {
				t.Fatal(e)
			}
			if e = reconciler.Reconcile(ctx, 100); e != nil {
				t.Fatal(e)
			}
			call, e = w.Get(ctx, caller, call.ID)
			if e != nil || call.ResultRevision != 1 {
				t.Fatal(call, e)
			}
			deliveryRows, e := calls.Deliveries(ctx, call.ID)
			if e != nil || len(deliveryRows) != 1 {
				t.Fatal(deliveryRows, e)
			}
			delivery := deliveryRows[0]
			if mode != "timeout" && delivery.Status != "pending" {
				t.Fatal("automatic delivery overtook waiting foreground", delivery)
			}
			claim, e := calls.Foreground(ctx, call.ID)
			if e != nil {
				t.Fatal(e)
			}
			if mode != "waiting_closed" && mode != "timeout" {
				// The real MCP response carries the already committed offer, including on
				// a retry after the child has completed.
				g := gateway.NewMCPGateway(fixedCallIdentity{gateway.MCPContext{Kind: "managed_agent", UserID: owner, OrganizationID: "org", WorkspaceID: parent.WorkspaceID, SessionID: parent.ID, TurnID: turnID}}, catalog.New(catalogrepo.New(db), tx, nil), nil, nil, nil, nil).WithAgentCalls(w)
				args, _ := json.Marshal(map[string]any{"name": "platform__call_agent", "arguments": map[string]any{"target_workspace_id": request.TargetWorkspaceID, "prompt": request.Prompt, "request_key": request.RequestKey}})
				raw, handled, e := g.Call(ctx, gateway.MCPCredentials{TurnID: turnID}, "tools/call", args)
				if e != nil || !handled {
					t.Fatal(e)
				}
				var result struct {
					Payload map[string]json.RawMessage `json:"structuredContent"`
				}
				if e = json.Unmarshal(raw, &result); e != nil {
					t.Fatal(e)
				}
				var marker client.ToolResultReceipt
				if e = json.Unmarshal(result.Payload["_platform_delivery_receipt"], &marker); e != nil || marker.ReceiptID != claim.ReceiptID {
					t.Fatal(string(raw), e)
				}
				claim, e = calls.Foreground(ctx, call.ID)
				if e != nil || claim.State != "offered" {
					t.Fatal(claim, e)
				}
			}
			switch mode {
			case "recorded", "needs_input", "wrong_proof":
				proof := client.ToolResultReceipt{ProtocolVersion: 1, Status: "recorded", ReceiptID: claim.ReceiptID, CallID: call.ID, ResultRevision: 1, ParentSessionID: parent.ID, ParentTurnID: turnID, EventID: uuid.NewString(), Sequence: 7}
				if mode == "wrong_proof" {
					proof.ResultRevision = 2
				}
				fixture.mu.Lock()
				fixture.receipts[claim.ReceiptID] = proof
				if realURL != "" && (mode == "recorded" || mode == "needs_input") {
					fixture.mu.Unlock()
					fixturePost("/fixture/result", map[string]any{"session_id": parent.ID, "turn_id": turnID, "payload": map[string]any{"call_id": call.ID, "result_revision": 1, "_platform_delivery_receipt": map[string]any{"protocol_version": 1, "receipt_id": claim.ReceiptID, "call_id": call.ID, "result_revision": 1, "parent_session_id": parent.ID, "parent_turn_id": turnID}, "result": string(bytes.Repeat([]byte("x"), 100000))}})
					fixturePost("/fixture/finish", map[string]any{"session_id": parent.ID, "turn_id": turnID})
					fixture.mu.Lock()
				}
				fixture.mu.Unlock()
			case "lost_response", "waiting_closed":
				if realURL != "" {
					fixturePost("/fixture/finish", map[string]any{"session_id": parent.ID, "turn_id": turnID})
				}
				fixture.mu.Lock()
				turn := fixture.turns[turnID]
				turn.Status = "completed"
				fixture.turns[turnID] = turn
				fixture.mu.Unlock()
			case "unavailable":
				// Missing Runtime Turn is not proof that the result was unconsumed.
				fixture.mu.Lock()
				delete(fixture.turns, turnID)
				fixture.mu.Unlock()
			}
			// Recompose the workflow to prove recovery uses persisted claim and token.
			restored := &flow.Reconciler{Workflow: &flow.Workflow{Calls: cr.New(db), Sessions: ss, Registrations: sessions, Tasks: ts, Authority: authority{Owner: owner}, Tx: tx}, Runtimes: registry}
			e = restored.Reconcile(ctx, 100)
			if mode == "unavailable" {
				if e == nil {
					t.Fatal("missing receipt query silently accepted")
				}
			} else if e != nil {
				t.Fatal(e)
			}
			rows, e := calls.Deliveries(ctx, call.ID)
			if e != nil {
				t.Fatal(e)
			}
			expected := "submitted"
			if mode == "recorded" || mode == "needs_input" {
				expected = "consumed"
			}
			if mode == "wrong_proof" || mode == "unavailable" {
				expected = "pending"
			}
			if rows[0].Status != expected {
				t.Fatalf("delivery %s, want %s", rows[0].Status, expected)
			}
			if expected == "consumed" || expected == "pending" {
				var count int64
				db.Table("media_agent_gateway.agent_tasks").Where("source_resource_id=?", delivery.ID).Count(&count)
				if count != 0 {
					t.Fatal("duplicate automatic Task", count)
				}
			}
			if expected == "consumed" {
				if rows[0].ReceiptJSON == "{}" {
					t.Fatal("consumed without durable proof")
				}
				if e = restored.Reconcile(ctx, 100); e != nil {
					t.Fatal(e)
				}
			}
			if mode == "needs_input" {
				child, e := ts.Get(ctx, call.InitialTaskID, owner)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = runtime.ResolveAgentRequest(ctx, call.ChildSessionID, child.TurnID, "request-1", map[string]any{"value": "spec.md"}); e != nil {
					t.Fatal(e)
				}
				if e = dispatcher.Reconcile(ctx, 100); e != nil {
					t.Fatal(e)
				}
				if e = restored.Reconcile(ctx, 100); e != nil {
					t.Fatal(e)
				}
				notifications, e := calls.Deliveries(ctx, call.ID)
				if e != nil {
					t.Fatal(e)
				}
				states := map[int64]string{}
				for _, notice := range notifications {
					states[notice.ResultRevision] = notice.Status
				}
				if states[1] != "consumed" || states[2] != "submitted" {
					t.Fatal("needs_input consumed final revision", states)
				}
			}
			if realURL != "" && mode == "timeout" {
				fixturePost("/fixture/finish", map[string]any{"session_id": parent.ID, "turn_id": turnID})
			}
			// Release intentional retry rows so later subtests only exercise their own failure.
			if expected == "pending" {
				row := rows[0]
				row.Status = "dropped"
				if e = calls.SaveDelivery(ctx, &row, row.Version); e != nil {
					t.Fatal(e)
				}
			}
		})
	}
}
