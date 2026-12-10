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
	afsapi "media_agent/hertz_gen/media_control/afs_sharing_service"
	projectapi "media_agent/hertz_gen/media_control/teamwork_project_service"
	afspb "media_agent/hertz_gen/model/media_control/afs_sharing"
	pb "media_agent/hertz_gen/model/media_control/teamwork_project"
	"media_agent/media_control/biz/dal"
	afsrepo "media_agent/media_control/biz/dal/repo/afs_binding"
	envrepo "media_agent/media_control/biz/dal/repo/runtime_environment"
	projectrepo "media_agent/media_control/biz/dal/repo/teamwork"
	wsrepo "media_agent/media_control/biz/dal/repo/workspace"
	env "media_agent/media_control/biz/domain/runtime_environment"
	ws "media_agent/media_control/biz/domain/workspace"
	afshandler "media_agent/media_control/biz/handler/afs_sharing"
	handler "media_agent/media_control/biz/handler/teamwork_project"
	"media_agent/media_control/biz/middleware"
	afsrouter "media_agent/media_control/biz/router/afs_sharing"
	router "media_agent/media_control/biz/router/teamwork_project"
	"media_agent/media_control/biz/shared/secret"
	afs "media_agent/media_control/biz/workflow/afs_sharing"
	projects "media_agent/media_control/biz/workflow/teamwork_project"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

type projectTeams struct{ Denied map[string]bool }

