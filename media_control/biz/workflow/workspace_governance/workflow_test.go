package workspace_governance

import (
	"context"
	"errors"
	runtime "media_agent/media_control/biz/domain/runtime_environment"
	d "media_agent/media_control/biz/domain/workspace"
	"sort"
	"testing"
)

type fixture struct {
	hasWorkload, retireDone bool
	retireCalls             int
	rows                    map[string]d.ConfiguredWorkspace
	grants                  map[string][]d.InvocationGrant
	denied                  map[string]bool
	authError, callError    error
	callsDone, afsDone      bool
	afsCalls                int
}

func (f *fixture) GetGoverned(_ context.Context, id string) (*d.ConfiguredWorkspace, error) {
	v, ok := f.rows[id]
	if !ok {
		return nil, d.ErrNotFound
	}
	return &v, nil
}
func (f *fixture) ListGoverned(_ context.Context, after string, _ int) ([]d.ConfiguredWorkspace, error) {
	out := []d.ConfiguredWorkspace{}
	for id, v := range f.rows {
		if id > after && v.DesiredState != "deleted" {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Workspace.ID < out[j].Workspace.ID })
	return out, nil
}
func (f *fixture) SetLifecycle(_ context.Context, id, state string, version int64, _ string) error {
	v := f.rows[id]
	if v.Workspace.Version != version {
		return d.ErrConflict
	}
	v.DesiredState = state
	v.Workspace.Version++
	f.rows[id] = v
	return nil
}
func (f *fixture) InvocationGrants(_ context.Context, id string) ([]d.InvocationGrant, error) {
	return f.grants[id], nil
}
func (f *fixture) PutInvocationGrant(_ context.Context, g *d.InvocationGrant, expected int64) error {
	rows := f.grants[g.WorkspaceID]
	for i, v := range rows {
		if v.ID == g.ID {
			if v.Revision != expected {
				return d.ErrConflict
			}
			g.Revision++
			rows[i] = *g
			f.grants[g.WorkspaceID] = rows
			return nil
		}
	}
	if expected != 0 {
		return d.ErrConflict
	}
	f.grants[g.WorkspaceID] = append(rows, *g)
	return nil
}
func (f *fixture) Authorize(_ context.Context, user, team, _ string) (d.TeamAuthorization, error) {
	return d.TeamAuthorization{Allowed: !f.denied[user], TeamID: team, OrganizationID: "org"}, f.authError
}
func (f *fixture) ListTeams(context.Context, string) ([]string, error) { return nil, nil }
func (f *fixture) CheckAccess(_ context.Context, id, user, _ string) (bool, error) {
	return f.rows[id].OwnerUserID == user, nil
}
func (f *fixture) RunInTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
func (f *fixture) QuiesceWorkspace(context.Context, string) (bool, error) {
	return f.callsDone, f.callError
}
func (f *fixture) CleanupWorkspace(context.Context, string) (bool, error) {
	f.afsCalls++
	return f.afsDone, nil
}
func governanceFixture() (*Workflow, *fixture) {
	f := &fixture{rows: map[string]d.ConfiguredWorkspace{}, grants: map[string][]d.InvocationGrant{}, denied: map[string]bool{}}
	for _, id := range []string{"a", "b", "c"} {
		f.rows[id] = d.ConfiguredWorkspace{Workspace: d.Workspace{ID: id, OwnerUserID: id, TeamID: "team", OrganizationID: "org", DesiredState: "running", Version: 1}}
	}
	return &Workflow{Store: f, Teams: f, Access: f, Tx: f, Calls: f, AFS: f}, f
}
func TestInvocationIsExplicitAndPreservesOriginalAuthority(t *testing.T) {
	ctx := context.Background()
	w, f := governanceFixture()
	if d, e := w.Decide(ctx, "a", "a", "b"); e != nil || d.Allowed {
		t.Fatal("implicit cross-user invocation", d, e)
	}
	g, e := w.Grant(ctx, GrantCommand{UserID: "b", WorkspaceID: "b", SubjectType: "user", SubjectID: "a"})
	if e != nil {
		t.Fatal(e)
	}
	decision, e := w.Decide(ctx, "a", "a", "b")
	if e != nil || !decision.Allowed || decision.ExecutionUserID != "b" || decision.GrantID != g.ID {
		t.Fatal(decision, e)
	}
	if d, _ := w.Decide(ctx, "a", "b", "b"); d.Allowed {
		t.Fatal("spoofed root workspace accepted")
	}
	// B may call its own private C, but an invocation originating at A may not.
	if _, e = w.Grant(ctx, GrantCommand{UserID: "c", WorkspaceID: "c", SubjectType: "user", SubjectID: "b"}); e != nil {
		t.Fatal(e)
	}
	if d, _ := w.Decide(ctx, "a", "a", "c"); d.Allowed {
		t.Fatal("nested invocation borrowed the intermediate owner's private grant")
	}
	if _, e = w.Grant(ctx, GrantCommand{UserID: "b", WorkspaceID: "b", SubjectType: "user", SubjectID: "a", ExpectedRevision: g.Revision, Revoke: true}); e != nil {
		t.Fatal(e)
	}
	if d, _ := w.Decide(ctx, "a", "a", "b"); d.Allowed {
		t.Fatal("revoked grant still callable")
	}
	f.denied["a"] = true
	if d, _ := w.Decide(ctx, "a", "a", "a"); d.Allowed {
		t.Fatal("revoked owner still callable")
	}
}
func TestLifecycleWaitsForBothEffectsAndDoesNotTreatOutageAsRevocation(t *testing.T) {
	ctx := context.Background()
	w, f := governanceFixture()
	f.authError = errors.New("authorization transport unavailable")
	if e := w.Reconcile(ctx); e == nil || f.rows["a"].DesiredState != "running" {
		t.Fatal("auth outage suspended workspace", e)
	}
	f.authError = nil
	if _, e := w.Delete(ctx, "a", "a", 1); e != nil {
		t.Fatal(e)
	}
	f.callError = errors.New("gateway offline")
	if e := w.Reconcile(ctx); e == nil || f.afsCalls != 1 {
		t.Fatal("call failure blocked AFS cleanup", e)
	}
	f.callError = nil
	f.callsDone = true
	if e := w.Reconcile(ctx); e != nil || f.rows["a"].DesiredState != "deleting" {
		t.Fatal("deleted before unmount acknowledgement", e)
	}
	f.afsDone = true
	if e := w.Reconcile(ctx); e != nil || f.rows["a"].DesiredState != "deleted" {
		t.Fatal("cleanup did not complete", e)
	}
	f.denied["b"] = true
	if e := w.Reconcile(ctx); e != nil || f.rows["b"].DesiredState != "access_suspended" {
		t.Fatal("lost owner authority not suspended", e)
	}
}

