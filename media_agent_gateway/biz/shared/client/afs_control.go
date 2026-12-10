package client

import (
	"context"
	"errors"
	sdk "media_agent/hertz_gen/media_control/afs_sharing_service"
	pb "media_agent/hertz_gen/model/media_control/afs_sharing"
	"net/http"
)

var ErrAFSUnavailable = errors.New("AFS unavailable")
var ErrAFSConflict = errors.New("AFS resource conflict")
var ErrAFSForbidden = errors.New("AFS resource forbidden")

type AFSMountPlan struct {
	AliasEpoch                                                                                                 int64
	ResourceUID                                                                                                string
	MountID, BindingID, WorkspaceID, AgentConfigID, EnvironmentID, Name, DirectoryID, AccessKey, State, Access string
	Revision                                                                                                   int64
}
type AFSControl struct{ BaseURL, ServiceToken, GatewayCredential string }

func (c AFSControl) api(owner string) (sdk.Client, error) {
	if owner == "" || c.ServiceToken == "" {
		return nil, ErrAFSUnavailable
	}
	return sdk.NewAfsSharingServiceClient(c.BaseURL, sdk.WithHeader(http.Header{"X-Control-Service-Token": {c.ServiceToken}, "X-Control-Acting-User-ID": {owner}, "X-AFS-Gateway-Credential": {c.GatewayCredential}}))
}
func (c AFSControl) MountPlan(ctx context.Context, owner, id string, revision int64) (AFSMountPlan, error) {
	api, e := c.api(owner)
	if e != nil {
		return AFSMountPlan{}, e
	}
	v, _, e := api.GetMountPlan(ctx, &pb.PlanRequest{MountId: id, DesiredRevision: revision})
	if e != nil {
		return AFSMountPlan{}, ErrAFSUnavailable
	}
	if v == nil || v.MountId != id || v.Revision != revision || v.WorkspaceId == "" || v.AgentConfigId == "" || v.EnvironmentId == "" {
		return AFSMountPlan{}, ErrAFSConflict
	}
	return AFSMountPlan{AliasEpoch: v.AliasEpoch, MountID: v.MountId, BindingID: v.BindingId, WorkspaceID: v.WorkspaceId, AgentConfigID: v.AgentConfigId, EnvironmentID: v.EnvironmentId, Name: v.Name, DirectoryID: v.DirectoryId, AccessKey: v.AccessKey, State: v.State, Access: v.Access, Revision: v.Revision}, nil
}

type AFSDirectory struct {
	ID, WorkspaceID, Name, State, Permission, ErrorCode string
	Version                                             int64
}
type AFSMount struct {
	ID, BindingID, WorkspaceID, Name, Access, State, ObservedState, Path string
	Revision                                                             int64
}

func afsDirectory(v *pb.DirectoryResponse) AFSDirectory {
	return AFSDirectory{ID: v.Id, WorkspaceID: v.WorkspaceId, Name: v.Name, State: v.State, Permission: v.Permission, ErrorCode: v.ErrorCode, Version: v.Version}
}
func afsMount(v *pb.MountResponse) AFSMount {
	return AFSMount{ID: v.Id, BindingID: v.BindingId, WorkspaceID: v.WorkspaceId, Name: v.Name, Access: v.Access, State: v.State, ObservedState: v.ObservedState, Path: v.Path, Revision: v.Revision}
}
func (c AFSControl) Share(ctx context.Context, owner, workspace, name, key string) (AFSDirectory, error) {
	api, e := c.api(owner)
	if e != nil {
		return AFSDirectory{}, e
	}
	v, _, e := api.ShareDirectory(ctx, &pb.ShareRequest{WorkspaceId: workspace, Name: name, RequestKey: key})
	if e != nil || v == nil {
		return AFSDirectory{}, ErrAFSUnavailable
	}
	return afsDirectory(v), nil
}
func (c AFSControl) Shares(ctx context.Context, owner, workspace string) ([]AFSDirectory, error) {
	api, e := c.api(owner)
	if e != nil {
		return nil, e
	}
	v, _, e := api.ListDirectories(ctx, &pb.WorkspaceRequest{WorkspaceId: workspace})
	if e != nil || v == nil {
		return nil, ErrAFSUnavailable
	}
	out := []AFSDirectory{}
	for _, d := range v.Directories {
		if d == nil {
			return nil, ErrAFSUnavailable
		}
		out = append(out, afsDirectory(d))
	}
	return out, nil
}
func (c AFSControl) Mounts(ctx context.Context, owner, workspace string) ([]AFSMount, error) {
	api, e := c.api(owner)
	if e != nil {
		return nil, e
	}
	v, _, e := api.ListMounts(ctx, &pb.WorkspaceRequest{WorkspaceId: workspace})
	if e != nil || v == nil {
		return nil, ErrAFSUnavailable
	}
	out := []AFSMount{}
	for _, m := range v.Mounts {
		if m == nil {
			return nil, ErrAFSUnavailable
		}
		out = append(out, afsMount(m))
	}
	return out, nil
}
func (c AFSControl) GrantWorkspace(ctx context.Context, owner, binding, workspace, access string) error {
	api, e := c.api(owner)
	if e != nil {
		return e
	}
	existing, _, e := api.ListGrants(ctx, &pb.DirectoryRequest{BindingId: binding})
	if e != nil || existing == nil {
		return ErrAFSUnavailable
	}
	var revision int64
	for _, g := range existing.Grants {
		if g.SubjectType == "workspace" && g.SubjectId == workspace {
			if g.Status == "active" && g.Access == access {
				return nil
			}
			revision = g.Revision
			break
		}
	}
	_, _, e = api.PutGrant(ctx, &pb.GrantRequest{BindingId: binding, SubjectType: "workspace", SubjectId: workspace, Access: access, ExpectedRevision: revision})
	if e != nil {
		return ErrAFSUnavailable
	}
	return nil
}
func (c AFSControl) Mount(ctx context.Context, owner, binding, workspace, name, access string) (AFSMount, error) {
	existing, e := c.Mounts(ctx, owner, workspace)
	if e != nil {
		return AFSMount{}, e
	}
	var revision int64
	for _, m := range existing {
		if m.Name == name {
			if m.BindingID != binding {
				return AFSMount{}, ErrAFSConflict
			}
			if m.State == "active" && m.Access == access {
				return m, nil
			}
			revision = m.Revision
			break
		}
	}
	api, e := c.api(owner)
	if e != nil {
		return AFSMount{}, e
	}
	v, _, e := api.MountDirectory(ctx, &pb.MountRequest{WorkspaceId: workspace, BindingId: binding, Name: name, Access: access, ExpectedRevision: revision})
	if e != nil || v == nil {
		return AFSMount{}, ErrAFSUnavailable
	}
	return afsMount(v), nil
}
func (c AFSControl) Revoke(ctx context.Context, owner string, dir AFSDirectory) (AFSDirectory, error) {
	if dir.State == "revoked" || dir.State == "revoking" {
		return dir, nil
	}
	api, e := c.api(owner)
	if e != nil {
		return AFSDirectory{}, e
	}
	v, _, e := api.RevokeDirectory(ctx, &pb.RevokeRequest{BindingId: dir.ID, ExpectedVersion: dir.Version})
	if e != nil || v == nil {
		return AFSDirectory{}, ErrAFSUnavailable
	}
	return afsDirectory(v), nil
}