func (a *projectTeams) ListTeams(_ context.Context, user string) ([]string, error) {
	return []string{"team-" + user}, nil
}
func (a *projectTeams) Authorize(_ context.Context, user, team, _ string) (ws.TeamAuthorization, error) {
	org := "org"
	if team == "team-x" {
		org = "other-org"
	}
	return ws.TeamAuthorization{Allowed: !a.Denied[user] && team == "team-"+user, TeamID: team, OrganizationID: org}, nil
}
func TestProjectGrantUsesConsentingCurrentRosterAndRevokesOnRemoval(t *testing.T) {
	dsn := os.Getenv("MEDIA_CONTROL_AFS_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated Control PostgreSQL required")
	}
	admin, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	schema := "project_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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
	now := time.Now().UTC()
	workspaces, placement, store := wsrepo.New(db), envrepo.New(db), afsrepo.New(db)
	teams := &projectTeams{Denied: map[string]bool{}}
	if e = placement.CreateEnvironment(ctx, &env.Environment{ID: "shared-env", Name: "shared-env", Endpoint: "http://fixture", CapacityJSON: "{}", Status: env.StatusActive, Version: 1, CreatedAt: now, UpdatedAt: now}); e != nil {
		t.Fatal(e)
	}
	for _, id := range []string{"a", "b", "x"} {
		org := "org"
		if id == "x" {
			org = "other-org"
		}
		if e = workspaces.Create(ctx, &ws.Workspace{ID: id, OwnerUserID: id, CreatedBy: id, TeamID: "team-" + id, OrganizationID: org, Name: id, DesiredState: "running", Version: 1, CreatedAt: now, UpdatedAt: now}, &ws.AgentConfiguration{ID: "cfg-" + id, WorkspaceID: id, AgentID: "codex", AgentType: "codex", Version: 1, CreatedAt: now, UpdatedAt: now}); e != nil {
			t.Fatal(e)
		}
		if e = placement.UpsertPlacement(ctx, &env.Placement{WorkspaceID: id, EnvironmentID: "shared-env", Status: env.PlacementPlaced, Version: 1, UpdatedAt: now}, 0); e != nil {
			t.Fatal(e)
		}
	}
	projectFlow := &projects.Workflow{Store: projectrepo.New(db), Workspaces: workspaces, Teams: teams, Tx: dal.NewTxRunner(db)}
	runtime := &reflectRuntime{mountRuntime: mountRuntime{Incarnation: "boot-1"}}
	sharing := &afs.Workflow{Projects: projectFlow, Runtime: runtime, Store: store, Bindings: store, Workspaces: workspaces, Placements: placement, Teams: teams, Providers: map[string]afs.Provider{"shared-env": &memoryProvider{}}, Secrets: secret.New("project-fixture"), KeyVersion: "v1", Tx: dal.NewTxRunner(db)}
	runtime.Workflow = sharing
	reconciler := &afs.Reconciler{Workflow: sharing, Runtime: runtime, Lookup: workspaces}
	middleware.Configure("fixture-jwt", "fixture-internal")
	middleware.ConfigureAFSGateway("fixture-gateway")
	handler.Configure(projectFlow)
	afshandler.Configure(sharing)
	h := server.New()
	router.Register(h)
	afsrouter.Register(h)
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
	header := func(user string) http.Header {
		return http.Header{"X-Control-Service-Token": {"fixture-internal"}, "X-Control-Acting-User-ID": {user}}
	}
	owner, _ := projectapi.NewTeamworkProjectServiceClient(endpoint.URL, projectapi.WithHeader(header("a")))
	receiver, _ := projectapi.NewTeamworkProjectServiceClient(endpoint.URL, projectapi.WithHeader(header("b")))
	ownerAFS, _ := afsapi.NewAfsSharingServiceClient(endpoint.URL, afsapi.WithHeader(header("a")))
	receiverAFS, _ := afsapi.NewAfsSharingServiceClient(endpoint.URL, afsapi.WithHeader(header("b")))
	project, _, e := owner.CreateProject(ctx, &pb.CreateRequest{CoordinatorWorkspaceId: "a", Name: "review"})
	if e != nil {
		t.Fatal(e)
	}
	folder, _, e := ownerAFS.ShareDirectory(ctx, &afspb.ShareRequest{WorkspaceId: "a", Name: "requirements", RequestKey: "share"})
	if e != nil {
		t.Fatal(e)
	}
	if e = sharing.Provision(ctx, folder.Id); e != nil {
		t.Fatal(e)
	}
	if _, _, e = ownerAFS.PutGrant(ctx, &afspb.GrantRequest{BindingId: folder.Id, SubjectType: "project", SubjectId: "fabricated", Access: "read_only"}); e == nil {
		t.Fatal("fabricated project granted directory access")
	}
	grant, _, e := ownerAFS.PutGrant(ctx, &afspb.GrantRequest{BindingId: folder.Id, SubjectType: "project", SubjectId: project.Id, Access: "read_only"})
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = owner.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: project.Id, WorkspaceId: "x", ExpectedVersion: project.Version}); e == nil {
		t.Fatal("cross-organization roster admitted")
	}
	project, _, e = owner.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: project.Id, WorkspaceId: "b", ExpectedVersion: project.Version})
	if e != nil {
		t.Fatal(e)
	}
	pending := false
	for _, m := range project.Members {
		if m.WorkspaceId == "b" {
			pending = m.State == "pending_consent"
		}
	}
	if !pending {
		t.Fatal("foreign Workspace was enrolled without receiving consent")
	}
	available, _, e := receiverAFS.ListAvailable(ctx, &afspb.WorkspaceRequest{WorkspaceId: "b"})
	if e != nil || len(available.Directories) != 0 {
		t.Fatal("pending roster acquired resource access", e)
	}
	if _, _, e = receiverAFS.MountDirectory(ctx, &afspb.MountRequest{WorkspaceId: "b", BindingId: folder.Id, Name: "review", Access: "read_only"}); e == nil {
		t.Fatal("unconfirmed roster mounted directory")
	}
	if _, _, e = owner.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: project.Id, WorkspaceId: "b", ExpectedVersion: project.Version, Confirm: true}); e == nil {
		t.Fatal("project manager impersonated receiving owner consent")
	}
	project, _, e = receiver.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: project.Id, WorkspaceId: "b", ExpectedVersion: project.Version, Confirm: true})
	if e != nil {
		t.Fatal(e)
	}
	available, _, e = receiverAFS.ListAvailable(ctx, &afspb.WorkspaceRequest{WorkspaceId: "b"})
	if e != nil || len(available.Directories) != 1 {
		t.Fatal("confirmed project missing available directory", e)
	}
	if _, _, e = ownerAFS.MountDirectory(ctx, &afspb.MountRequest{WorkspaceId: "b", BindingId: folder.Id, Name: "review"}); e == nil {
		t.Fatal("project manager acquired receiving Workspace management")
	}
	if _, _, e = receiverAFS.MountDirectory(ctx, &afspb.MountRequest{WorkspaceId: "b", BindingId: folder.Id, Name: "review", Access: "read_write"}); e == nil {
		t.Fatal("project grant permission ceiling exceeded")
	}
	mount, _, e := receiverAFS.MountDirectory(ctx, &afspb.MountRequest{WorkspaceId: "b", BindingId: folder.Id, Name: "review", Access: "read_only"})
	if e != nil {
		t.Fatal(e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	stored, e := store.GetMount(ctx, mount.Id)
	if e != nil || sharing.ObservedMountState(ctx, stored) != "mounted" {
		t.Fatal("project mount did not converge", e)
	}
	project, _, e = owner.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: project.Id, WorkspaceId: "b", ExpectedVersion: project.Version, Remove: true})
	if e != nil {
		t.Fatal(e)
	}
	plan, e := sharing.Plan(ctx, "b", mount.Id, mount.Revision)
	if e != nil || plan.State != "unmounted" || plan.AccessKey != "" {
		t.Fatal("removed member obtained fresh credentials", e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	stored, e = store.GetMount(ctx, mount.Id)
	if e != nil || stored.State != "released" || sharing.ObservedMountState(ctx, stored) != "unmounted" {
		t.Fatal("roster removal did not persist and confirm unmount", e)
	}
	project, _, e = owner.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: project.Id, WorkspaceId: "b", ExpectedVersion: project.Version})
	if e != nil {
		t.Fatal(e)
	}
	project, _, e = receiver.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: project.Id, WorkspaceId: "b", ExpectedVersion: project.Version, Confirm: true})
	if e != nil {
		t.Fatal(e)
	}
	next, _, e := receiverAFS.MountDirectory(ctx, &afspb.MountRequest{WorkspaceId: "b", BindingId: folder.Id, Name: "review", Access: "read_only"})
	if e != nil {
		t.Fatal(e)
	}
	if next.Id == mount.Id || next.AliasEpoch <= mount.AliasEpoch {
		t.Fatal("released alias did not allocate a new mount/epoch")
	}
	if _, _, e = receiverAFS.UnmountDirectory(ctx, &afspb.UnmountRequest{MountId: mount.Id, ExpectedRevision: mount.Revision}); e != nil {
		t.Fatal("old released mount was not idempotent", e)
	}
	currentMount, e := store.GetMount(ctx, next.Id)
	if e != nil || currentMount.State != "active" {
		t.Fatal("old unmount affected reused alias", e)
	}
	teams.Denied["a"] = true
	plan, e = sharing.Plan(ctx, "b", next.Id, next.Revision)
	if e != nil || plan.State != "unmounted" || plan.AccessKey != "" {
		t.Fatal("revoked project owner still authorized mount", e)
	}
	teams.Denied["a"] = false
	project, _, e = owner.DeleteProject(ctx, &pb.DeleteRequest{ProjectId: project.Id, ExpectedVersion: project.Version})
	if e != nil || project.State != "deleted" {
		t.Fatal("project deletion failed", e)
	}
	plan, e = sharing.Plan(ctx, "b", next.Id, next.Revision)
	if e != nil || plan.State != "unmounted" || plan.AccessKey != "" {
		t.Fatal("deleted project still authorized mount", e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	if _, _, e = ownerAFS.PutGrant(ctx, &afspb.GrantRequest{BindingId: folder.Id, SubjectType: "project", SubjectId: project.Id, Access: "read_only", ExpectedRevision: grant.Revision, Revoke: true}); e != nil {
		t.Fatal("deleted project's resource grant could not be revoked", e)
	}
	currentDirectory, _, e := ownerAFS.GetDirectory(ctx, &afspb.DirectoryRequest{BindingId: folder.Id})
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = ownerAFS.RevokeDirectory(ctx, &afspb.RevokeRequest{BindingId: folder.Id, ExpectedVersion: currentDirectory.Version}); e != nil {
		t.Fatal(e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	replacement, _, e := ownerAFS.ShareDirectory(ctx, &afspb.ShareRequest{WorkspaceId: "a", Name: "requirements", RequestKey: "share"})
	if e != nil || replacement.Id == folder.Id {
		t.Fatal("fully released share name could not be reused", e)
	}

	// Metadata membership must remain governable while a Workspace is stopped,
	// and revocation must remain possible after retirement has started.
	if e = db.Exec("UPDATE workspaces SET desired_state='stopped' WHERE id IN ('a','b')").Error; e != nil {
		t.Fatal(e)
	}
	stopped, _, e := owner.CreateProject(ctx, &pb.CreateRequest{CoordinatorWorkspaceId: "a", Name: "stopped-project"})
	if e != nil {
		t.Fatal("stopped coordinator metadata rejected", e)
	}
	stopped, _, e = owner.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: stopped.Id, WorkspaceId: "b", ExpectedVersion: stopped.Version})
	if e != nil {
		t.Fatal(e)
	}
	stopped, _, e = receiver.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: stopped.Id, WorkspaceId: "b", ExpectedVersion: stopped.Version, Confirm: true})
	if e != nil {
		t.Fatal("stopped receiver consent rejected", e)
	}
	if e = db.Exec("UPDATE workspaces SET desired_state='deleting' WHERE id='b'").Error; e != nil {
		t.Fatal(e)
	}
	stopped, _, e = owner.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: stopped.Id, WorkspaceId: "b", ExpectedVersion: stopped.Version, Remove: true})
	if e != nil {
		t.Fatal("retiring member could not be removed", e)
	}
	if _, _, e = owner.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: stopped.Id, WorkspaceId: "b", ExpectedVersion: stopped.Version}); e == nil {
		t.Fatal("retiring workspace rejoined project")
	}

}
