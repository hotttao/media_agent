package afs_sharing

import (
	"context"
	"errors"
	"log/slog"
	"time"

	d "media_agent/media_control/biz/domain/afs_binding"
	ws "media_agent/media_control/biz/domain/workspace"
)

type Runtime interface {
	Instances(context.Context, string) ([]d.RuntimeInstance, bool, error)
	Apply(context.Context, string, string, int64, d.RuntimeInstance) (d.MountObservation, error)
}
type WorkspaceLookup interface {
	Get(context.Context, string) (*ws.ConfiguredWorkspace, error)
}
type Reconciler struct {
	*Workflow
	Runtime Runtime
	Lookup  WorkspaceLookup
}

func (r *Reconciler) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if e := r.Reconcile(ctx, 100); e != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "AFS reconciliation deferred")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (r *Reconciler) Reconcile(ctx context.Context, pageSize int) error {
	var combined error
	after := ""
	for {
		rows, e := r.Store.ReconcileDirectories(ctx, after, pageSize)
		if e != nil {
			return errors.Join(combined, e)
		}
		if len(rows) == 0 {
			return combined
		}
		for _, v := range rows {
			after = v.BindingID
			operation, cancel := context.WithTimeout(ctx, 30*time.Second)
			e = r.reconcileDirectory(operation, v.BindingID)
			cancel()
			if e != nil && !errors.Is(e, d.ErrConflict) {
				combined = errors.Join(combined, e)
			}
			if ctx.Err() != nil {
				return errors.Join(combined, ctx.Err())
			}
		}
	}
}
func (r *Reconciler) reconcileDirectory(ctx context.Context, id string) error {
	if e := r.Provision(ctx, id); e != nil {
		return e
	}
	dir, e := r.Store.GetDirectory(ctx, id)
	if e != nil {
		return e
	}
	if dir.State != "active" && dir.State != "revoking" {
		return nil
	}
	if dir.State == "revoking" && dir.ProviderDirectoryID != "" {
		key, e := r.Secrets.Decrypt(dir.CredentialCiphertext)
		if e != nil {
			return e
		}
		if e = r.Providers[dir.EnvironmentID].RevokeSessions(ctx, dir.ProviderDirectoryID, key); e != nil {
			return e
		}
	}
	mounts, e := r.Store.Mounts(ctx, id)
	if e != nil {
		return e
	}
	allUnmounted := true
	for _, m := range mounts {
		if m.State == "released" {
			continue
		}
		mountComplete := true
		target, e := r.Lookup.Get(ctx, m.WorkspaceID)
		if e != nil && m.State == "revoked" {
			target, e = r.cleanupWorkspace(ctx, m.WorkspaceID)
		}
		if e != nil {
			return e
		}
		instances, complete, e := r.Runtime.Instances(ctx, m.WorkspaceID)
		if e != nil {
			return e
		}
		if !complete {
			mountComplete = false
			allUnmounted = false
		}
		plan, e := r.Plan(ctx, target.OwnerUserID, m.ID, m.Revision)
		if e != nil {
			return e
		}
		if dir.State == "active" && m.State == "active" && plan.State == "unmounted" {
			// A removed Team member loses the old mount selection. Joining again
			// requires a new explicit receiving selection, like the source platform.
			m.State = "revoked"
			m.UpdatedAt = time.Now().UTC()
			e = r.Tx.RunInTx(ctx, func(tx context.Context) error {
				if e := r.Store.LockDirectory(tx, id); e != nil {
					return e
				}
				return r.putMount(tx, &m, m.Revision)
			})
			if e != nil {
				return e
			}
			plan.Revision = m.Revision
			plan.AliasEpoch = m.AliasEpoch
		}
		for _, instance := range instances {
			if instance.IncarnationID == "" {
				mountComplete = false
				allUnmounted = false
				continue
			}
			// Verify every current incarnation, including old draining instances.
			observed, e := r.Runtime.Apply(ctx, target.OwnerUserID, m.ID, m.Revision, instance)
			if e != nil {
				mountComplete = false
				allUnmounted = false
				observed = d.MountObservation{AliasEpoch: m.AliasEpoch, MountID: m.ID, DesiredRevision: m.Revision, InstanceID: instance.ReplicaID, IncarnationID: instance.IncarnationID, State: "error", ErrorCode: "runtime_not_converged"}
			}
			if observed.State != "unmounted" {
				mountComplete = false
				allUnmounted = false
			}
			e = r.Tx.RunInTx(ctx, func(tx context.Context) error {
				if e := r.Store.LockDirectory(tx, id); e != nil {
					return e
				}
				current, e := r.Store.GetMount(tx, m.ID)
				if e != nil {
					return e
				}
				old, e := r.Store.Observations(tx, m.ID)
				if e != nil {
					return e
				}
				observed.Sequence = 1
				for _, o := range old {
					if o.InstanceID == instance.ReplicaID && o.IncarnationID == instance.IncarnationID {
						observed.Sequence = o.Sequence + 1
					}
				}
				observed.ObservedAt = time.Now().UTC()
				if e = observed.Validate(*current, instance.ReplicaID, instance.IncarnationID); e != nil {
					return e
				}
				return r.Store.SaveObservation(tx, &observed)
			})
			if e != nil {
				mountComplete = false
				allUnmounted = false
				if !errors.Is(e, d.ErrConflict) {
					return e
				}
			}
		}
		if m.State == "revoked" && mountComplete {
			m.State = "released"
			m.UpdatedAt = time.Now().UTC()
			if e = r.Tx.RunInTx(ctx, func(tx context.Context) error {
				if e := r.Store.LockDirectory(tx, id); e != nil {
					return e
				}
				return r.putMount(tx, &m, m.Revision)
			}); e != nil {
				return e
			}
		}
	}
	if dir.State == "revoking" && allUnmounted {
		if dir.ProviderDirectoryID == "" && dir.ErrorCode != "not_created" {
			return d.ErrUnknownOutcome
		}
		dir.State = "revoked"
		dir.UpdatedAt = time.Now().UTC()
		return r.Tx.RunInTx(ctx, func(tx context.Context) error { return r.Store.SaveDirectory(tx, dir, dir.Version) })
	}
	return nil
}
