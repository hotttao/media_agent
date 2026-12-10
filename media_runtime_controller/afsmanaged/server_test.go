package afsmanaged

import (
	"context"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	raw "media_agent/hertz_gen/external/afs"
	pb "media_agent/hertz_gen/runtime/afsmanaged"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type providerFixture struct {
	mu               sync.Mutex
	mounts           map[string]*raw.MountInfo
	started, release chan struct{}
	mutations        int
}

func (f *providerFixture) ListMounts(context.Context, *raw.ListMountsRequest, ...grpc.CallOption) (*raw.ListMountsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := &raw.ListMountsResponse{}
	for _, v := range f.mounts {
		out.Mounts = append(out.Mounts, proto.Clone(v).(*raw.MountInfo))
	}
	return out, nil
}
func (f *providerFixture) Mount(_ context.Context, r *raw.MountRequest, _ ...grpc.CallOption) (*raw.MountResponse, error) {
	if f.started != nil {
		close(f.started)
		<-f.release
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	permission := raw.Permission_READ_WRITE
	if r.Readonly {
		permission = raw.Permission_READ_ONLY
	}
	f.mounts[r.Mountpoint] = &raw.MountInfo{Id: r.Id, Mountpoint: r.Mountpoint, Permission: permission}
	f.mutations++
	return &raw.MountResponse{}, nil
}
func (f *providerFixture) Unmount(_ context.Context, r *raw.UnmountRequest, _ ...grpc.CallOption) (*raw.UnmountResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.mounts, r.Mountpoint)
	f.mutations++
	return &raw.UnmountResponse{}, nil
}
func managedRequest(s *Server, epoch int64, mount, directory, state string) *pb.ApplyRequest {
	return &pb.ApplyRequest{ResourceUid: s.resourceUID, BootId: s.bootID, Name: "requirements", MountId: mount, AliasEpoch: epoch, Revision: 1, DirectoryId: directory, AccessKey: "private-secret", State: state, Access: "read_only"}
}
func TestAliasFencePersistsAcrossRestartAndNeverStoresKeys(t *testing.T) {
	root := t.TempDir()
	provider := &providerFixture{mounts: map[string]*raw.MountInfo{}}
	s, e := fixtureServer(context.Background(), "resource", root, "controller:9100", provider)
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range []*pb.ApplyRequest{managedRequest(s, 1, "old", "dir-old", "mounted"), managedRequest(s, 2, "old", "dir-old", "unmounted"), managedRequest(s, 3, "new", "dir-new", "mounted")} {
		if _, e = s.Apply(context.Background(), r); e != nil {
			t.Fatal(e)
		}
	}
	late := managedRequest(s, 2, "old", "dir-old", "unmounted")
	before := provider.mutations
	if _, e = s.Apply(context.Background(), late); status.Code(e) != codes.FailedPrecondition {
		t.Fatal("late unmount was not rejected", e)
	}
	if provider.mutations != before || provider.mounts["/mnt/afs/requirements"].Id != "dir-new" {
		t.Fatal("late unmount removed new alias")
	}
	body, e := os.ReadFile(filepath.Join(root, "requirements.json"))
	if e != nil || strings.Contains(string(body), "private-secret") {
		t.Fatal("journal leaked credentials", e)
	}
	restarted, e := fixtureServer(context.Background(), "resource", root, "controller:9100", provider)
	if e != nil {
		t.Fatal(e)
	}
	late.BootId = restarted.bootID
	if _, e = restarted.Apply(context.Background(), late); status.Code(e) != codes.FailedPrecondition {
		t.Fatal("restart lost alias high-water", e)
	}
	current := managedRequest(s, 4, "next", "dir-new", "unmounted")
	if _, e = restarted.Apply(context.Background(), current); status.Code(e) != codes.FailedPrecondition {
		t.Fatal("old boot mutated restarted sidecar", e)
	}
	current.BootId = restarted.bootID
	current.ResourceUid = "old-resource"
	if _, e = restarted.Apply(context.Background(), current); status.Code(e) != codes.FailedPrecondition {
		t.Fatal("old resource UID mutated replacement sidecar", e)
	}
}
func TestCancelledCallerDoesNotLetUnknownMountOvertakeRelease(t *testing.T) {
	provider := &providerFixture{mounts: map[string]*raw.MountInfo{}, started: make(chan struct{}), release: make(chan struct{})}
	s, e := fixtureServer(context.Background(), "resource", t.TempDir(), "controller:9100", provider)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	oldDone := make(chan error, 1)
	newDone := make(chan error, 1)
	go func() { _, e := s.Apply(ctx, managedRequest(s, 1, "old", "dir-old", "mounted")); oldDone <- e }()
	select {
	case <-provider.started:
	case <-time.After(time.Second):
		t.Fatal("provider mount did not start")
	}
	cancel()
	go func() {
		_, e := s.Apply(context.Background(), managedRequest(s, 2, "old", "dir-old", "unmounted"))
		newDone <- e
	}()
	select {
	case e := <-newDone:
		t.Fatal("release crossed in-flight mutation", e)
	case <-time.After(30 * time.Millisecond):
	}
	close(provider.release)
	if e = <-oldDone; e != nil {
		t.Fatal(e)
	}
	if e = <-newDone; e != nil {
		t.Fatal(e)
	}
	if len(provider.mounts) != 0 {
		t.Fatal("late mount survived confirmed alias release")
	}
}

func fixtureServer(ctx context.Context, uid, root, controller string, p *providerFixture) (*Server, error) {
	s, e := New(ctx, uid, root, controller, p)
	if e != nil {
		return nil, e
	}
	s.kernelMounted = func(path string) (bool, error) { p.mu.Lock(); defer p.mu.Unlock(); return p.mounts[path] != nil, nil }
	return s, nil
}
func TestUnmountRequiresKernelBarrierAndBlocksReuse(t *testing.T) {
	provider := &providerFixture{mounts: map[string]*raw.MountInfo{}}
	s, e := fixtureServer(context.Background(), "resource", t.TempDir(), "controller:9100", provider)
	if e != nil {
		t.Fatal(e)
	}
	// Inventory lost the row while the kernel still has an old mount.
	s.kernelMounted = func(string) (bool, error) { return true, nil }
	ctx, cancel := context.WithCancel(context.Background())
	s.operationContext = ctx
	done := make(chan error, 1)
	go func() {
		_, e := s.Apply(context.Background(), managedRequest(s, 2, "old", "dir-old", "unmounted"))
		done <- e
	}()
	select {
	case e := <-done:
		t.Fatal("inventory alone acknowledged unmount", e)
	case <-time.After(40 * time.Millisecond):
	}
	cancel()
	if e = <-done; e == nil {
		t.Fatal("unconfirmed kernel unmount accepted")
	}
	before := provider.mutations
	select {
	case <-s.RestartRequired():
	default:
		t.Fatal("residual kernel mount did not require provider restart")
	}
	if _, e = s.Apply(context.Background(), managedRequest(s, 3, "new", "dir-new", "mounted")); e == nil {
		t.Fatal("mounted over residual kernel alias")
	}
	if provider.mutations != before {
		t.Fatal("provider mutated before kernel barrier")
	}
}
func TestKernelInventoryUsesExactAliasPath(t *testing.T) {
	input := "1 0 0:1 / /mnt/afs/requirements-old rw - fuse.afs afs rw\n"
	if found, e := mountPresent(strings.NewReader(input), "/mnt/afs/requirements"); e != nil || found {
		t.Fatal(found, e)
	}
	if found, e := mountPresent(strings.NewReader(input), "/mnt/afs/requirements-old"); e != nil || !found {
		t.Fatal(found, e)
	}
}
