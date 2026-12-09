package agent_afs_integration

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/google/uuid"
	"media_agent/hertz_gen/config"
	sdk "media_agent/hertz_gen/media_control/afs_sharing_service"
	pb "media_agent/hertz_gen/model/media_control/afs_sharing"
	"media_agent/media_control/biz/dal"
	repo "media_agent/media_control/biz/dal/repo/afs_binding"
	envrepo "media_agent/media_control/biz/dal/repo/runtime_environment"
	wsrepo "media_agent/media_control/biz/dal/repo/workspace"
	d "media_agent/media_control/biz/domain/afs_binding"
	env "media_agent/media_control/biz/domain/runtime_environment"
	ws "media_agent/media_control/biz/domain/workspace"
	handler "media_agent/media_control/biz/handler/afs_sharing"
	"media_agent/media_control/biz/middleware"
	router "media_agent/media_control/biz/router/afs_sharing"
	"media_agent/media_control/biz/shared/secret"
	flow "media_agent/media_control/biz/workflow/afs_sharing"
)

type memoryProvider struct {
	Calls   int
	Unknown bool
}

func (p *memoryProvider) CreateDirectory(context.Context) (d.ProviderDirectory, error) {
	p.Calls++
	if p.Unknown {
		return d.ProviderDirectory{}, d.ErrUnknownOutcome
	}
	return d.ProviderDirectory{ID: uuid.NewString(), AccessKey: "private-directory-key", Permission: d.ReadWrite}, nil
}
func (p *memoryProvider) ValidateDirectory(_ context.Context, id, key string) (d.ProviderDirectory, error) {
	if key != "private-directory-key" {
		return d.ProviderDirectory{}, d.ErrForbidden
	}
	return d.ProviderDirectory{ID: id, AccessKey: key, Permission: d.ReadWrite}, nil
}
func (p *memoryProvider) RevokeSessions(context.Context, string, string) error { return nil }

type mountRuntime struct {
	Incarnation string
	FailReplica string
}

func (r *mountRuntime) Instances(_ context.Context, workspace string) ([]d.RuntimeInstance, bool, error) {
	return []d.RuntimeInstance{{WorkspaceID: workspace, ReplicaID: "0", IncarnationID: r.Incarnation, Admission: "active"}, {WorkspaceID: workspace, ReplicaID: "1", IncarnationID: r.Incarnation, Admission: "active"}}, true, nil
}
func (r *mountRuntime) Apply(_ context.Context, owner, mount string, revision int64, i d.RuntimeInstance) (d.MountObservation, error) {
	if i.ReplicaID == r.FailReplica {
		return d.MountObservation{}, errors.New("offline")
	}
	return d.MountObservation{MountID: mount, DesiredRevision: revision, InstanceID: i.ReplicaID, IncarnationID: i.IncarnationID, State: "unmounted"}, nil
}

// reflectRuntime obtains the actual desired plan instead of claiming every
// mount succeeded; it exercises Control's version and current-grant checks.
type reflectRuntime struct {
	mountRuntime
	Workflow *flow.Workflow
	Owner    string
}