func (f *fixture) Workload(context.Context, string) (*runtime.WorkloadTarget, error) {
	if !f.hasWorkload {
		return nil, runtime.ErrNotFound
	}
	return &runtime.WorkloadTarget{Spec: []byte(`{}`)}, nil
}
func (f *fixture) RetireWorkspace(context.Context, string, string) (bool, error) {
	f.retireCalls++
	return f.retireDone, nil
}
func TestDeletionWaitsForNativeRetirementAfterCallAndMountBarriers(t *testing.T) {
	ctx := context.Background()
	w, f := governanceFixture()
	w.Workloads = f
	f.hasWorkload = true
	if _, e := w.Delete(ctx, "a", "a", 1); e != nil {
		t.Fatal(e)
	}
	if e := w.Reconcile(ctx); e != nil || f.retireCalls != 0 {
		t.Fatal("runtime retired before cleanup barrier", e)
	}
	f.callsDone = true
	f.afsDone = true
	if e := w.Reconcile(ctx); e != nil || f.rows["a"].DesiredState != "retiring" || f.retireCalls != 1 {
		t.Fatal("deletion ignored pending compute", e)
	}
	f.retireDone = true
	if e := w.Reconcile(ctx); e != nil || f.rows["a"].DesiredState != "deleted" {
		t.Fatal("native retirement did not settle deletion", e)
	}
}
