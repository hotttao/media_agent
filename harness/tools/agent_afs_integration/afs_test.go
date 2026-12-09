package agent_afs_integration

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	afs "media_agent/hertz_gen/external/afs"
	contract "media_agent/hertz_infra/agentworkload"
	gateway "media_agent/media_agent_gateway/biz/shared/client"
	control "media_agent/media_control/biz/shared/client"
	native "media_agent/media_runtime_controller/docker"
)

const providerImage = "ghcr.io/neutree-ai/afs@sha256:da2c601754469cc3070f52eec5d3bc5e2c0f6abca0ab6690631e1674b2e6844b"

func docker(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	out, e := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if e != nil {
		t.Fatalf("Docker operation %s failed: %v: %s", args[0], e, out)
	}
	return strings.TrimSpace(string(out))
}
func eventually(t *testing.T, fn func() error) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	var e error
	for time.Now().Before(deadline) {
		if e = fn(); e == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("condition did not converge", e)
}
func TestLiveSharedBytesReadonlyRestartAndUnmount(t *testing.T) {
	if os.Getenv("MEDIA_AFS_DOCKER_TEST") != "1" {
		t.Skip("dedicated real FUSE/Docker test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	image := os.Getenv("MEDIA_AFS_SIDECAR_IMAGE")
	if image == "" {
		image = "media-afs:core-test"
	}
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	network := "afs-test-" + suffix
	controllerName := network + "-controller"
	root := t.TempDir()
	backend := filepath.Join(root, "backend")
	database := filepath.Join(root, "controller-db")
	for _, p := range []string{backend, database} {
		if e := os.MkdirAll(p, 0755); e != nil {
			t.Fatal(e)
		}
	}
	config := filepath.Join(root, "controller.toml")
	if e := os.WriteFile(config, []byte("[server]\nlisten = \"0.0.0.0:9100\"\n[storage]\ndb_path = \"/var/lib/afs/controller.db\"\n"), 0644); e != nil {
		t.Fatal(e)
	}
	docker(t, "network", "create", network)
	names := []string{controllerName}
	var fuseAPIs []afs.FuseServiceClient
	var connections []*grpc.ClientConn
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		for _, api := range fuseAPIs {
			_, _ = api.Unmount(cleanup, &afs.UnmountRequest{Mountpoint: "/mnt/afs/requirements"})
		}
		for _, c := range connections {
			_ = c.Close()
		}
		for i := len(names) - 1; i >= 0; i-- {
			_ = exec.CommandContext(cleanup, "docker", "rm", "-f", names[i]).Run()
		}
		_ = exec.CommandContext(cleanup, "docker", "network", "rm", network).Run()
		// The external provider writes as root. Restore only this test's
		// temporary tree to its creator before testing.TempDir removes it.
		out, err := exec.CommandContext(cleanup, "docker", "run", "--rm", "--user", "0:0", "--entrypoint", "chown", "-v", root+":/cleanup", providerImage, "-R", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), "/cleanup").CombinedOutput()
		if err != nil {
			t.Errorf("test fixture ownership cleanup failed: %v: %s", err, out)
		}

	})
	docker(t, "run", "-d", "--name", controllerName, "--network", network, "-p", "127.0.0.1::9100", "-v", config+":/etc/afs/controller.toml:ro", "-v", database+":/var/lib/afs", "--entrypoint", "afs-controller", providerImage, "/etc/afs/controller.toml")
	address := docker(t, "port", controllerName, "9100/tcp")
	conn, e := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if e != nil {
		t.Fatal(e)
	}
	connections = append(connections, conn)
	provider := control.AFSController{Connection: conn, Filesystem: "shared", BasePath: "/data/afs"}
	var dirID, key string
	eventually(t, func() error {
		v, e := provider.CreateDirectory(ctx)
		if e == nil {
			dirID, key = v.ID, v.AccessKey
		}
		return e
	})
	public := filepath.Join(root, "public.json")
	if e = os.WriteFile(public, []byte("{}"), 0644); e != nil {
		t.Fatal(e)
	}
	policy := native.Policy{EnvironmentID: "afs-" + suffix, Network: network, Root: filepath.Join(root, "workloads"), PublicKeysFile: public, DatabaseURL: "fixture", RabbitURL: "fixture", SharedSecret: "shared", Images: map[string]string{"codex": providerImage}, Command: []string{"sh", "-c", "exec sleep 3600"}, HealthCommand: []string{"CMD", "sh", "-c", "test -d /mnt/afs"}, AFSImage: image, AFSBackendRoot: backend, AFSControllerAddress: controllerName + ":9100"}
	svc := native.Service{Engine: native.NewEngine("/var/run/docker.sock"), Policy: policy}
	var agents []string
	var specs []contract.Spec
	for i := 0; i < 2; i++ {
		workspace := fmt.Sprintf("ws-%s-%d", suffix, i)
		name := contract.Name(policy.EnvironmentID, workspace)
		spec := contract.Spec{Driver: "docker", EnvironmentID: policy.EnvironmentID, WorkspaceID: workspace, AgentConfigID: "cfg-" + workspace, AgentType: "codex", Image: providerImage, Replicas: 1, Port: 3001, ClaimName: name + "-workspace", IdentitySecret: name + "-identity", StorageSize: "1Gi", CPU: "100m", Memory: "128Mi", GatewayURL: "http://fixture:8006", SharedSecret: "shared", AFS: &contract.AFS{Image: image, ControllerAddress: controllerName + ":9100", Port: 9101}}
		specs = append(specs, spec)
		names = append(names, name, name+"-afs")
		agents = append(agents, name)
		if _, e = svc.Ensure(ctx, native.State{Spec: spec, Version: 1}, "", "fixture", false); e != nil {
			t.Fatal("native AFS workload failed", e)
		}
		ip := docker(t, "inspect", "--format", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", name)
		peer, e := grpc.NewClient(ip+":9101", grpc.WithTransportCredentials(insecure.NewCredentials()))
		if e != nil {
			t.Fatal(e)
		}
		connections = append(connections, peer)
		api := afs.NewFuseServiceClient(peer)
		fuseAPIs = append(fuseAPIs, api)
		access := "read_write"
		if i == 1 {
			access = "read_only"
		}
		plan := gateway.AFSMountPlan{DirectoryID: dirID, AccessKey: key, Name: "requirements", Access: access, State: "mounted"}
		eventually(t, func() error { return gateway.ReconcileAFSFuse(ctx, api, controllerName+":9100", plan) })
	}
	docker(t, "exec", agents[0], "sh", "-c", "printf 'shared bytes' > /mnt/afs/requirements/spec.md")
	eventually(t, func() error {
		out, e := exec.Command("docker", "exec", agents[1], "cat", "/mnt/afs/requirements/spec.md").CombinedOutput()
		if e != nil {
			return e
		}
		if string(out) != "shared bytes" {
			return fmt.Errorf("unexpected shared content")
		}
		return nil
	})
	if e = exec.CommandContext(ctx, "docker", "exec", agents[1], "sh", "-c", "printf bad > /mnt/afs/requirements/spec.md").Run(); e == nil {
		t.Fatal("read-only recipient wrote shared file")
	}
	// Restart the actual external daemon, preserving the shared mount root. The
	// wrapper must remove dead kernel mounts before this same plan can converge.
	docker(t, "restart", agents[1]+"-afs")
	readonly := gateway.AFSMountPlan{DirectoryID: dirID, AccessKey: key, Name: "requirements", Access: "read_only", State: "mounted"}
	eventually(t, func() error { return gateway.ReconcileAFSFuse(ctx, fuseAPIs[1], controllerName+":9100", readonly) })
	if got := docker(t, "exec", agents[1], "cat", "/mnt/afs/requirements/spec.md"); got != "shared bytes" {
		t.Fatal("restart lost shared bytes", got)
	}
	readonly.State = "unmounted"
	if e = gateway.ReconcileAFSFuse(ctx, fuseAPIs[1], controllerName+":9100", readonly); e != nil {
		t.Fatal(e)
	}
	if e = exec.CommandContext(ctx, "docker", "exec", agents[1], "cat", "/mnt/afs/requirements/spec.md").Run(); e == nil {
		t.Fatal("recipient still read after confirmed unmount")
	}
	if got := docker(t, "exec", agents[0], "cat", "/mnt/afs/requirements/spec.md"); got != "shared bytes" {
		t.Fatal("unmount deleted physical content", got)
	}
	if done, e := svc.Retire(ctx, specs[1]); e != nil || !done {
		t.Fatal("runtime retirement failed", e)
	}
	if done, e := svc.Retire(ctx, specs[1]); e != nil || !done {
		t.Fatal("runtime retirement was not idempotent", e)
	}
	if _, e := svc.Ensure(ctx, native.State{Spec: specs[1], Version: 1}, "", "fixture", false); e == nil {
		t.Fatal("stale creation resurrected retired runtime")
	}
	if got := docker(t, "exec", agents[0], "cat", "/mnt/afs/requirements/spec.md"); got != "shared bytes" {
		t.Fatal("retirement removed shared bytes")
	}

}
