package docker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	contract "media_agent/hertz_infra/agentworkload"
)

const afsGenerationLabel = contract.Group + "/afs-agent-generation"
const afsAgentLabel = contract.Group + "/afs-agent-container-id"
const afsComponentLabel = contract.Group + "/component"

func (s *Service) prepareAFS(spec contract.Spec) error {
	root, _, _ := s.paths(spec)
	for _, path := range []string{filepath.Join(root, "afs-mounts"), filepath.Join(root, "afs-state"), s.Policy.AFSBackendRoot} {
		if e := os.MkdirAll(path, 0755); e != nil {
			return e
		}
		info, e := os.Lstat(path)
		if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return ErrConflict
		}
	}
	config := fmt.Sprintf("[server]\nlisten = %s\ncontroller_addr = %s\n", strconv.Quote(fmt.Sprintf("0.0.0.0:%d", spec.AFS.Port)), strconv.Quote(spec.AFS.ControllerAddress))
	return atomicFile(filepath.Join(root, "afs-fuse.toml"), []byte(config), 0444)
}
func (s *Service) verifyAFS(v *Inspection, spec contract.Spec, agentID string, allowOld bool) error {
	if v.Config.Image != s.Policy.AFSImage || v.Config.Labels[afsComponentLabel] != "afs-fuse" || v.Config.Labels[digestLabel] != digest(spec) || !v.HostConfig.Privileged {
		return ErrConflict
	}
	for k, want := range spec.Labels() {
		if v.Config.Labels[k] != want {
			return ErrConflict
		}
	}
	if !slices.Contains(v.Config.Env, "AFS_RESOURCE_UID="+v.Config.Labels[afsAgentLabel]) {
		return ErrConflict
	}
	associated := v.Config.Labels[afsAgentLabel]
	if associated == "" || v.Config.Labels[afsGenerationLabel] == "" || v.HostConfig.NetworkMode != "container:"+associated || !allowOld && associated != agentID {
		return ErrConflict
	}
	root, _, _ := s.paths(spec)
	expected := map[string]struct {
		source string
		rw     bool
	}{"/mnt/afs": {filepath.Join(root, "afs-mounts"), true}, "/data/afs": {s.Policy.AFSBackendRoot, true}, "/var/lib/media-afs": {filepath.Join(root, "afs-state"), true}, "/etc/afs/fuse-server.toml": {filepath.Join(root, "afs-fuse.toml"), false}}
	if len(v.Mounts) != len(expected) {
		return ErrConflict
	}
	for _, mount := range v.Mounts {
		want, ok := expected[mount.Destination]
		if !ok || mount.Type != "bind" || mount.Source != want.source || mount.RW != want.rw {
			return ErrConflict
		}
	}
	return nil
}
func (s *Service) ensureAFS(ctx context.Context, spec contract.Spec, agent *Inspection) error {
	name := contract.Name(spec.EnvironmentID, spec.WorkspaceID) + "-afs"
	sidecar, e := s.Engine.Inspect(ctx, name)
	if e == nil {
		if e = s.verifyAFS(sidecar, spec, agent.ID, true); e != nil {
			return e
		}
		if sidecar.Config.Labels[afsAgentLabel] != agent.ID || sidecar.Config.Labels[afsGenerationLabel] != Generation(agent) {
			if sidecar.State.Running {
				if e = s.Engine.Stop(ctx, sidecar.ID); e != nil {
					return e
				}
			}
			if e = s.Engine.Remove(ctx, sidecar.ID); e != nil {
				return e
			}
			e = ErrNotFound
		}
	}
	if errors.Is(e, ErrNotFound) {
		if e = s.Engine.Create(ctx, name, s.afsBody(spec, agent)); e != nil {
			var api EngineError
			if !errors.As(e, &api) || api.Status != 409 {
				return e
			}
		}
		sidecar, e = s.Engine.Inspect(ctx, name)
	}
	if e != nil {
		return e
	}
	if e = s.verifyAFS(sidecar, spec, agent.ID, false); e != nil {
		return e
	}
	if !sidecar.State.Running {
		return s.Engine.Start(ctx, sidecar.ID)
	}
	return nil
}
func (s *Service) afsHealth(ctx context.Context, spec contract.Spec, agent *Inspection) error {
	if spec.AFS == nil {
		return nil
	}
	sidecar, e := s.Engine.Inspect(ctx, contract.Name(spec.EnvironmentID, spec.WorkspaceID)+"-afs")
	if e != nil && !errors.Is(e, ErrNotFound) {
		return e
	}
	if e == nil {
		if sidecar.Config.Labels[afsGenerationLabel] != Generation(agent) {
			if e = s.verifyAFS(sidecar, spec, agent.ID, true); e != nil {
				return e
			}
			agent.State.Health = &struct{ Status string }{Status: "unhealthy"}
			return nil
		}
		if e = s.verifyAFS(sidecar, spec, agent.ID, false); e != nil {
			return e
		}
	}
	if errors.Is(e, ErrNotFound) || !sidecar.State.Running {
		agent.State.Health = &struct{ Status string }{Status: "unhealthy"}
	}
	return nil
}
func (s *Service) afsBody(spec contract.Spec, agent *Inspection) map[string]any {
	labels := spec.Labels()
	labels[digestLabel] = digest(spec)
	labels[afsAgentLabel] = agent.ID
	labels[afsGenerationLabel] = Generation(agent)
	labels[afsComponentLabel] = "afs-fuse"
	root, _, _ := s.paths(spec)
	return map[string]any{"Image": spec.AFS.Image, "User": "0:0", "Labels": labels, "Env": []string{"AFS_RESOURCE_UID=" + agent.ID}, "Entrypoint": []string{"afs-sidecar"}, "Cmd": []string{"/etc/afs/fuse-server.toml"}, "HostConfig": map[string]any{"NetworkMode": "container:" + agent.ID, "Privileged": true, "RestartPolicy": map[string]any{"Name": "unless-stopped"}, "Mounts": []any{map[string]any{"Type": "bind", "Source": filepath.Join(root, "afs-mounts"), "Target": "/mnt/afs", "BindOptions": map[string]any{"Propagation": "rshared"}}, map[string]any{"Type": "bind", "Source": s.Policy.AFSBackendRoot, "Target": "/data/afs"}, map[string]any{"Type": "bind", "Source": filepath.Join(root, "afs-state"), "Target": "/var/lib/media-afs"}, map[string]any{"Type": "bind", "Source": filepath.Join(root, "afs-fuse.toml"), "Target": "/etc/afs/fuse-server.toml", "ReadOnly": true}}}}
}
