package docker

import (
	"context"
	"encoding/json"
	"errors"
	contract "media_agent/hertz_infra/agentworkload"
	"os"
	"path/filepath"
	"syscall"
)

// Retire fences future Ensure calls before removing only owned compute.
// Workspace files, the shared backend and the native state tombstone remain.
func (s *Service) Retire(ctx context.Context, spec contract.Spec) (bool, error) {
	if e := s.validate(spec); e != nil {
		return false, e
	}
	root, _, proofPath := s.paths(spec)
	if e := os.MkdirAll(root, 0700); e != nil {
		return false, e
	}
	info, e := os.Lstat(root)
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false, ErrConflict
	}
	lock, e := os.OpenFile(filepath.Join(root, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return false, e
	}
	defer lock.Close()
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); e != nil {
		return false, e
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	body, e := readRegular(filepath.Join(root, "state.json"))
	if errors.Is(e, os.ErrNotExist) {
		_, nativeErr := s.Engine.Inspect(ctx, contract.Name(spec.EnvironmentID, spec.WorkspaceID))
		if !errors.Is(nativeErr, ErrNotFound) {
			return false, eUnlessAbsent(nativeErr)
		}
		if spec.AFS != nil {
			_, nativeErr = s.Engine.Inspect(ctx, contract.Name(spec.EnvironmentID, spec.WorkspaceID)+"-afs")
			if !errors.Is(nativeErr, ErrNotFound) {
				return false, eUnlessAbsent(nativeErr)
			}
		}
		tombstone, err := json.Marshal(State{Spec: spec, Retired: true})
		if err != nil {
			return false, err
		}
		if err = atomicFile(filepath.Join(root, "state.json"), tombstone, 0600); err != nil {
			return false, err
		}
		return true, nil
	}
	if e != nil {
		return false, e
	}
	var state State
	if json.Unmarshal(body, &state) != nil || digest(state.Spec) != digest(spec) {
		return false, ErrConflict
	}
	agent, e := s.Engine.Inspect(ctx, contract.Name(spec.EnvironmentID, spec.WorkspaceID))
	if e != nil && !errors.Is(e, ErrNotFound) {
		return false, e
	}
	if errors.Is(e, ErrNotFound) {
		agent = nil
	}
	if e == nil {
		proof, e := readRegular(proofPath)
		if e != nil {
			return false, e
		}
		if e = s.verify(agent, state.Spec, proof); e != nil {
			return false, e
		}
	}
	state.Retired = true
	body, e = json.Marshal(state)
	if e != nil {
		return false, e
	}
	if e = atomicFile(filepath.Join(root, "state.json"), body, 0600); e != nil {
		return false, e
	}
	if spec.AFS != nil {
		sidecar, e := s.Engine.Inspect(ctx, contract.Name(spec.EnvironmentID, spec.WorkspaceID)+"-afs")
		if e != nil && !errors.Is(e, ErrNotFound) {
			return false, e
		}
		if e == nil {
			if e = s.verifyAFS(sidecar, state.Spec, "", true); e != nil {
				return false, e
			}
			if sidecar.State.Running {
				if e = s.Engine.Stop(ctx, sidecar.ID); e != nil {
					return false, e
				}
			}
			if e = s.Engine.Remove(ctx, sidecar.ID); e != nil && !errors.Is(e, ErrNotFound) {
				return false, e
			}
		}
	}
	if agent != nil {
		if agent.State.Running {
			if e = s.Engine.Stop(ctx, agent.ID); e != nil {
				return false, e
			}
		}
		if e = s.Engine.Remove(ctx, agent.ID); e != nil && !errors.Is(e, ErrNotFound) {
			return false, e
		}
	}
	return true, nil
}
func eUnlessAbsent(e error) error {
	if errors.Is(e, ErrNotFound) {
		return nil
	}
	if e == nil {
		return ErrConflict
	}
	return e
}
