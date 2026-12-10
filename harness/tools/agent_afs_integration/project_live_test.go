package agent_afs_integration

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"media_agent/hertz_gen/config"
	managed "media_agent/hertz_gen/runtime/afsmanaged"
	contract "media_agent/hertz_infra/agentworkload"
	gateway "media_agent/media_agent_gateway/biz/shared/client"
	"media_agent/media_control/biz/dal"
	afsrepo "media_agent/media_control/biz/dal/repo/afs_binding"
	envrepo "media_agent/media_control/biz/dal/repo/runtime_environment"
	projectrepo "media_agent/media_control/biz/dal/repo/teamwork"
	wsrepo "media_agent/media_control/biz/dal/repo/workspace"
	d "media_agent/media_control/biz/domain/afs_binding"
	env "media_agent/media_control/biz/domain/runtime_environment"
	ws "media_agent/media_control/biz/domain/workspace"
	"media_agent/media_control/biz/shared/secret"
	afs "media_agent/media_control/biz/workflow/afs_sharing"
	projects "media_agent/media_control/biz/workflow/teamwork_project"
	resources "media_agent/media_control/biz/workflow/teamwork_resources"
)

type liveProjectRuntime struct {
	workflow *afs.Workflow
	peers    map[string]managed.ManagedFuseClient
	uids     map[string]string
}

func (r *liveProjectRuntime) Instances(_ context.Context, id string) ([]d.RuntimeInstance, bool, error) {
	uid, ok := r.uids[id]
	if !ok {
		return nil, false, fmt.Errorf("unknown fixture workspace")
	}
	return []d.RuntimeInstance{{WorkspaceID: id, ReplicaID: "0", IncarnationID: uid, Admission: "active"}}, true, nil
}
func (r *liveProjectRuntime) Apply(ctx context.Context, owner, mount string, revision int64, i d.RuntimeInstance) (d.MountObservation, error) {
	p, e := r.workflow.Plan(ctx, owner, mount, revision)
	if e != nil {
		return d.MountObservation{}, e
	}
	uid, ok := r.uids[p.WorkspaceID]
	if !ok || i.IncarnationID != uid {
		return d.MountObservation{}, fmt.Errorf("fixture incarnation changed")
	}
	plan := gateway.AFSMountPlan{ResourceUID: uid, MountID: mount, AliasEpoch: p.AliasEpoch, Revision: revision, DirectoryID: p.DirectoryID, AccessKey: p.AccessKey, Name: p.Name, Access: string(p.Access), State: p.State}
	if e = gateway.ReconcileManagedAFS(ctx, r.peers[p.WorkspaceID], plan); e != nil {
		return d.MountObservation{}, e
	}
	return d.MountObservation{MountID: mount, AliasEpoch: p.AliasEpoch, DesiredRevision: revision, InstanceID: i.ReplicaID, IncarnationID: i.IncarnationID, State: p.State}, nil
}

