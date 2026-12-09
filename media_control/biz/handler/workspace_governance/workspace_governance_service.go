package workspace_governance

import (
	"context"
	"errors"
	"github.com/cloudwego/hertz/pkg/app"
	pb "media_agent/hertz_gen/model/media_control/workspace_governance"
	d "media_agent/media_control/biz/domain/workspace"
	"media_agent/media_control/biz/middleware"
	flow "media_agent/media_control/biz/workflow/workspace_governance"
)

var application *flow.Workflow

func Configure(w *flow.Workflow) { application = w }
func ready(c *app.RequestContext) bool {
	if application == nil {
		c.JSON(503, map[string]string{"error": "workspace_governance_unavailable"})
		return false
	}
	return true
}
func fail(c *app.RequestContext, e error) {
	code := 503
	switch {
	case errors.Is(e, d.ErrInvocationDenied):
		code = 403
	case errors.Is(e, d.ErrConflict):
		code = 409
	case errors.Is(e, d.ErrNotFound):
		code = 404
	}
	c.JSON(code, map[string]string{"error": "workspace_governance_rejected"})
}
func grant(v d.InvocationGrant) *pb.Grant {
	return &pb.Grant{Id: v.ID, WorkspaceId: v.WorkspaceID, SubjectType: v.SubjectType, SubjectId: v.SubjectID, State: v.State, Revision: v.Revision}
}
func PutInvocationGrant(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.GrantRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	v, e := application.Grant(ctx, flow.GrantCommand{UserID: middleware.UserID(ctx), WorkspaceID: req.WorkspaceId, SubjectType: req.SubjectType, SubjectID: req.SubjectId, ExpectedRevision: req.ExpectedRevision, Revoke: req.Revoke})
	if e != nil {
		fail(c, e)
		return
	}
	c.JSON(200, grant(*v))
}
func ListInvocationGrants(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.WorkspaceRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	rows, e := application.ListGrants(ctx, middleware.UserID(ctx), req.WorkspaceId)
	if e != nil {
		fail(c, e)
		return
	}
	out := &pb.Grants{Grants: []*pb.Grant{}}
	for _, v := range rows {
		out.Grants = append(out.Grants, grant(v))
	}
	c.JSON(200, out)
}
func RequestWorkspaceDeletion(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.DeleteRequest
	if c.BindAndValidate(&req) != nil || req.ExpectedVersion < 1 {
		c.Status(400)
		return
	}
	v, e := application.Delete(ctx, middleware.UserID(ctx), req.WorkspaceId, req.ExpectedVersion)
	if e != nil {
		fail(c, e)
		return
	}
	c.JSON(202, &pb.Lifecycle{WorkspaceId: v.Workspace.ID, State: v.DesiredState, Version: v.Workspace.Version})
}
func GetWorkspaceLifecycle(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.WorkspaceRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	v, e := application.Lifecycle(ctx, middleware.UserID(ctx), req.WorkspaceId)
	if e != nil {
		fail(c, e)
		return
	}
	c.JSON(200, &pb.Lifecycle{WorkspaceId: v.Workspace.ID, State: v.DesiredState, Version: v.Workspace.Version})
}
func ResolveInvocation(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.InvocationRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	v, e := application.Decide(ctx, req.InitiatorUserId, req.RootWorkspaceId, req.TargetWorkspaceId)
	if e != nil {
		fail(c, e)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, &pb.Decision{Allowed: v.Allowed, TargetWorkspaceId: v.TargetWorkspaceID, ExecutionUserId: v.ExecutionUserID, OrganizationId: v.OrganizationID, GrantId: v.GrantID, GrantRevision: v.GrantRevision})
}
func WorkspaceAuthority(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.WorkspaceRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	v, active, e := application.Authority(ctx, req.WorkspaceId)
	if errors.Is(e, d.ErrNotFound) {
		c.JSON(200, &pb.Authority{Active: false, State: "deleted"})
		return
	}
	if e != nil {
		fail(c, e)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, &pb.Authority{Active: active, State: v.DesiredState, OwnerUserId: v.OwnerUserID, OrganizationId: v.OrganizationID})
}
