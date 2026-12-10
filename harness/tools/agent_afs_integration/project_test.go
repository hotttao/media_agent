package agent_afs_integration

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/golang-jwt/jwt/v5"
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
	afsDomain "media_agent/media_control/biz/domain/afs_binding"
	env "media_agent/media_control/biz/domain/runtime_environment"
	projectdomain "media_agent/media_control/biz/domain/teamwork"
	ws "media_agent/media_control/biz/domain/workspace"
	afshandler "media_agent/media_control/biz/handler/afs_sharing"
	handler "media_agent/media_control/biz/handler/teamwork_project"
	"media_agent/media_control/biz/middleware"
	afsrouter "media_agent/media_control/biz/router/afs_sharing"
	router "media_agent/media_control/biz/router/teamwork_project"
	"media_agent/media_control/biz/shared/secret"
	afs "media_agent/media_control/biz/workflow/afs_sharing"
	projects "media_agent/media_control/biz/workflow/teamwork_project"
	resources "media_agent/media_control/biz/workflow/teamwork_resources"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type projectTeams struct {
	mu     sync.RWMutex
	Denied map[string]bool
}

func (a *projectTeams) ListTeams(_ context.Context, user string) ([]string, error) {
	return []string{"team-" + user}, nil
}
func (a *projectTeams) Authorize(_ context.Context, user, team, _ string) (ws.TeamAuthorization, error) {
	org := "org"
	if team == "team-x" {
		org = "other-org"
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return ws.TeamAuthorization{Allowed: !a.Denied[user] && team == "team-"+user, TeamID: team, OrganizationID: org}, nil
}

func (a *projectTeams) deny(user string, denied bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Denied[user] = denied
}

type failingProjectOutbox struct {
	projectdomain.ProjectRepository
}

func (f failingProjectOutbox) EnqueueProjectChange(context.Context, *projectdomain.ProjectChange) error {
	return errors.New("injected project outbox failure")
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
	t.Run("governance CAS candidates context and atomic Outbox", func(t *testing.T) {
		type outcome struct {
			p *pb.ProjectResponse
			e error
		}
		done := make(chan outcome, 8)
		for i := 0; i < 8; i++ {
			go func() {
				p, _, err := owner.CreateProject(ctx, &pb.CreateRequest{CoordinatorWorkspaceId: "a", Name: "governance", RequestKey: "governance-key"})
				done <- outcome{p, err}
			}()
		}
		id := ""
		for i := 0; i < 8; i++ {
			result := <-done
			if result.e != nil {
				t.Fatal(result.e)
			}
			if id == "" {
				id = result.p.Id
			}
			if result.p.Id != id {
				t.Fatal("duplicate project from concurrent key")
			}
		}
		if _, _, err := owner.CreateProject(ctx, &pb.CreateRequest{CoordinatorWorkspaceId: "a", Name: "different", RequestKey: "governance-key"}); err == nil {
			t.Fatal("creation key accepted different payload")
		}
		updated, _, err := owner.UpdateProject(ctx, &pb.UpdateRequest{ProjectId: id, Name: "renamed", Description: "clear brief", ExpectedVersion: 1})
		if err != nil || updated.Version != 2 {
			t.Fatal(updated, err)
		}
		if _, _, err = owner.UpdateProject(ctx, &pb.UpdateRequest{ProjectId: id, Name: "stale", ExpectedVersion: 1}); err == nil {
			t.Fatal("stale update accepted")
		}
		if _, _, err = receiver.UpdateProject(ctx, &pb.UpdateRequest{ProjectId: id, Name: "foreign", ExpectedVersion: 2}); err == nil {
			t.Fatal("foreign update accepted")
		}
		var events int64
		if err = db.Table("teamwork_project_outbox").Where("project_id=?", id).Count(&events).Error; err != nil || events != 2 {
			t.Fatal("project versions lack atomic events", events, err)
		}
		// No public visibility or mere same-organization relationship grants invoke.
		candidates, _, err := owner.ListRosterCandidates(ctx, &pb.CandidatesRequest{ProjectId: id, Limit: 1})
		if err != nil || len(candidates.Candidates) != 0 || candidates.NextCursor != "a" {
			t.Fatal("filtered page lost cursor", candidates, err)
		}
		candidates, _, err = owner.ListRosterCandidates(ctx, &pb.CandidatesRequest{ProjectId: id, After: candidates.NextCursor, Limit: 10})
		if err != nil || len(candidates.Candidates) != 0 {
			t.Fatal("private or foreign tenant appeared as callable", candidates, err)
		}
		invoke := &ws.InvocationGrant{ID: uuid.NewString(), WorkspaceID: "b", SubjectType: "workspace", SubjectID: "a", State: "active", Revision: 1, CreatedAt: now, UpdatedAt: now}
		if err = dal.NewTxRunner(db).RunInTx(ctx, func(tx context.Context) error { return workspaces.PutInvocationGrant(tx, invoke, 0) }); err != nil {
			t.Fatal(err)
		}
		candidates, _, err = owner.ListRosterCandidates(ctx, &pb.CandidatesRequest{ProjectId: id, Limit: 10})
		if err != nil || len(candidates.Candidates) != 1 || candidates.Candidates[0].WorkspaceId != "b" || !candidates.Candidates[0].CanInvoke {
			t.Fatal("explicit callable candidate absent", candidates, err)
		}
		snapshot, _, err := owner.GetProjectContext(ctx, &pb.ProjectRequest{ProjectId: id})
		if err != nil || snapshot.Project.Version != 2 || len(snapshot.Members) != 1 || snapshot.Members[0].WorkspaceId != "a" {
			t.Fatal(snapshot, err)
		}
		if _, _, err = receiver.GetProjectContext(ctx, &pb.ProjectRequest{ProjectId: id}); err == nil {
			t.Fatal("foreign actor read coordinator context")
		}
		req, _ := http.NewRequest("GET", endpoint.URL+"/internal/teamwork-projects/"+id+"/context", nil)
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.Claims{Sub: "a", Role: "user"}).SignedString([]byte("fixture-jwt"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", "token="+token)
		denied, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, denied.Body)
		_ = denied.Body.Close()
		if denied.StatusCode != 403 {
			t.Fatal("public identity reached private context", denied.StatusCode)
		}
		failed := &projects.Workflow{Store: failingProjectOutbox{projectrepo.New(db)}, Workspaces: workspaces, Teams: teams, Tx: dal.NewTxRunner(db)}
		if _, err = failed.Create(ctx, projects.CreateCommand{Actor: "a", CoordinatorWorkspaceID: "a", Name: "must rollback", RequestKey: "rollback-key"}); err == nil {
			t.Fatal("Outbox failure ignored")
		}
		if _, err = projectrepo.New(db).FindProjectByKey(ctx, "a", "rollback-key"); !errors.Is(err, projectdomain.ErrNotFound) {
			t.Fatal("project survived failed Outbox", err)
		}
	})
	t.Run("project resources consent recovery and exit", func(t *testing.T) {
		saga := &resources.Workflow{Projects: projectFlow, Sharing: sharing, Store: projectrepo.New(db), Directories: store, Workspaces: workspaces}
		p, _, err := owner.CreateProject(ctx, &pb.CreateRequest{CoordinatorWorkspaceId: "a", Name: "shared project", RequestKey: "shared-project-key", SharedDirectory: true})
		if err != nil || !p.SharedEnabled || p.ResourceState != "pending" {
			t.Fatal("shared intent missing", p, err)
		}
		if err = saga.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if err = reconciler.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if err = saga.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		p, _, err = owner.GetProject(ctx, &pb.ProjectRequest{ProjectId: p.Id})
		if err != nil || p.ResourceState != "ready" || p.SharedBindingId == "" {
			t.Fatal("coordinator share not ready", p, err)
		}
		firstBinding := p.SharedBindingId
		p, _, err = owner.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: p.Id, WorkspaceId: "b", ExpectedVersion: p.Version})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = owner.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: p.Id, WorkspaceId: "b", ExpectedVersion: p.Version, Confirm: true, MountConsent: "allow"}); err == nil {
			t.Fatal("project manager impersonated receiving consent")
		}
		p, _, err = receiver.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: p.Id, WorkspaceId: "b", ExpectedVersion: p.Version, Confirm: true})
		if err != nil {
			t.Fatal(err)
		}
		if err = saga.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		p, _, err = owner.GetProject(ctx, &pb.ProjectRequest{ProjectId: p.Id})
		if err != nil || p.ResourceState != "needs_consent" {
			t.Fatal("membership fabricated mount consent", p, err)
		}
		p, _, err = receiver.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: p.Id, WorkspaceId: "b", ExpectedVersion: p.Version, MountConsent: "allow"})
		if err != nil {
			t.Fatal(err)
		}
		if err = saga.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if err = reconciler.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if err = saga.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		p, _, err = owner.GetProject(ctx, &pb.ProjectRequest{ProjectId: p.Id})
		if err != nil || p.ResourceState != "ready" || p.SharedBindingId != firstBinding {
			t.Fatal("member resource did not converge", p, err)
		}
		memberMount := ""
		for _, m := range p.Members {
			if m.WorkspaceId == "b" {
				memberMount = m.MountId
				if !m.MountConsent {
					t.Fatal("consent missing")
				}
			}
		}
		if memberMount == "" {
			t.Fatal("automatic member mount not linked")
		}
		// Recompose the resource worker; resource identity and alias must survive.
		restarted := &resources.Workflow{Projects: projectFlow, Sharing: sharing, Store: projectrepo.New(db), Directories: store, Workspaces: workspaces}
		if err = restarted.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		p, _, err = receiver.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: p.Id, WorkspaceId: "b", ExpectedVersion: p.Version, MountConsent: "revoke"})
		if err != nil {
			t.Fatal(err)
		}
		old, err := store.GetMount(ctx, memberMount)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := sharing.Plan(ctx, "b", old.ID, old.Revision)
		if err != nil || plan.State != "unmounted" || plan.AccessKey != "" {
			t.Fatal("revoked mount consent still authorized Plan", plan.State, err)
		}
		if err = restarted.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if err = reconciler.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		// Re-consent releases then reuses this project's alias with a fresh mount.
		p, _, err = receiver.PutProjectMember(ctx, &pb.MemberRequest{ProjectId: p.Id, WorkspaceId: "b", ExpectedVersion: p.Version, MountConsent: "allow"})
		if err != nil {
			t.Fatal(err)
		}
		if err = restarted.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if err = reconciler.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if err = restarted.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		p, _, err = owner.GetProject(ctx, &pb.ProjectRequest{ProjectId: p.Id})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range p.Members {
			if m.WorkspaceId == "b" && m.MountId == memberMount {
				t.Fatal("consent recovery revived an old released mount")
			}
		}
		p, _, err = owner.DeleteProject(ctx, &pb.DeleteRequest{ProjectId: p.Id, ExpectedVersion: p.Version})
		if err != nil || p.State != "deleting" {
			t.Fatal("project deletion skipped resource barrier", p, err)
		}
		if _, err = sharing.Share(ctx, afs.ShareCommand{Owner: "a", WorkspaceID: "a", Name: resources.Alias(p.Id), RequestKey: "late", ProjectID: p.Id}); err == nil {
			t.Fatal("late share accepted after deletion fence")
		}
		if err = restarted.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if err = reconciler.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if err = restarted.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		p, _, err = owner.GetProject(ctx, &pb.ProjectRequest{ProjectId: p.Id})
		if err != nil || p.State != "deleted" || p.ResourceState != "released" {
			t.Fatal("project deletion did not settle", p, err)
		}
		directory, err := store.GetDirectory(ctx, firstBinding)
		if err != nil || directory.State != "revoked" || directory.ProviderDirectoryID == "" {
			t.Fatal("resource history lost", directory, err)
		}

		// Deletion before any resource reservation closes future creation as well.
		never, _, err := owner.CreateProject(ctx, &pb.CreateRequest{CoordinatorWorkspaceId: "a", Name: "delete before reserve", RequestKey: "never-reserve", SharedDirectory: true})
		if err != nil {
			t.Fatal(err)
		}
		never, _, err = owner.DeleteProject(ctx, &pb.DeleteRequest{ProjectId: never.Id, ExpectedVersion: never.Version})
		if err != nil {
			t.Fatal(err)
		}
		if err = restarted.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if _, err = sharing.Share(ctx, afs.ShareCommand{Owner: "a", WorkspaceID: "a", Name: resources.Alias(never.Id), RequestKey: "late-unreserved", ProjectID: never.Id}); err == nil {
			t.Fatal("late first share crossed deleted project fence")
		}
		// Unknown provider results retain one discoverable intent and block deletion
		// completion until the authorized operator supplies the provider reference.
		provider := sharing.Providers["shared-env"].(*memoryProvider)
		provider.Unknown = true
		unknown, _, err := owner.CreateProject(ctx, &pb.CreateRequest{CoordinatorWorkspaceId: "a", Name: "unknown share", RequestKey: "unknown-project", SharedDirectory: true})
		if err != nil {
			t.Fatal(err)
		}
		err = restarted.Reconcile(ctx, 100)
		if !errors.Is(err, afsDomain.ErrUnknownOutcome) {
			t.Fatal("unknown resource falsely settled", err)
		}
		calls := provider.Calls
		if err = restarted.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if provider.Calls != calls {
			t.Fatal("unknown resource allocated another directory")
		}
		unknown, _, err = owner.GetProject(ctx, &pb.ProjectRequest{ProjectId: unknown.Id})
		if err != nil || unknown.ResourceState != "unknown" {
			t.Fatal(unknown, err)
		}
		unknown, _, err = owner.DeleteProject(ctx, &pb.DeleteRequest{ProjectId: unknown.Id, ExpectedVersion: unknown.Version})
		if err != nil {
			t.Fatal(err)
		}
		if err = restarted.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if err = reconciler.Reconcile(ctx, 100); !errors.Is(err, afsDomain.ErrUnknownOutcome) {
			t.Fatal("unknown deletion fabricated a provider exit", err)
		}
		unknown, _, err = owner.GetProject(ctx, &pb.ProjectRequest{ProjectId: unknown.Id})
		if err != nil || unknown.State != "deleting" {
			t.Fatal("unknown cleanup lost project intent", unknown, err)
		}
		pending, err := store.GetDirectory(ctx, unknown.SharedBindingId)
		if err != nil {
			t.Fatal(err)
		}
		provider.Unknown = false
		if _, err = sharing.ResolveUnknown(ctx, "a", pending.BindingID, "found-project-directory", "private-directory-key", pending.Version); err != nil {
			t.Fatal(err)
		}
		if err = reconciler.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if err = restarted.Reconcile(ctx, 100); err != nil {
			t.Fatal(err)
		}
		unknown, _, err = owner.GetProject(ctx, &pb.ProjectRequest{ProjectId: unknown.Id})
		if err != nil || unknown.State != "deleted" || unknown.ResourceState != "released" {
			t.Fatal("unknown cleanup did not recover", unknown, err)
		}
	})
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
	teams.deny("a", true)
	plan, e = sharing.Plan(ctx, "b", next.Id, next.Revision)
	if e != nil || plan.State != "unmounted" || plan.AccessKey != "" {
		t.Fatal("revoked project owner still authorized mount", e)
	}
	teams.deny("a", false)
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

	t.Run("durable cross service project events", func(t *testing.T) { proveProjectEventDelivery(t, db, stopped.Id) })

}
