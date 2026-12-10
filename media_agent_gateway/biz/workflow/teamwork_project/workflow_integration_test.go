package teamwork_project_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"io"
	"media_agent/hertz_gen/config"
	api "media_agent/hertz_gen/media_agent_gateway/teamwork_project_runtime_service"
	pb "media_agent/hertz_gen/model/media_agent_gateway/teamwork_project_runtime"
	controlpb "media_agent/hertz_gen/model/media_control/teamwork_project"
	"media_agent/media_agent_gateway/biz/dal"
	sessionrepo "media_agent/media_agent_gateway/biz/dal/repo/agent_session"
	taskrepo "media_agent/media_agent_gateway/biz/dal/repo/agent_task"
	runrepo "media_agent/media_agent_gateway/biz/dal/repo/teamwork_runtime"
	taskdomain "media_agent/media_agent_gateway/biz/domain/agent_task"
	d "media_agent/media_agent_gateway/biz/domain/teamwork_runtime"
	handler "media_agent/media_agent_gateway/biz/handler/teamwork_project_runtime"
	"media_agent/media_agent_gateway/biz/middleware"
	router "media_agent/media_agent_gateway/biz/router/teamwork_project_runtime"
	sessionservice "media_agent/media_agent_gateway/biz/service/agent_session"
	taskservice "media_agent/media_agent_gateway/biz/service/agent_task"
	"media_agent/media_agent_gateway/biz/shared/client"
	flow "media_agent/media_agent_gateway/biz/workflow/teamwork_project"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

type controlFixture struct {
	mu    sync.Mutex
	value client.TeamworkProject
}

func (f *controlFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.value
	if r.Header.Get("X-Control-Service-Token") != "control-fixture" || r.Header.Get("X-Control-Acting-User-ID") != p.OwnerUserID {
		w.WriteHeader(403)
		return
	}
	private := strings.HasPrefix(r.URL.Path, "/internal/")
	if private && p.State != "active" {
		w.WriteHeader(403)
		return
	}
	dto := &controlpb.ProjectResponse{Id: p.ID, OrganizationId: p.OrganizationID, OwnerUserId: p.OwnerUserID, CoordinatorWorkspaceId: p.CoordinatorWorkspaceID, Name: p.Name, Description: p.Description, State: p.State, Version: p.Version, SharedEnabled: p.SharedEnabled, ResourceState: p.ResourceState}
	w.Header().Set("Content-Type", "application/json")
	if private {
		members := []*controlpb.ContextMember{}
		for _, m := range p.Members {
			members = append(members, &controlpb.ContextMember{Id: m.ID, WorkspaceId: m.WorkspaceID, OwnerUserId: m.OwnerUserID, Name: m.Name, State: m.State})
		}
		_ = json.NewEncoder(w).Encode(&controlpb.ContextResponse{Project: dto, Members: members})
		return
	}
	_ = json.NewEncoder(w).Encode(dto)
}

type contexts struct{}

func (contexts) Default(context.Context, string) (sessionservice.AgentContext, error) {
	return sessionservice.AgentContext{}, errors.New("explicit workspace required")
}
func (contexts) Resolve(_ context.Context, _ string, workspace, _ string) (sessionservice.AgentContext, error) {
	return sessionservice.AgentContext{WorkspaceID: workspace, AgentID: "fixture-agent", AgentType: "fixture", AgentConfigID: "config-" + workspace, ContextVersion: 1}, nil
}

type failingInputs struct{ d.ProjectRepository }

