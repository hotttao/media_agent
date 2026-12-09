package client

import (
	"context"
	"errors"
	api "media_agent/hertz_gen/media_control/workspace_governance_service"
	pb "media_agent/hertz_gen/model/media_control/workspace_governance"
	"net/http"
)

type InvocationDecision struct {
	Allowed                                                     bool
	TargetWorkspaceID, ExecutionUserID, OrganizationID, GrantID string
	GrantRevision                                               int64
}
type WorkspaceGovernance struct{ BaseURL, ServiceToken string }

func (c WorkspaceGovernance) client() (api.Client, error) {
	return api.NewWorkspaceGovernanceServiceClient(c.BaseURL, api.WithHeader(http.Header{"X-Control-Service-Token": {c.ServiceToken}, "X-Control-Acting-User-ID": {"media-agent-gateway"}, "X-Control-Acting-Role": {"system"}}))
}
func (c WorkspaceGovernance) ResolveInvocation(ctx context.Context, user, root, target string) (InvocationDecision, error) {
	cli, e := c.client()
	if e != nil {
		return InvocationDecision{}, e
	}
	v, _, e := cli.ResolveInvocation(ctx, &pb.InvocationRequest{InitiatorUserId: user, RootWorkspaceId: root, TargetWorkspaceId: target})
	if e != nil {
		return InvocationDecision{}, e
	}
	return InvocationDecision{Allowed: v.Allowed, TargetWorkspaceID: v.TargetWorkspaceId, ExecutionUserID: v.ExecutionUserId, OrganizationID: v.OrganizationId, GrantID: v.GrantId, GrantRevision: v.GrantRevision}, nil
}
func (c WorkspaceGovernance) ValidateInvocation(ctx context.Context, user, root, target, execution, grant string, revision int64) error {
	v, e := c.ResolveInvocation(ctx, user, root, target)
	if e != nil {
		return e
	}
	if !v.Allowed || v.ExecutionUserID != execution || v.GrantID != grant || v.GrantRevision != revision {
		return ErrInvocationDenied
	}
	return nil
}
func (c WorkspaceGovernance) WorkspaceActive(ctx context.Context, id string) (bool, error) {
	cli, e := c.client()
	if e != nil {
		return false, e
	}
	v, _, e := cli.WorkspaceAuthority(ctx, &pb.WorkspaceRequest{WorkspaceId: id})
	if e != nil {
		return false, e
	}
	return v.Active, nil
}

func (c WorkspaceGovernance) WorkspaceRetired(ctx context.Context, id string) (bool, error) {
	cli, e := c.client()
	if e != nil {
		return false, e
	}
	v, _, e := cli.WorkspaceAuthority(ctx, &pb.WorkspaceRequest{WorkspaceId: id})
	if e != nil {
		return false, e
	}
	return v.State == "deleted", nil
}

var ErrInvocationDenied = errors.New("workspace invocation grant unavailable or revoked")
