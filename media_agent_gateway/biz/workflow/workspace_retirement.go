package workflow

import (
	"context"
	contract "media_agent/hertz_infra/agentworkload"
)

type WorkspaceRetirement struct {
	Authority interface {
		WorkspaceActive(context.Context, string) (bool, error)
	}
	Resources interface {
		Retire(context.Context, contract.Spec) (bool, error)
	}
}

func (w *WorkspaceRetirement) Retire(ctx context.Context, id string, s contract.Spec) (bool, error) {
	if id == "" || id != s.WorkspaceID || s.Validate() != nil || w.Resources == nil {
		return false, ErrWorkloadConflict
	}
	active, e := w.Authority.WorkspaceActive(ctx, id)
	if e != nil {
		return false, e
	}
	if active {
		return false, ErrWorkloadConflict
	}
	return w.Resources.Retire(ctx, s)
}