func (r *reflectRuntime) Apply(ctx context.Context, owner, mount string, revision int64, i d.RuntimeInstance) (d.MountObservation, error) {
	if i.ReplicaID == r.FailReplica {
		return d.MountObservation{}, errors.New("offline")
	}
	plan, e := r.Workflow.Plan(ctx, owner, mount, revision)
	if e != nil {
		return d.MountObservation{}, e
	}
	return d.MountObservation{MountID: mount, DesiredRevision: revision, InstanceID: i.ReplicaID, IncarnationID: i.IncarnationID, State: plan.State}, nil
}
func TestControlHTTPAuthorizationProvisioningAndAllIncarnations(t *testing.T) {
	dsn := os.Getenv("MEDIA_CONTROL_AFS_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated Control PostgreSQL required")
	}
	// Reconciliation scans every directory. A private schema prevents stale or
	// concurrently running fixture directories from becoming fake provider work.
	admin, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	schema := "afs_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, e = admin.Exec("CREATE SCHEMA " + schema); e != nil {
		_ = admin.Close()
		t.Fatal(e)
	}
	t.Cleanup(func() { _, _ = admin.Exec("DROP SCHEMA " + schema + " CASCADE"); _ = admin.Close() })
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, e := url.Parse(dsn)
		if e != nil {
			t.Fatal(e)
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		dsn = u.String()
	} else {
		dsn += " search_path=" + schema
	}
	cfg := &config.DatabaseConfig{Enabled: true, Driver: "postgres", Dsn: dsn, MigrateOnStart: true}
	if e := dal.Migrate("../../../media_control/migrations", cfg); e != nil {
		t.Fatal(e)
	}
	db, e := dal.NewDB(cfg)
	if e != nil {
		t.Fatal(e)
	}
	sql, _ := db.DB()
	t.Cleanup(func() { _ = sql.Close() })
	ctx := context.Background()
	now := time.Now().UTC()
	owner, workspace, environment, organization := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	workspaces, placements, store := wsrepo.New(db), envrepo.New(db), repo.New(db)
	if e = workspaces.Create(ctx, &ws.Workspace{ID: workspace, OwnerUserID: owner, CreatedBy: owner, OrganizationID: organization, TeamID: uuid.NewString(), Name: "AFS", DesiredState: "running", Version: 1, CreatedAt: now, UpdatedAt: now}, &ws.AgentConfiguration{ID: uuid.NewString(), WorkspaceID: workspace, AgentID: "agent", AgentType: "codex", Version: 1, CreatedAt: now, UpdatedAt: now}); e != nil {
		t.Fatal(e)
	}
	if e = placements.CreateEnvironment(ctx, &env.Environment{ID: environment, Name: "afs-test", Endpoint: "http://fixture", CapacityJSON: "{}", Status: env.StatusActive, Version: 1, CreatedAt: now, UpdatedAt: now}); e != nil {
		t.Fatal(e)
	}
	if e = placements.UpsertPlacement(ctx, &env.Placement{WorkspaceID: workspace, EnvironmentID: environment, Status: env.PlacementPlaced, Version: 1, UpdatedAt: now}, 0); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		db.Exec("DELETE FROM afs_mount_observations WHERE mount_id IN(SELECT id FROM afs_workspace_mounts WHERE workspace_id=?)", workspace)
		db.Exec("DELETE FROM afs_workspace_mounts WHERE workspace_id=?", workspace)
		db.Exec("DELETE FROM afs_directory_grants WHERE binding_id IN(SELECT binding_id FROM afs_shared_directories WHERE owner_workspace_id=?)", workspace)
		db.Exec("DELETE FROM afs_shared_directories WHERE owner_workspace_id=?", workspace)
		db.Exec("DELETE FROM afs_bindings WHERE workspace_id=?", workspace)
		db.Exec("DELETE FROM workspaces WHERE id=?", workspace)
		db.Exec("DELETE FROM runtime_environments WHERE id=?", environment)
	})
	provider := &memoryProvider{}
	runtime := &reflectRuntime{mountRuntime: mountRuntime{Incarnation: "inc-1", FailReplica: "1"}, Owner: owner}
	w := &flow.Workflow{Runtime: runtime, Store: store, Bindings: store, Workspaces: workspaces, Placements: placements, Providers: map[string]flow.Provider{environment: provider}, Secrets: secret.New("fixture-encryption-key"), KeyVersion: "test-v1", Tx: dal.NewTxRunner(db)}
	runtime.Workflow = w
	reconciler := &flow.Reconciler{Workflow: w, Runtime: runtime, Lookup: workspaces}
	middleware.Configure("fixture-jwt", "fixture-internal")
	middleware.ConfigureAFSGateway("fixture-gateway")
	handler.Configure(w)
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
	client, e := sdk.NewAfsSharingServiceClient(endpoint.URL, sdk.WithHeader(http.Header{"X-Control-Service-Token": {"fixture-internal"}, "X-Control-Acting-User-ID": {owner}}))
	if e != nil {
		t.Fatal(e)
	}
	created, _, e := client.ShareDirectory(ctx, &pb.ShareRequest{WorkspaceId: workspace, Name: "requirements", RequestKey: "create"})
	if e != nil {
		t.Fatal(e)
	}
	if created.State != "pending" {
		t.Fatal("creation pretended to mount")
	}
	if exists, e := store.HasWorkspaceResources(ctx, workspace); e != nil || !exists {
		t.Fatal("native resource cleanup guard failed", e)
	}

	second, _, e := client.ShareDirectory(ctx, &pb.ShareRequest{WorkspaceId: workspace, Name: "requirements", RequestKey: "same-name-retry"})
	if e != nil || second.Id != created.Id {
		t.Fatal("duplicate share", e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	mounts, _, e := client.ListMounts(ctx, &pb.WorkspaceRequest{WorkspaceId: workspace})
	if e != nil || len(mounts.Mounts) != 1 {
		t.Fatal(e)
	}
	mount := mounts.Mounts[0]
	if mount.ObservedState != "error" {
		t.Fatal("partial replica failure reported ready", mount.ObservedState)
	}
	runtime.FailReplica = ""
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	mounts, _, e = client.ListMounts(ctx, &pb.WorkspaceRequest{WorkspaceId: workspace})
	if e != nil || mounts.Mounts[0].ObservedState != "mounted" {
		t.Fatal("mount did not converge", e)
	}
	runtime.Incarnation = "inc-2"
	if got := w.ObservedMountState(ctx, &d.WorkspaceMount{ID: mount.Id, WorkspaceID: workspace, Revision: mount.Revision, State: "active"}); got != "pending" {
		t.Fatal("old incarnation reused as ready", got)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	request, _ := http.NewRequest("GET", endpoint.URL+"/internal/afs/mounts/"+mount.Id+"/plan?desired_revision=1", nil)
	request.Header.Set("X-Control-Service-Token", "fixture-internal")
	request.Header.Set("X-Control-Acting-User-ID", owner)
	denied, e := http.DefaultClient.Do(request)
	if e != nil {
		t.Fatal(e)
	}
	_, _ = io.Copy(io.Discard, denied.Body)
	_ = denied.Body.Close()
	if denied.StatusCode != 403 {
		t.Fatal("private plan allowed without Gateway credential", denied.StatusCode)
	}
	stranger, _ := sdk.NewAfsSharingServiceClient(endpoint.URL, sdk.WithHeader(http.Header{"X-Control-Service-Token": {"fixture-internal"}, "X-Control-Acting-User-ID": {"other-user"}}))
	if _, _, e = stranger.GetDirectory(ctx, &pb.DirectoryRequest{BindingId: created.Id}); e == nil {
		t.Fatal("foreign user read directory")
	}
	current, _, e := client.GetDirectory(ctx, &pb.DirectoryRequest{BindingId: created.Id})
	if e != nil {
		t.Fatal(e)
	}
	wire, _ := http.NewRequest("GET", endpoint.URL+"/api/v1/afs/shares/"+created.Id, nil)
	wire.Header = request.Header.Clone()
	public, e := http.DefaultClient.Do(wire)
	if e != nil {
		t.Fatal(e)
	}
	body, _ := io.ReadAll(public.Body)
	_ = public.Body.Close()
	if bytes.Contains(body, []byte("private-directory-key")) || bytes.Contains(body, []byte("ciphertext")) {
		t.Fatal("public resource leaked credentials")
	}
	if _, _, e = client.RevokeDirectory(ctx, &pb.RevokeRequest{BindingId: created.Id, ExpectedVersion: current.Version}); e != nil {
		t.Fatal(e)
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	current, _, e = client.GetDirectory(ctx, &pb.DirectoryRequest{BindingId: created.Id})
	if e != nil || current.State != "revoked" {
		t.Fatal("revocation not confirmed", e)
	}
	if provider.Calls != 1 {
		t.Fatal("recovery created extra physical directories", provider.Calls)
	}
	// A lost provider response is durable unknown, not automatic re-creation.
	provider.Unknown = true
	unknown, e := w.Share(ctx, flow.ShareCommand{Owner: owner, WorkspaceID: workspace, Name: "unknown", RequestKey: "unknown"})
	if e != nil {
		t.Fatal(e)
	}
	if e = w.Provision(ctx, unknown.BindingID); !errors.Is(e, d.ErrUnknownOutcome) {
		t.Fatal(e)
	}
	before := provider.Calls
	if e = w.Provision(ctx, unknown.BindingID); e != nil {
		t.Fatal(e)
	}
	if provider.Calls != before {
		t.Fatal("unknown creation retried irreversibly")
	}
	unknown, e = store.GetDirectory(ctx, unknown.BindingID)
	if e != nil || unknown.State != "unknown" {
		t.Fatal("unknown result not visible", e)
	}
	if _, e = w.ResolveUnknown(ctx, owner, unknown.BindingID, "discovered-dir", "private-directory-key", unknown.Version); e != nil {
		t.Fatal(e)
	}
	// Logical exit prevents fresh plans immediately, then revokes and confirms every mount.
	if e = db.Exec("UPDATE workspaces SET desired_state='deleting',version=version+1 WHERE id=?", workspace).Error; e != nil {
		t.Fatal(e)
	}
	if done, e := w.CleanupWorkspace(ctx, workspace); e != nil || done {
		t.Fatal("cleanup pretended to have confirmed runtime unmount", e)
	}
	if _, e = w.Share(ctx, flow.ShareCommand{Owner: owner, WorkspaceID: workspace, Name: "late", RequestKey: "late"}); e == nil {
		t.Fatal("deleting workspace accepted new share")
	}
	if e = reconciler.Reconcile(ctx, 100); e != nil {
		t.Fatal(e)
	}
	if done, e := w.CleanupWorkspace(ctx, workspace); e != nil || !done {
		t.Fatal("workspace AFS cleanup did not converge", e)
	}

}
