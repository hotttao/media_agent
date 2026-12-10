package client

import (
	"context"
	"errors"
	sdk "media_agent/hertz_gen/media_agent_gateway/afs_runtime_service"
	pb "media_agent/hertz_gen/model/media_agent_gateway/afs_runtime"
	d "media_agent/media_control/biz/domain/afs_binding"
	"net/http"
)

var ErrAFSRuntimeUnavailable = errors.New("AFS runtime not converged")

type AFSRuntime struct{ BaseURL, ServiceToken string }

func (c AFSRuntime) api() (sdk.Client, error) {
	if c.ServiceToken == "" {
		return nil, ErrAFSRuntimeUnavailable
	}
	return sdk.NewAfsRuntimeServiceClient(c.BaseURL, sdk.WithHeader(http.Header{"X-Control-Service-Token": {c.ServiceToken}}))
}
func (c AFSRuntime) Instances(ctx context.Context, workspace string) ([]d.RuntimeInstance, bool, error) {
	api, e := c.api()
	if e != nil {
		return nil, false, e
	}
	reply, _, e := api.ListInstances(ctx, &pb.InstancesRequest{WorkspaceId: workspace})
	if e != nil || reply == nil {
		return nil, false, ErrAFSRuntimeUnavailable
	}
	out := []d.RuntimeInstance{}
	for _, v := range reply.Instances {
		if v == nil || v.WorkspaceId != workspace {
			return nil, false, ErrAFSRuntimeUnavailable
		}
		out = append(out, d.RuntimeInstance{WorkspaceID: v.WorkspaceId, AgentConfigID: v.AgentConfigId, ReplicaID: v.ReplicaId, IncarnationID: v.IncarnationId, Admission: v.Admission})
	}
	return out, reply.MembershipComplete, nil
}
func (c AFSRuntime) Apply(ctx context.Context, owner, mount string, revision int64, instance d.RuntimeInstance) (d.MountObservation, error) {
	api, e := c.api()
	if e != nil {
		return d.MountObservation{}, e
	}
	v, _, e := api.ApplyMount(ctx, &pb.ApplyMountRequest{MountId: mount, DesiredRevision: revision, ReplicaId: instance.ReplicaID, IncarnationId: instance.IncarnationID, ActingUserId: owner})
	if e != nil || v == nil {
		return d.MountObservation{}, ErrAFSRuntimeUnavailable
	}
	if v.MountId != mount || v.DesiredRevision != revision || v.ReplicaId != instance.ReplicaID || v.IncarnationId != instance.IncarnationID {
		return d.MountObservation{}, ErrAFSRuntimeUnavailable
	}
	return d.MountObservation{AliasEpoch: v.AliasEpoch, MountID: v.MountId, DesiredRevision: v.DesiredRevision, InstanceID: v.ReplicaId, IncarnationID: v.IncarnationId, State: v.State}, nil
}
