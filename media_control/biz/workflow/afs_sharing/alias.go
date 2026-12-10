package afs_sharing

import (
	"context"
	d "media_agent/media_control/biz/domain/afs_binding"
)

// putMount coordinates the alias slot and the mount intent in the caller's
// existing local transaction. It performs no external operation.
func (w *Workflow) putMount(ctx context.Context, m *d.WorkspaceMount, expected int64) error {
	if expected == 0 {
		epoch, e := w.Store.ClaimAlias(ctx, m)
		if e != nil {
			return e
		}
		m.AliasEpoch = epoch
	} else {
		old, e := w.Store.GetMount(ctx, m.ID)
		if e != nil {
			return e
		}
		if old.Revision != expected || old.State == "released" {
			return d.ErrConflict
		}
		m.AliasEpoch = old.AliasEpoch
		if old.State == "active" && m.State == "revoked" {
			epoch, e := w.Store.BumpAlias(ctx, old)
			if e != nil {
				return e
			}
			m.AliasEpoch = epoch
		}
		if m.State == "released" {
			if old.State != "revoked" {
				return d.ErrConflict
			}
			if e = w.Store.FreeAlias(ctx, old); e != nil {
				return e
			}
		}
		if m.State == "active" && old.State != "active" {
			return d.ErrConflict
		}
	}
	return w.Store.PutMount(ctx, m, expected)
}
