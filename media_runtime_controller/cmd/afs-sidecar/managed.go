package main

import (
	"context"
	"errors"
	"fmt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	raw "media_agent/hertz_gen/external/afs"
	managed "media_agent/hertz_gen/runtime/afsmanaged"
	adapter "media_agent/media_runtime_controller/afsmanaged"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func providerConfig(body string, rawAddress string) (listen, controller, rewritten string, err error) {
	lines := strings.Split(body, "\n")
	inServer := false
	for i, line := range lines {
		value := strings.TrimSpace(line)
		if strings.HasPrefix(value, "[") {
			inServer = value == "[server]"
			continue
		}
		if !inServer {
			continue
		}
		key, value, ok := strings.Cut(value, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key != "listen" && key != "controller_addr" {
			continue
		}
		decoded, e := strconv.Unquote(strings.TrimSpace(value))
		if e != nil {
			return "", "", "", errors.New("invalid FUSE configuration")
		}
		if key == "listen" {
			if listen != "" {
				return "", "", "", errors.New("duplicate FUSE listen")
			}
			listen = decoded
			lines[i] = "listen = " + strconv.Quote(rawAddress)
		} else {
			controller = decoded
		}
	}
	if listen == "" || controller == "" {
		return "", "", "", errors.New("missing FUSE server configuration")
	}
	return listen, controller, strings.Join(lines, "\n"), nil
}
func runManaged(ctx context.Context, args []string) error {
	config := "/etc/afs/fuse-server.toml"
	if len(args) > 1 {
		return errors.New("invalid managed FUSE arguments")
	}
	if len(args) == 1 {
		config = args[0]
	}
	stateRoot := "/var/lib/media-afs"
	if value := os.Getenv("AFS_STATE_ROOT"); value != "" {
		stateRoot = value
	}
	uid := os.Getenv("AFS_RESOURCE_UID")
	if uid == "" {
		return errors.New("AFS native resource identity unavailable")
	}
	// The Agent receives files through FUSE but cannot rewrite alias entries or
	// the private journal. The backend volume is never mounted into the Agent.
	if e := os.MkdirAll("/mnt/afs", 0755); e != nil {
		return e
	}
	if e := os.Chown("/mnt/afs", 0, 0); e != nil {
		return e
	}
	if e := os.Chmod("/mnt/afs", 0755); e != nil {
		return e
	}
	body, e := os.ReadFile(config)
	if e != nil {
		return e
	}
	temporary, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		return e
	}
	rawAddress := temporary.Addr().String()
	_ = temporary.Close()
	listen, controller, rewritten, e := providerConfig(string(body), rawAddress)
	if e != nil {
		return e
	}
	listener, e := net.Listen("tcp", listen)
	if e != nil {
		return e
	}
	defer listener.Close()
	conn, e := grpc.NewClient(rawAddress, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if e != nil {
		return e
	}
	defer conn.Close()
	lifetime, cancel := context.WithCancel(ctx)
	defer cancel()
	s, e := adapter.New(lifetime, uid, stateRoot, controller, raw.NewFuseServiceClient(conn))
	if e != nil {
		return e
	}
	providerPath := filepath.Join(stateRoot, "provider.toml")
	if e = os.WriteFile(providerPath, []byte(rewritten), 0600); e != nil {
		return e
	}
	child := exec.Command("afs-fuse", providerPath)
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	if e = child.Start(); e != nil {
		return errors.New("FUSE provider failed to start")
	}
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	server := grpc.NewServer()
	managed.RegisterManagedFuseServer(server, s)
	serve := make(chan error, 1)
	go func() { serve <- server.Serve(listener) }()
	defer server.Stop()
	select {
	case <-ctx.Done():
		_ = child.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = child.Process.Kill()
			<-done
		}
		return nil
	case <-s.RestartRequired():
		_ = child.Process.Kill()
		<-done
		return errors.New("FUSE provider requires restart before further mutations")
	case <-done:
		return errors.New("FUSE provider exited")
	case e = <-serve:
		_ = child.Process.Kill()
		<-done
		return fmt.Errorf("managed FUSE server stopped: %w", e)
	}
}
