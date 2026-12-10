package workflow

import (
	"context"
	"errors"
	d "media_agent/media_agent_gateway/biz/domain/agent_instance"
	"media_agent/media_agent_gateway/biz/shared/client"
)

type AFSPlanReader interface {
	MountPlan(context.Context, string, string, int64) (client.AFSMountPlan, error)
}
type AFSInstances interface {
	Get(context.Context, string, string, string, string) (*d.Instance, error)
}
type AFSFuse interface {
	Reconcile(context.Context, string, client.AFSMountPlan) error
}
type AFSRuntime struct {
	Membership interface {
		AFSMembership(context.Context, string) ([]client.MetadataInstance, bool, error)
	}
	Plans         AFSPlanReader
	Instances     AFSInstances
	Native        d.ResourceAuthority
	Fuse          AFSFuse
	EnvironmentID string
}
type ApplyAFSMount struct {
	MountID, OwnerUserID, ReplicaID, IncarnationID string
	Revision                                       int64
}
type AFSObservation struct {
	AliasEpoch                               int64
	MountID, ReplicaID, IncarnationID, State string
	Revision                                 int64
}

func (w *AFSRuntime) Apply(ctx context.Context, c ApplyAFSMount) (AFSObservation, error) {
	if c.MountID == "" || c.OwnerUserID == "" || c.ReplicaID == "" || c.IncarnationID == "" || c.Revision < 1 {
		return AFSObservation{}, client.ErrAFSConflict
	}
	plan, e := w.Plans.MountPlan(ctx, c.OwnerUserID, c.MountID, c.Revision)
	if e != nil {
		return AFSObservation{}, e
	}
	if plan.EnvironmentID != w.EnvironmentID || plan.MountID != c.MountID || plan.Revision != c.Revision {
		return AFSObservation{}, client.ErrAFSForbidden
	}
	instance, e := w.Instances.Get(ctx, plan.EnvironmentID, plan.WorkspaceID, plan.AgentConfigID, c.ReplicaID)
	if e != nil {
		return AFSObservation{}, e
	}
	if instance.IncarnationID != c.IncarnationID || plan.State == "mounted" && instance.Admission != "active" {
		return AFSObservation{}, client.ErrAFSConflict
	}
	facts, e := w.Native.Observe(ctx, *instance)
	if e != nil {
		return AFSObservation{}, e
	}
	if !facts.Running || plan.State == "mounted" && !facts.Eligible || facts.Generation != instance.ResourceGeneration || facts.Locator.ResourceUID != instance.ResourceUID || facts.Endpoint == "" {
		return AFSObservation{}, client.ErrAFSConflict
	}
	// Both the destination and the credentials come from verified authorities,
	// never from an endpoint or key in the caller's request.
	plan.ResourceUID = facts.Locator.ResourceUID
	if e = w.Fuse.Reconcile(ctx, facts.Endpoint, plan); e != nil {
		return AFSObservation{}, e
	}
	latest, e := w.Instances.Get(ctx, plan.EnvironmentID, plan.WorkspaceID, plan.AgentConfigID, c.ReplicaID)
	if e != nil || latest.IncarnationID != c.IncarnationID || latest.ResourceUID != instance.ResourceUID {
		return AFSObservation{}, errors.New("AFS instance changed during reconciliation")
	}
	verified, e := w.Native.Observe(ctx, *latest)
	if e != nil || !verified.Running || verified.Generation != instance.ResourceGeneration || verified.Locator.ResourceUID != instance.ResourceUID {
		return AFSObservation{}, client.ErrAFSConflict
	}
	return AFSObservation{AliasEpoch: plan.AliasEpoch, MountID: plan.MountID, ReplicaID: c.ReplicaID, IncarnationID: c.IncarnationID, Revision: plan.Revision, State: plan.State}, nil
}

func (w *AFSRuntime) InstancesForWorkspace(ctx context.Context, workspace string) ([]client.MetadataInstance, bool, error) {
	if workspace == "" || w.Membership == nil {
		return nil, false, client.ErrAFSUnavailable
	}
	return w.Membership.AFSMembership(ctx, workspace)
}