func (f failingInputs) AddInput(context.Context, *d.ProjectInput) error {
	return errors.New("injected input transaction failure")
}
func TestPostgresRunSessionsChatAndProjectEvents(t *testing.T) {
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
	t.Cleanup(func() { _ = pool.Close() })
	ctx := context.Background()
	owner, project, workspace := uuid.NewString(), uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		statements := []string{
			"DELETE FROM media_agent_gateway.teamwork_project_inputs WHERE run_id IN(SELECT id FROM media_agent_gateway.teamwork_project_runs WHERE owner_user_id=?)",
			"DELETE FROM media_agent_gateway.teamwork_project_session_links WHERE run_id IN(SELECT id FROM media_agent_gateway.teamwork_project_runs WHERE owner_user_id=?)",
			"DELETE FROM media_agent_gateway.teamwork_project_runs WHERE owner_user_id=?",
			"DELETE FROM media_agent_gateway.agent_task_outbox WHERE aggregate_id IN(SELECT id FROM media_agent_gateway.agent_tasks WHERE requested_by=?)",
			"DELETE FROM media_agent_gateway.agent_tasks WHERE requested_by=?",
			"DELETE FROM media_agent_gateway.agent_sessions WHERE user_id=?",
		}
		for _, statement := range statements {
			if e := db.Exec(statement, owner).Error; e != nil {
				t.Error(e)
			}
		}
		if e := db.Exec("DELETE FROM media_agent_gateway.teamwork_project_inbox WHERE project_id=?", project).Error; e != nil {
			t.Error(e)
		}
		if e := db.Exec("DELETE FROM media_agent_gateway.teamwork_project_admissions WHERE project_id=?", project).Error; e != nil {
			t.Error(e)
		}
	})
	source := &controlFixture{value: client.TeamworkProject{ID: project, OwnerUserID: owner, OrganizationID: "org", CoordinatorWorkspaceID: workspace, Name: "review", State: "active", Version: 1, Members: []client.TeamworkMember{{ID: uuid.NewString(), WorkspaceID: workspace, OwnerUserID: owner, Name: "coordinator", State: "running"}}}}
	remote := httptest.NewServer(source)
	defer remote.Close()
	sessions, tasks, store := sessionrepo.New(db), taskrepo.New(db), runrepo.New(db)
	tx := dal.NewTxRunner(db)
	ss := sessionservice.New(sessions, contexts{})
	ts := taskservice.New(tasks, tasks, tx, sessions, nil, nil)
	w := &flow.Workflow{Store: store, Control: client.TeamworkControl{BaseURL: remote.URL, ServiceToken: "control-fixture"}, Sessions: ss, Registrations: sessions, Tasks: ts, Tx: tx, Cancellations: tasks, TaskOutbox: tasks}
	middleware.Configure("gateway-fixture", "gateway-internal")
	handler.Configure(w)
	h := server.New()
	router.Register(h)
	gateway := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		headers := []ut.Header{}
		for key, values := range r.Header {
			for _, value := range values {
				headers = append(headers, ut.Header{Key: key, Value: value})
			}
		}
		response := ut.PerformRequest(h.Engine, r.Method, r.URL.RequestURI(), &ut.Body{Body: bytes.NewReader(body), Len: len(body)}, headers...).Result()
		response.Header.VisitAll(func(k, v []byte) { out.Header().Add(string(k), string(v)) })
		out.WriteHeader(response.StatusCode())
		_, _ = out.Write(response.Body())
	}))
	defer gateway.Close()
	cookie := func(actor string) http.Header {
		token, e := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{Sub: actor}).SignedString([]byte("gateway-fixture"))
		if e != nil {
			t.Fatal(e)
		}
		return http.Header{"Cookie": {"token=" + token}}
	}
	sdk, _ := api.NewTeamworkProjectRuntimeServiceClient(gateway.URL, api.WithHeader(cookie(owner)))
	internal, _ := api.NewTeamworkProjectRuntimeServiceClient(gateway.URL, api.WithHeader(http.Header{"X-Control-Service-Token": {"gateway-internal"}}))
	type outcome struct {
		v *pb.RunResponse
		e error
	}
	done := make(chan outcome, 8)
	for i := 0; i < 8; i++ {
		go func() {
			v, _, e := sdk.CreateRun(ctx, &pb.CreateRunRequest{ProjectId: project, RequestKey: "coordinator"})
			done <- outcome{v, e}
		}()
	}
	var run *pb.RunResponse
	for i := 0; i < 8; i++ {
		value := <-done
		if value.e != nil {
			t.Fatal(value.e)
		}
		if run == nil {
			run = value.v
		}
		if run.Id != value.v.Id || run.CoordinatorSessionId != value.v.CoordinatorSessionId {
			t.Fatal("concurrent request created multiple runs")
		}
	}
	var count int64
	db.Table("media_agent_gateway.agent_sessions").Where("user_id=?", owner).Count(&count)
	if count != 1 {
		t.Fatal("loser left orphan Session", count)
	}
	if _, _, e = sdk.CreateRun(ctx, &pb.CreateRunRequest{ProjectId: project, RequestKey: "coordinator", Title: "different"}); e == nil {
		t.Fatal("run key accepted different payload")
	}
	detail, _, e := sdk.GetRun(ctx, &pb.RunRequest{RunId: run.Id})
	if e != nil || len(detail.Sessions) != 1 || detail.Sessions[0].Role != "coordinator" {
		t.Fatal(detail, e)
	}
	foreign, _ := api.NewTeamworkProjectRuntimeServiceClient(gateway.URL, api.WithHeader(cookie(uuid.NewString())))
	if _, _, e = foreign.GetRun(ctx, &pb.RunRequest{RunId: run.Id}); e == nil {
		t.Fatal("foreign owner inspected Run")
	}
	if _, _, e = sdk.RegisterProjectSession(ctx, &pb.CreateRunRequest{ProjectId: project, RequestKey: "move-session", SessionId: run.CoordinatorSessionId}); e == nil {
		t.Fatal("Session rebound to another Run")
	}
	other, e := ss.Create(ctx, owner, uuid.NewString(), "wrong workspace", "")
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = sdk.RegisterProjectSession(ctx, &pb.CreateRunRequest{ProjectId: project, RequestKey: "wrong-workspace", SessionId: other.ID}); e == nil {
		t.Fatal("cross-workspace coordinator registered")
	}
	chat, _, e := sdk.SendProjectChat(ctx, &pb.ChatRequest{RunId: run.Id, RequestKey: "message-1", Message: "review the shared files"})
	if e != nil || chat.SessionId != run.CoordinatorSessionId {
		t.Fatal(chat, e)
	}
	repeated, _, e := sdk.SendProjectChat(ctx, &pb.ChatRequest{RunId: run.Id, RequestKey: "message-1", Message: "review the shared files"})
	if e != nil || repeated.TaskId != chat.TaskId {
		t.Fatal("chat input duplicated", repeated, e)
	}
	if _, _, e = sdk.SendProjectChat(ctx, &pb.ChatRequest{RunId: run.Id, RequestKey: "message-1", Message: "different"}); e == nil {
		t.Fatal("chat input key accepted different payload")
	}
	db.Table("media_agent_gateway.agent_task_outbox").Where("aggregate_id=?", chat.TaskId).Count(&count)
	if count != 1 {
		t.Fatal("duplicate dispatch Outbox", count)
	}
	broken := *w
	broken.Store = failingInputs{store}
	if _, e = broken.Chat(ctx, flow.ChatCommand{Actor: owner, RunID: run.Id, RequestKey: "rollback", Message: "must roll back"}); e == nil {
		t.Fatal("input source failure ignored")
	}
	db.Table("media_agent_gateway.agent_tasks").Where("requested_by=? AND idempotency_key='rollback'", owner).Count(&count)
	if count != 0 {
		t.Fatal("Task survived input source rollback")
	}
	if _, e = ts.Create(ctx, taskservice.CreateCommand{Owner: owner, WorkspaceID: workspace, SessionID: run.CoordinatorSessionId, Source: "teamwork_chat", SourceResourceID: run.Id, IdempotencyKey: "spoof", InputJSON: `{"message":"spoof"}`}); !errors.Is(e, taskdomain.ErrForbidden) {
		t.Fatal("public API forged trusted Teamwork source", e)
	}
	accepted, _, e := sdk.SendProjectChat(ctx, &pb.ChatRequest{RunId: run.Id, RequestKey: "accepted", Message: "already submitted"})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Exec("UPDATE media_agent_gateway.agent_tasks SET status='running',submission_started=true WHERE id=?", accepted.TaskId).Error; e != nil {
		t.Fatal(e)
	}
	event := &pb.ProjectEventRequest{EventId: uuid.NewString(), ProjectId: project, OrganizationId: "org", CoordinatorWorkspaceId: workspace, ProjectVersion: 2, State: "deleting"}
	source.mu.Lock()
	source.value.State = "deleting"
	source.value.Version = 2
	source.mu.Unlock()
	result, _, e := internal.ApplyProjectChanged(ctx, event)
	if e != nil || !result.Applied || result.CancelledTaskCount != 1 {
		t.Fatal("unsubmitted project input not cancelled", result, e)
	}
	firstTask, e := ts.Get(ctx, chat.TaskId, owner)
	if e != nil || firstTask.Status != taskdomain.StatusCancelled {
		t.Fatal(firstTask, e)
	}
	acceptedTask, e := ts.Get(ctx, accepted.TaskId, owner)
	if e != nil || acceptedTask.Status != taskdomain.StatusRunning {
		t.Fatal("project delete cancelled accepted Turn", acceptedTask, e)
	}
	result, _, e = internal.ApplyProjectChanged(ctx, event)
	if e != nil || result.Applied || result.CancelledTaskCount != 0 {
		t.Fatal("event replay repeated side effects", result, e)
	}
	impostor := proto.Clone(event).(*pb.ProjectEventRequest)
	impostor.OrganizationId = "another-org"
	if _, _, e = internal.ApplyProjectChanged(ctx, impostor); e == nil {
		t.Fatal("same event ID changed identity")
	}
	old := &pb.ProjectEventRequest{EventId: uuid.NewString(), ProjectId: project, OrganizationId: "org", CoordinatorWorkspaceId: workspace, ProjectVersion: 1, State: "active"}
	result, _, e = internal.ApplyProjectChanged(ctx, old)
	if e != nil || result.Applied {
		t.Fatal("old event revived project", result, e)
	}
	if _, _, e = sdk.SendProjectChat(ctx, &pb.ChatRequest{RunId: run.Id, RequestKey: "after-delete", Message: "must not start"}); e == nil {
		t.Fatal("deleted project accepted new chat")
	}
	if _, _, e = sdk.ApplyProjectChanged(ctx, event); e == nil {
		t.Fatal("public user forged an internal project event")
	}
	closed, _, e := sdk.CloseRun(ctx, &pb.CloseRunRequest{RunId: run.Id, ExpectedVersion: run.Version})
	if e != nil || closed.State != "closed" {
		t.Fatal(closed, e)
	}
	if _, e = sessions.GetOwned(ctx, run.CoordinatorSessionId, owner); e != nil {
		t.Fatal("closing Run removed Session history", e)
	}
}
