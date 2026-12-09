package client

import (
	"context"
	sdk "media_agent/hertz_gen/media_agent_gateway/workspace_lifecycle_service"
	pb "media_agent/hertz_gen/model/media_agent_gateway/workspace_lifecycle"
	"net/http"
)

type WorkspaceCalls struct{ BaseURL, ServiceToken string }

func (c WorkspaceCalls) QuiesceWorkspace(ctx context.Context, id string) (bool, error) {
	cli, e := sdk.NewWorkspaceLifecycleServiceClient(c.BaseURL, sdk.WithHeader(http.Header{"X-Control-Service-Token": {c.ServiceToken}}))
	if e != nil {
		return false, e
	}
	v, _, e := cli.QuiesceWorkspaceCalls(ctx, &pb.WorkspaceRequest{WorkspaceId: id})
	if e != nil {
		return false, e
	}
	return v.Complete, nil
}
func (c WorkspaceCalls) RetireWorkspace(ctx context.Context, id, spec string) (bool, error) {
	cli, e := sdk.NewWorkspaceLifecycleServiceClient(c.BaseURL, sdk.WithHeader(http.Header{"X-Control-Service-Token": {c.ServiceToken}}))
	if e != nil {
		return false, e
	}
	v, _, e := cli.RetireWorkspaceRuntime(ctx, &pb.RetireRequest{WorkspaceId: id, SpecJson: spec})
	if e != nil {
		return false, e
	}
	return v.Complete, nil
}
