package agent_afs_integration

import (
	"bytes"
	"context"
	"database/sql"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/google/uuid"
	"io"
	"media_agent/hertz_gen/config"
	sdk "media_agent/hertz_gen/media_control/workspace_governance_service"
	pb "media_agent/hertz_gen/model/media_control/workspace_governance"
	"media_agent/media_control/biz/dal"
	wsrepo "media_agent/media_control/biz/dal/repo/workspace"
	d "media_agent/media_control/biz/domain/workspace"
	handler "media_agent/media_control/biz/handler/workspace_governance"
	"media_agent/media_control/biz/middleware"
	router "media_agent/media_control/biz/router/workspace_governance"
	service "media_agent/media_control/biz/service/workspace"
	"media_agent/media_control/biz/shared/secret"
	flow "media_agent/media_control/biz/workflow/workspace_governance"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

type governanceTeams struct{ denied bool }

func (a *governanceTeams) ListTeams(context.Context, string) ([]string, error) { return nil, nil }
func (a *governanceTeams) Authorize(_ context.Context, user, team, _ string) (d.TeamAuthorization, error) {
	return d.TeamAuthorization{Allowed: !a.denied && team == "team-"+user, TeamID: team, OrganizationID: "org"}, nil
}

type governanceEffects struct {
	done    bool
	retired bool
}

func (a *governanceEffects) QuiesceWorkspace(context.Context, string) (bool, error) {
	return a.done, nil
}
func (a *governanceEffects) CleanupWorkspace(context.Context, string) (bool, error) {
	return a.done, nil
}
func TestGovernanceGeneratedHTTPGrantsCASAndLifecycle(t *testing.T) {
	dsn := os.Getenv("MEDIA_CONTROL_AFS_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	admin, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	schema := "governance_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, e = admin.Exec("CREATE SCHEMA " + schema); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _, _ = admin.Exec("DROP SCHEMA " + schema + " CASCADE"); _ = admin.Close() })
	u, e := url.Parse(dsn)
	if e != nil {
		t.Fatal(e)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	cfg := &config.DatabaseConfig{Enabled: true, Driver: "postgres", Dsn: u.String(), MigrateOnStart: true}
	if e = dal.Migrate("../../../media_control/migrations", cfg); e != nil {
		t.Fatal(e)
	}
	db, e := dal.NewDB(cfg)
	if e != nil {
		t.Fatal(e)
	}
	pool, _ := db.DB()
	t.Cleanup(func() { _ = pool.Close() })
	ctx := context.Background()
	repo := wsrepo.New(db)
	teams := &governanceTeams{}
	effects := &governanceEffects{}
	now := time.Now().UTC()
	for _, id := range []string{"a", "b"} {
		if e = repo.Create(ctx, &d.Workspace{ID: id, OwnerUserID: id, CreatedBy: id, OrganizationID: "org", TeamID: "team-" + id, Name: id, DesiredState: "running", Version: 1, CreatedAt: now, UpdatedAt: now}, &d.AgentConfiguration{ID: "cfg-" + id, WorkspaceID: id, AgentID: "codex", AgentType: "codex", Version: 1, CreatedAt: now, UpdatedAt: now}); e != nil {
			t.Fatal(e)
		}
	}
	app := &flow.Workflow{Store: repo, Teams: teams, Access: service.New(repo, dal.NewTxRunner(db), secret.New("fixture"), teams), Tx: dal.NewTxRunner(db), Calls: effects, AFS: effects}
	middleware.Configure("fixture-jwt", "fixture-control")
	handler.Configure(app)
	h := server.New()
	router.Register(h)
	endpoint := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		headers := []ut.Header{}
		for k, vs := range req.Header {
			for _, v := range vs {
				headers = append(headers, ut.Header{Key: k, Value: v})
			}
		}
		response := ut.PerformRequest(h.Engine, req.Method, req.URL.RequestURI(), &ut.Body{Body: bytes.NewReader(body), Len: len(body)}, headers...).Result()
		response.Header.VisitAll(func(k, v []byte) { out.Header().Add(string(k), string(v)) })
		out.WriteHeader(response.StatusCode())
		_, _ = out.Write(response.Body())
	}))
	defer endpoint.Close()
	api := func(user, role string) sdk.Client {
		c, e := sdk.NewWorkspaceGovernanceServiceClient(endpoint.URL, sdk.WithHeader(http.Header{"X-Control-Service-Token": {"fixture-control"}, "X-Control-Acting-User-ID": {user}, "X-Control-Acting-Role": {role}}))
		if e != nil {
			t.Fatal(e)
		}
		return c
	}
	owner, foreign, system := api("b", "user"), api("a", "user"), api("gateway", "system")
	if _, _, e = foreign.PutInvocationGrant(ctx, &pb.GrantRequest{WorkspaceId: "b", SubjectType: "user", SubjectId: "a"}); e == nil {
		t.Fatal("foreign owner modified invocation grants")
	}
	if _, _, e = owner.ResolveInvocation(ctx, &pb.InvocationRequest{InitiatorUserId: "a", RootWorkspaceId: "a", TargetWorkspaceId: "b"}); e == nil {
		t.Fatal("user called private decision route")
	}
	g, _, e := owner.PutInvocationGrant(ctx, &pb.GrantRequest{WorkspaceId: "b", SubjectType: "user", SubjectId: "a"})
	if e != nil {
		t.Fatal(e)
	}
	decision, _, e := system.ResolveInvocation(ctx, &pb.InvocationRequest{InitiatorUserId: "a", RootWorkspaceId: "a", TargetWorkspaceId: "b"})
	if e != nil || !decision.Allowed || decision.ExecutionUserId != "b" || decision.GrantId != g.Id {
		t.Fatal("explicit cross-user decision rejected", decision, e)
	}
	if _, _, e = owner.PutInvocationGrant(ctx, &pb.GrantRequest{WorkspaceId: "b", SubjectType: "user", SubjectId: "a", Revoke: true, ExpectedRevision: 99}); e == nil {
		t.Fatal("stale grant CAS accepted")
	}
	if _, _, e = owner.PutInvocationGrant(ctx, &pb.GrantRequest{WorkspaceId: "b", SubjectType: "user", SubjectId: "a", Revoke: true, ExpectedRevision: g.Revision}); e != nil {
		t.Fatal(e)
	}
	decision, _, e = system.ResolveInvocation(ctx, &pb.InvocationRequest{InitiatorUserId: "a", RootWorkspaceId: "a", TargetWorkspaceId: "b"})
	if e != nil || decision.Allowed {
		t.Fatal("revoked grant allowed", e)
	}
	// Regrant requires the new revision and invalidates old session grants.
	if _, _, e = owner.PutInvocationGrant(ctx, &pb.GrantRequest{WorkspaceId: "b", SubjectType: "user", SubjectId: "a", ExpectedRevision: g.Revision + 1}); e != nil {
		t.Fatal(e)
	}
	deleting, _, e := owner.RequestWorkspaceDeletion(ctx, &pb.DeleteRequest{WorkspaceId: "b", ExpectedVersion: 1})
	if e != nil || deleting.State != "deleting" {
		t.Fatal(deleting, e)
	}
	if e = app.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	state, _, e := owner.GetWorkspaceLifecycle(ctx, &pb.WorkspaceRequest{WorkspaceId: "b"})
	if e != nil || state.State != "deleting" {
		t.Fatal("deleted before cleanup", e)
	}
	effects.done = true
	if e = app.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	state, _, e = owner.GetWorkspaceLifecycle(ctx, &pb.WorkspaceRequest{WorkspaceId: "b"})
	if e != nil || state.State != "deleted" {
		t.Fatal("logical deletion did not converge", e)
	}
	grants, e := repo.InvocationGrants(ctx, "b")
	if e != nil || len(grants) != 1 || grants[0].State != "revoked" {
		t.Fatal("deletion did not durably revoke invocation grants", e)
	}
	if _, e = repo.GetOwned(ctx, "b", "b"); e == nil {
		t.Fatal("deleted workspace remained in ordinary owner reads")
	}
}
