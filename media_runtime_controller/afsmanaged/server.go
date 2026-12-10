// Package afsmanaged fences native FUSE mutations before they reach the external
// provider. It is a runtime protocol adapter and owns no business authorization.
package afsmanaged

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"io"
	raw "media_agent/hertz_gen/external/afs"
	pb "media_agent/hertz_gen/runtime/afsmanaged"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var safeAlias = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

type entry struct {
	MountID         string
	Epoch, Revision int64
	Fingerprint     string
}
type Server struct {
	pb.UnimplementedManagedFuseServer
	mu                                         sync.Mutex
	resourceUID, bootID, stateRoot, controller string
	provider                                   raw.FuseServiceClient
	poisoned                                   bool
	operationContext                           context.Context
	kernelMounted                              func(string) (bool, error)
	restart                                    chan struct{}
	restartOnce                                sync.Once
}

func New(ctx context.Context, resourceUID, stateRoot, controller string, provider raw.FuseServiceClient) (*Server, error) {
	if resourceUID == "" || !filepath.IsAbs(stateRoot) || stateRoot == "/" || controller == "" || provider == nil {
		return nil, errors.New("invalid managed FUSE runtime")
	}
	if e := os.MkdirAll(stateRoot, 0700); e != nil {
		return nil, e
	}
	info, e := os.Lstat(stateRoot)
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid managed FUSE state directory")
	}
	if e = os.Chmod(stateRoot, 0700); e != nil {
		return nil, e
	}
	return &Server{resourceUID: resourceUID, bootID: uuid.NewString(), stateRoot: stateRoot, controller: controller, provider: provider, operationContext: ctx, kernelMounted: mountedInKernel, restart: make(chan struct{})}, nil
}
func (s *Server) Identity(context.Context, *pb.IdentityRequest) (*pb.IdentityResponse, error) {
	return &pb.IdentityResponse{ResourceUid: s.resourceUID, BootId: s.bootID}, nil
}
func fingerprint(r *pb.ApplyRequest) string {
	b, _ := json.Marshal([]string{r.MountId, r.DirectoryId, r.State, r.Access})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (s *Server) load(name string) (entry, error) {
	path := filepath.Join(s.stateRoot, name+".json")
	info, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return entry{}, nil
	}
	if e != nil || !info.Mode().IsRegular() {
		return entry{}, errors.New("managed FUSE journal unavailable")
	}
	body, e := os.ReadFile(path)
	if e != nil {
		return entry{}, e
	}
	var v entry
	if json.Unmarshal(body, &v) != nil || v.Epoch < 1 || v.Revision < 1 || v.MountID == "" || v.Fingerprint == "" {
		return entry{}, errors.New("managed FUSE journal corrupt")
	}
	return v, nil
}
func (s *Server) save(name string, v entry) error {
	body, e := json.Marshal(v)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(s.stateRoot, ".journal-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(body)
	}
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	if e = os.Rename(tmp, filepath.Join(s.stateRoot, name+".json")); e != nil {
		return e
	}
	dir, e := os.Open(s.stateRoot)
	if e != nil {
		return e
	}
	defer dir.Close()
	return dir.Sync()
}
func (s *Server) Apply(ctx context.Context, r *pb.ApplyRequest) (*pb.ApplyResponse, error) {
	if r.ResourceUid != s.resourceUID || r.BootId != s.bootID {
		return nil, status.Error(codes.FailedPrecondition, "managed FUSE runtime identity changed")
	}
	if !safeAlias.MatchString(r.Name) || r.MountId == "" || r.AliasEpoch < 1 || r.Revision < 1 || r.State != "mounted" && r.State != "unmounted" {
		return nil, status.Error(codes.InvalidArgument, "invalid managed FUSE command")
	}
	if r.State == "mounted" && (r.DirectoryId == "" || r.AccessKey == "" || r.Access != "read_only" && r.Access != "read_write") {
		return nil, status.Error(codes.InvalidArgument, "invalid managed FUSE mount")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := ctx.Err(); e != nil {
		return nil, status.FromContextError(e).Err()
	}
	if s.poisoned {
		return nil, status.Error(codes.Unavailable, "provider outcome unknown; restart sidecar before further mutations")
	}
	previous, e := s.load(r.Name)
	if e != nil {
		return nil, status.Error(codes.Internal, "managed FUSE journal unavailable")
	}
	hash := fingerprint(r)
	if r.AliasEpoch < previous.Epoch || r.AliasEpoch == previous.Epoch && (r.MountId != previous.MountID || r.Revision < previous.Revision || r.Revision == previous.Revision && hash != previous.Fingerprint) {
		return nil, status.Error(codes.FailedPrecondition, "stale managed FUSE command")
	}
	if e = s.save(r.Name, entry{MountID: r.MountId, Epoch: r.AliasEpoch, Revision: r.Revision, Fingerprint: hash}); e != nil {
		return nil, status.Error(codes.Internal, "managed FUSE journal commit failed")
	}
	// A cancelled caller must not release this serialization barrier while a raw
	// provider mutation might still complete. Only runtime shutdown cancels it.
	if e = s.reconcile(s.operationContext, r); e != nil {
		return nil, e
	}
	return &pb.ApplyResponse{MountId: r.MountId, AliasEpoch: r.AliasEpoch, Revision: r.Revision, State: r.State}, nil
}
func (s *Server) mounts(ctx context.Context) ([]*raw.MountInfo, error) {
	read, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	v, e := s.provider.ListMounts(read, &raw.ListMountsRequest{})
	if e != nil {
		return nil, status.Error(codes.Unavailable, "FUSE inventory unavailable")
	}
	return v.Mounts, nil
}
func (s *Server) mutate(err error) error {
	if err != nil {
		s.poisoned = true
		s.requestRestart()
		return status.Error(codes.Unavailable, "FUSE mutation outcome unknown")
	}
	return nil
}
func (s *Server) reconcile(ctx context.Context, r *pb.ApplyRequest) error {
	path := "/mnt/afs/" + r.Name
	if info, e := os.Lstat(path); e == nil && info.Mode()&os.ModeSymlink != 0 {
		return status.Error(codes.FailedPrecondition, "FUSE alias must not be a symlink")
	} else if e != nil && !errors.Is(e, os.ErrNotExist) {
		return status.Error(codes.Unavailable, "FUSE mount path unavailable")
	}
	mounts, e := s.mounts(ctx)
	if e != nil {
		return e
	}
	var existing *raw.MountInfo
	for _, m := range mounts {
		if m.Mountpoint == path {
			existing = m
			break
		}
	}
	desired := raw.Permission_READ_ONLY
	if r.Access == "read_write" {
		desired = raw.Permission_READ_WRITE
	}
	if existing != nil && existing.Id != r.DirectoryId {
		return status.Error(codes.FailedPrecondition, "FUSE alias belongs to a different directory")
	}
	if existing != nil && (r.State == "unmounted" || existing.Permission != desired) {
		_, e = s.provider.Unmount(ctx, &raw.UnmountRequest{Mountpoint: path})
		if e = s.mutate(e); e != nil {
			return e
		}
		existing = nil
	}
	if r.State == "mounted" && existing == nil {
		mounted, err := s.kernelMounted(path)
		if err != nil || mounted {
			return status.Error(codes.Unavailable, "kernel mount still converging")
		}

		_, e = s.provider.Mount(ctx, &raw.MountRequest{Id: r.DirectoryId, AccessKey: r.AccessKey, Mountpoint: path, ControllerAddr: s.controller, Readonly: r.Access == "read_only"})
		if e = s.mutate(e); e != nil {
			return e
		}
	}
	mounts, e = s.mounts(ctx)
	if e != nil {
		return e
	}
	for _, m := range mounts {
		if m.Mountpoint == path {
			if r.State == "mounted" && m.Id == r.DirectoryId && m.Permission == desired {
				return s.verifyKernel(ctx, path, true)
			}
			return status.Error(codes.FailedPrecondition, "FUSE observation does not match desired state")
		}
	}
	if r.State == "unmounted" {
		return s.verifyKernel(ctx, path, false)
	}
	return status.Error(codes.Unavailable, "FUSE mount not observed")
}

func mountedInKernel(path string) (bool, error) {
	f, e := os.Open("/proc/self/mountinfo")
	if e != nil {
		return false, e
	}
	defer f.Close()
	return mountPresent(f, path)
}
func mountPresent(input io.Reader, path string) (bool, error) {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) > 5 && fields[4] == path {
			return true, nil
		}
	}
	return false, scanner.Err()
}
func (s *Server) verifyKernel(ctx context.Context, path string, want bool) error {
	check, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		actual, e := s.kernelMounted(path)
		if e != nil {
			return status.Error(codes.Unavailable, "kernel mount inventory unavailable")
		}
		if actual == want {
			return nil
		}
		select {
		case <-check.Done():
			s.poisoned = true
			s.requestRestart()
			return status.Error(codes.Unavailable, "kernel mount not converged")
		case <-tick.C:
		}
	}
}

// A residual kernel mount or unknown provider outcome must be fenced by
// terminating the provider before any subsequent mutation can run.
func (s *Server) RestartRequired() <-chan struct{} { return s.restart }
func (s *Server) requestRestart()                  { s.restartOnce.Do(func() { close(s.restart) }) }