// Called inside the existing real Docker/FUSE fixture, before its workloads
// retire. It joins actual Project/Saga/AFS PostgreSQL facts to native mounts;
// successful RPC alone is never used as the file-access assertion.
func proveLiveProjectResources(t *testing.T, ctx context.Context, environment string, provider afs.Provider, specs []contract.Spec, agents []string, peers []managed.ManagedFuseClient) {
	t.Helper()
	dsn := os.Getenv("MEDIA_CONTROL_AFS_TEST_DSN")
	if dsn == "" {
		t.Skip("Control PostgreSQL is required for combined project/FUSE acceptance")
	}
	admin, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	schema := "live_project_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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
	now := time.Now().UTC()
	workspaces, placement, store, projectStore := wsrepo.New(db), envrepo.New(db), afsrepo.New(db), projectrepo.New(db)
	if e = placement.CreateEnvironment(ctx, &env.Environment{ID: environment, Name: environment, Endpoint: "http://fixture", CapacityJSON: "{}", Status: env.StatusActive, Version: 1, CreatedAt: now, UpdatedAt: now}); e != nil {
		t.Fatal(e)
	}
	owners := []string{"a", "b"}
	runtime := &liveProjectRuntime{peers: map[string]managed.ManagedFuseClient{}, uids: map[string]string{}}
	for n, spec := range specs {
		runtime.peers[spec.WorkspaceID] = peers[n]
		runtime.uids[spec.WorkspaceID] = docker(t, "inspect", "--format", "{{.Id}}", agents[n])
		if e = workspaces.Create(ctx, &ws.Workspace{ID: spec.WorkspaceID, OwnerUserID: owners[n], CreatedBy: owners[n], TeamID: "team-" + owners[n], OrganizationID: "org", Name: spec.WorkspaceID, DesiredState: "running", Version: 1, CreatedAt: now, UpdatedAt: now}, &ws.AgentConfiguration{ID: spec.AgentConfigID, WorkspaceID: spec.WorkspaceID, AgentID: "codex", AgentType: "codex", Version: 1, CreatedAt: now, UpdatedAt: now}); e != nil {
			t.Fatal(e)
		}
		if e = placement.UpsertPlacement(ctx, &env.Placement{WorkspaceID: spec.WorkspaceID, EnvironmentID: environment, Status: env.PlacementPlaced, Version: 1, UpdatedAt: now}, 0); e != nil {
			t.Fatal(e)
		}
	}
	teams := &projectTeams{Denied: map[string]bool{}}
	project := &projects.Workflow{Store: projectStore, Workspaces: workspaces, Teams: teams, Tx: dal.NewTxRunner(db)}
	sharing := &afs.Workflow{Projects: project, Runtime: runtime, Store: store, Bindings: store, Workspaces: workspaces, Placements: placement, Teams: teams, Providers: map[string]afs.Provider{environment: provider}, Secrets: secret.New("live-project-fixture"), KeyVersion: "v1", Tx: dal.NewTxRunner(db)}
	runtime.workflow = sharing
	saga := &resources.Workflow{Projects: project, Sharing: sharing, Store: projectStore, Directories: store, Workspaces: workspaces}
	mounts := &afs.Reconciler{Workflow: sharing, Runtime: runtime, Lookup: workspaces}
	p, e := project.Create(ctx, projects.CreateCommand{Actor: "a", CoordinatorWorkspaceID: specs[0].WorkspaceID, Name: "Live project", RequestKey: "live", SharedDirectory: true})
	if e != nil {
		t.Fatal(e)
	}
	p, _, e = project.SetMember(ctx, projects.MemberCommand{Actor: "a", ProjectID: p.ID, WorkspaceID: specs[1].WorkspaceID, ExpectedVersion: p.Version})
	if e != nil {
		t.Fatal(e)
	}
	p, _, e = project.SetMember(ctx, projects.MemberCommand{Actor: "b", ProjectID: p.ID, WorkspaceID: specs[1].WorkspaceID, ExpectedVersion: p.Version, Confirm: true})
	if e != nil {
		t.Fatal(e)
	}
	reconcile := func() {
		t.Helper()
		if e = saga.Reconcile(ctx, 100); e != nil {
			t.Fatal(e)
		}
		if e = mounts.Reconcile(ctx, 100); e != nil {
			t.Fatal(e)
		}
		if e = saga.Reconcile(ctx, 100); e != nil {
			t.Fatal(e)
		}
		p, _, e = project.Get(ctx, "a", p.ID)
		if e != nil {
			t.Fatal(e)
		}
	}
	reconcile()
	if p.ResourceState != "needs_consent" {
		t.Fatal("missing mount consent falsely ready", p.ResourceState)
	}
	alias := resources.Alias(p.ID)
	file := "/mnt/afs/" + alias + "/project.txt"
	if e = exec.CommandContext(ctx, "docker", "exec", agents[1], "cat", file).Run(); e == nil {
		t.Fatal("recipient read without mount consent")
	}
	p, _, e = project.SetMember(ctx, projects.MemberCommand{Actor: "b", ProjectID: p.ID, WorkspaceID: specs[1].WorkspaceID, ExpectedVersion: p.Version, MountConsent: "allow"})
	if e != nil {
		t.Fatal(e)
	}
	reconcile()
	if p.ResourceState != "ready" {
		t.Fatal("actual mounts did not reach ready", p.ResourceState)
	}
	docker(t, "exec", agents[0], "sh", "-c", `printf 'project owner bytes' > "$1"`, "fixture", file)
	eventually(t, func() error {
		out, e := exec.CommandContext(ctx, "docker", "exec", agents[1], "cat", file).CombinedOutput()
		if e != nil {
			return e
		}
		if string(out) != "project owner bytes" {
			return fmt.Errorf("shared project bytes mismatch")
		}
		return nil
	})
	docker(t, "exec", agents[1], "sh", "-c", `printf 'recipient update' > "$1"`, "fixture", file)
	eventually(t, func() error {
		out, e := exec.CommandContext(ctx, "docker", "exec", agents[0], "cat", file).CombinedOutput()
		if e != nil {
			return e
		}
		if string(out) != "recipient update" {
			return fmt.Errorf("shared recipient bytes mismatch")
		}
		return nil
	})
	// Rebuilding the Saga object must recover the same persisted directory/mounts.
	saga = &resources.Workflow{Projects: project, Sharing: sharing, Store: projectStore, Directories: store, Workspaces: workspaces}
	binding := p.SharedBindingID
	reconcile()
	if p.SharedBindingID != binding {
		t.Fatal("worker rebuild reallocated directory")
	}
	p, _, e = project.SetMember(ctx, projects.MemberCommand{Actor: "b", ProjectID: p.ID, WorkspaceID: specs[1].WorkspaceID, ExpectedVersion: p.Version, MountConsent: "revoke"})
	if e != nil {
		t.Fatal(e)
	}
	reconcile()
	if e = exec.CommandContext(ctx, "docker", "exec", agents[1], "cat", file).Run(); e == nil {
		t.Fatal("recipient kept project path after revocation")
	}
	if got := docker(t, "exec", agents[0], "cat", file); got != "recipient update" {
		t.Fatal("revocation deleted owner bytes")
	}
	p, e = project.Delete(ctx, "a", p.ID, p.Version)
	if e != nil || p.State != "deleting" {
		t.Fatal(p, e)
	}
	reconcile()
	if p.State != "deleted" || p.ResourceState != "released" {
		t.Fatal("deletion crossed native release barrier", p.State, p.ResourceState)
	}
	if e = exec.CommandContext(ctx, "docker", "exec", agents[0], "cat", file).Run(); e == nil {
		t.Fatal("coordinator kept path after project release")
	}
	if got := docker(t, "exec", agents[0], "cat", "/mnt/afs/requirements/spec.md"); got != "shared bytes" {
		t.Fatal("project cleanup affected unrelated directory")
	}
	t.Log("actual Project/Saga/PostgreSQL/native FUSE consent, shared writes, recovery and deletion passed")
}
