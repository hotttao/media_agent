package teamwork_project

import (
	"context"
	d "media_agent/media_control/biz/domain/teamwork"
	"time"
)

type ResourceUpdate struct {
	ProjectID, BindingID, State, ErrorCode string
	ExpectedVersion, ResourceVersion       int64
	CompleteDeletion                       bool
}

// Resource observations cannot alter roster versions, except the final logical
// deletion after the resource workflow has proved its exit barrier.
func (w *Workflow) UpdateResources(ctx context.Context, c ResourceUpdate) (*d.Project, error) {
	store, ok := w.Store.(d.ResourceRepository)
	if !ok {
		return nil, d.ErrProjectInvalid
	}
	var result *d.Project
	e := w.Tx.RunInTx(ctx, func(tx context.Context) error {
		p, e := w.Store.GetProject(tx, c.ProjectID, true)
		if e != nil {
			return e
		}
		if p.Version != c.ExpectedVersion || p.ResourceVersion != c.ResourceVersion || !p.SharedEnabled {
			return d.ErrConflict
		}
		if p.SharedBindingID != "" && p.SharedBindingID != c.BindingID {
			return d.ErrConflict
		}
		if !c.CompleteDeletion && p.SharedBindingID == c.BindingID && p.ResourceState == c.State && p.ResourceErrorCode == c.ErrorCode {
			result = p
			return nil
		}
		p.SharedBindingID = c.BindingID
		p.ResourceState = c.State
		p.ResourceErrorCode = c.ErrorCode
		if e = store.SaveResources(tx, p, p.Version, p.ResourceVersion); e != nil {
			return e
		}
		if c.CompleteDeletion {
			if p.State != "deleting" || c.State != "released" {
				return d.ErrConflict
			}
			p.State = "deleted"
			p.UpdatedAt = time.Now().UTC()
			if e = w.saveProject(tx, p, p.Version); e != nil {
				return e
			}
		}
		result = p
		return nil
	})
	return result, e
}
func (w *Workflow) RecordMemberMount(ctx context.Context, project string, version int64, member, previous, mount string) error {
	store, ok := w.Store.(d.ResourceRepository)
	if !ok {
		return d.ErrProjectInvalid
	}
	return w.Tx.RunInTx(ctx, func(tx context.Context) error {
		p, e := w.Store.GetProject(tx, project, true)
		if e != nil {
			return e
		}
		if p.Version != version || p.State != "active" || !p.SharedEnabled {
			return d.ErrConflict
		}
		return store.SetMemberMount(tx, project, member, previous, mount)
	})
}
