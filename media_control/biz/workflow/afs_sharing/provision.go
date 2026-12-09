package afs_sharing

import (
	"context"
	"errors"
	"time"

	d "media_agent/media_control/biz/domain/afs_binding"
)

// Provision performs the external effect only after a durable creation claim.
// The reference provider has no idempotency key on CreateDir. An expired claim
// therefore becomes unknown instead of creating another physical directory.
func (w *Workflow) Provision(ctx context.Context, id string) error {
	v, e := w.Store.GetDirectory(ctx, id)
	if e != nil {
		return e
	}
	if w.Secrets == nil || w.KeyVersion == "" {
		return d.ErrForbidden
	}
	provider := w.Providers[v.EnvironmentID]
	if provider == nil {
		return d.ErrForbidden
	}
	switch v.State {
	case "active", "revoking", "revoked", "unknown", "error":
		return nil
	case "creating":
		if time.Since(v.UpdatedAt) < time.Minute {
			return nil
		}
		v.State = "unknown"
		v.ErrorCode = "creation_outcome_unknown"
		v.UpdatedAt = time.Now().UTC()
		return w.Tx.RunInTx(ctx, func(tx context.Context) error { return w.Store.SaveDirectory(tx, v, v.Version) })
	case "pending":
	default:
		return d.ErrConflict
	}
	v.State = "creating"
	v.ErrorCode = ""
	v.UpdatedAt = time.Now().UTC()
	if e = w.Tx.RunInTx(ctx, func(tx context.Context) error { return w.Store.SaveDirectory(tx, v, v.Version) }); e != nil {
		return e
	}
	operation, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, e := provider.CreateDirectory(operation)
	if e != nil {
		v.State = "unknown"
		v.ErrorCode = "creation_outcome_unknown"
		if errors.Is(e, d.ErrProviderUnavailable) {
			v.State = "pending"
			v.ErrorCode = "provider_unavailable"
		}
		v.UpdatedAt = time.Now().UTC()
		saveErr := w.Tx.RunInTx(ctx, func(tx context.Context) error { return w.Store.SaveDirectory(tx, v, v.Version) })
		return errors.Join(e, saveErr)
	}
	encrypted, e := w.Secrets.Encrypt(result.AccessKey)
	if e != nil {
		return e
	} // 'creating' expires to unknown; never repeat CreateDir.
	return w.commitProviderDirectory(ctx, v, result, encrypted)
}
func (w *Workflow) commitProviderDirectory(ctx context.Context, v *d.SharedDirectory, result d.ProviderDirectory, encrypted []byte) error {
	if result.ID == "" || result.AccessKey == "" || len(encrypted) == 0 || !d.Allows(result.Permission, d.ReadOnly) {
		return d.ErrInvalid
	}
	now := time.Now().UTC()
	v.ProviderDirectoryID = result.ID
	v.CredentialCiphertext = encrypted
	v.KeyVersion = w.KeyVersion
	v.Permission = string(result.Permission)
	if v.State != "revoking" {
		v.State = "active"
	}
	v.ErrorCode = ""
	v.UpdatedAt = now
	return w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.Store.LockDirectory(tx, v.BindingID); e != nil {
			return e
		}
		if e := w.Store.SaveDirectory(tx, v, v.Version); e != nil {
			return e
		}
		// A provider may impose a lower ceiling. Persist that effective permission
		// before any sidecar receives a plan; no RW mount is sent under an RO key.
		if result.Permission == d.ReadOnly {
			grants, e := w.Store.Grants(tx, v.BindingID)
			if e != nil {
				return e
			}
			for _, g := range grants {
				if g.Access == d.ReadWrite {
					g.Access = d.ReadOnly
					g.UpdatedAt = now
					if e = w.Store.PutGrant(tx, &g, g.Revision); e != nil {
						return e
					}
				}
			}
			mounts, e := w.Store.Mounts(tx, v.BindingID)
			if e != nil {
				return e
			}
			for _, m := range mounts {
				if m.Access == d.ReadWrite {
					m.Access = d.ReadOnly
					m.UpdatedAt = now
					if e = w.Store.PutMount(tx, &m, m.Revision); e != nil {
						return e
					}
				}
			}
		}
		return nil
	})
}

// ResolveUnknown requires an explicit authorized operator and validates the
// supplied provider handle. Merely knowing a directory ID is insufficient.
func (w *Workflow) ResolveUnknown(ctx context.Context, owner, id, directoryID, key string, expected int64) (*d.SharedDirectory, error) {
	v, e := w.ownedDirectory(ctx, owner, id)
	if e != nil {
		return nil, e
	}
	if v.Version != expected || v.State != "unknown" && v.State != "creating" && !(v.State == "revoking" && v.ProviderDirectoryID == "") {
		return nil, d.ErrConflict
	}
	if w.Secrets == nil || w.KeyVersion == "" {
		return nil, d.ErrForbidden
	}
	result, e := w.Providers[v.EnvironmentID].ValidateDirectory(ctx, directoryID, key)
	if e != nil {
		return nil, e
	}
	encrypted, e := w.Secrets.Encrypt(result.AccessKey)
	if e != nil {
		return nil, e
	}
	e = w.commitProviderDirectory(ctx, v, result, encrypted)
	return v, e
}
