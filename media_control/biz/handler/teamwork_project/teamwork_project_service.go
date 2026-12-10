package teamwork_project

import (
	"context"
	"errors"
	"github.com/cloudwego/hertz/pkg/app"
	pb "media_agent/hertz_gen/model/media_control/teamwork_project"
	d "media_agent/media_control/biz/domain/teamwork"
	ws "media_agent/media_control/biz/domain/workspace"
	"media_agent/media_control/biz/middleware"
	flow "media_agent/media_control/biz/workflow/teamwork_project"
)

var application *flow.Workflow

func Configure(w *flow.Workflow) { application = w }
func ready(c *app.RequestContext) bool {
	if application == nil {
		c.JSON(503, map[string]string{"error": "teamwork_project_unavailable"})
		return false
	}
	return true
}
func failure(c *app.RequestContext, e error) {
	status := 503
	switch {
	case errors.Is(e, d.ErrProjectDenied):
		status = 403
	case errors.Is(e, d.ErrProjectInvalid):
		status = 400
	case errors.Is(e, d.ErrConflict):
		status = 409
	case errors.Is(e, d.ErrNotFound), errors.Is(e, ws.ErrNotFound):
		status = 404
	}
	c.JSON(status, map[string]string{"error": "teamwork_project_rejected"})
}
func response(p *d.Project, members []d.ProjectMember) *pb.ProjectResponse {
	out := &pb.ProjectResponse{Id: p.ID, OrganizationId: p.OrganizationID, OwnerUserId: p.OwnerUserID, CoordinatorWorkspaceId: p.CoordinatorWorkspaceID, Name: p.Name, Description: p.Description, State: p.State, Version: p.Version, Members: []*pb.Member{}, SharedEnabled: p.SharedEnabled, SharedBindingId: p.SharedBindingID, ResourceState: p.ResourceState, ResourceVersion: p.ResourceVersion, ResourceErrorCode: p.ResourceErrorCode}
	for _, m := range members {
		out.Members = append(out.Members, &pb.Member{Id: m.ID, WorkspaceId: m.WorkspaceID, State: m.State, MountConsent: m.MountConsent, MountId: m.MountID})
	}
	return out
}
func CreateProject(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.CreateRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	p, e := application.Create(ctx, flow.CreateCommand{Actor: middleware.UserID(ctx), CoordinatorWorkspaceID: req.CoordinatorWorkspaceId, Name: req.Name, Description: req.Description, RequestKey: req.RequestKey, SharedDirectory: req.SharedDirectory})
	if e != nil {
		failure(c, e)
		return
	}
	_, members, e := application.Get(ctx, middleware.UserID(ctx), p.ID)
	if e != nil {
		failure(c, e)
		return
	}
	c.JSON(201, response(p, members))
}
func GetProject(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.ProjectRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	p, m, e := application.Get(ctx, middleware.UserID(ctx), req.ProjectId)
	if e != nil {
		failure(c, e)
		return
	}
	c.JSON(200, response(p, m))
}
func ListProjects(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.ListRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	var rows []d.Project
	var e error
	if req.WorkspaceId != "" {
		rows, e = application.ListForWorkspace(ctx, middleware.UserID(ctx), req.WorkspaceId)
	} else {
		rows, e = application.List(ctx, middleware.UserID(ctx))
	}
	if e != nil {
		failure(c, e)
		return
	}
	out := &pb.ProjectsResponse{Projects: []*pb.ProjectResponse{}}
	for _, p := range rows {
		out.Projects = append(out.Projects, response(&p, nil))
	}
	c.JSON(200, out)
}
func PutProjectMember(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.MemberRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	p, m, e := application.SetMember(ctx, flow.MemberCommand{Actor: middleware.UserID(ctx), ProjectID: req.ProjectId, WorkspaceID: req.WorkspaceId, ExpectedVersion: req.ExpectedVersion, Confirm: req.Confirm, Remove: req.Remove, MountConsent: req.MountConsent})
	if e != nil {
		failure(c, e)
		return
	}
	c.JSON(200, response(p, m))
}
func DeleteProject(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.DeleteRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	p, e := application.Delete(ctx, middleware.UserID(ctx), req.ProjectId, req.ExpectedVersion)
	if e != nil {
		failure(c, e)
		return
	}
	c.JSON(200, response(p, nil))
}

// UpdateProject .
// @router /api/v1/teamwork-projects/:project_id [PUT]
func UpdateProject(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.UpdateRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	p, m, e := application.Update(ctx, flow.UpdateCommand{Actor: middleware.UserID(ctx), ProjectID: req.ProjectId, Name: req.Name, Description: req.Description, ExpectedVersion: req.ExpectedVersion})
	if e != nil {
		failure(c, e)
		return
	}
	c.JSON(200, response(p, m))
}

// ListRosterCandidates .
// @router /api/v1/teamwork-projects/:project_id/roster-candidates [GET]
func ListRosterCandidates(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.CandidatesRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	rows, next, e := application.Candidates(ctx, middleware.UserID(ctx), req.ProjectId, req.After, int(req.Limit))
	if e != nil {
		failure(c, e)
		return
	}
	out := &pb.CandidatesResponse{Candidates: []*pb.RosterCandidate{}, NextCursor: next}
	for _, v := range rows {
		out.Candidates = append(out.Candidates, &pb.RosterCandidate{WorkspaceId: v.WorkspaceID, Name: v.Name, OwnerUserId: v.OwnerUserID, State: v.State, Own: v.Own, CanInvoke: v.CanInvoke})
	}
	c.JSON(200, out)
}

// GetProjectContext .
// @router /internal/teamwork-projects/:project_id/context [GET]
func GetProjectContext(ctx context.Context, c *app.RequestContext) {
	if !ready(c) {
		return
	}
	var req pb.ProjectRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	result, e := application.RuntimeContext(ctx, middleware.UserID(ctx), req.ProjectId)
	if e != nil {
		failure(c, e)
		return
	}
	out := &pb.ContextResponse{Project: response(result.Project, nil), Members: []*pb.ContextMember{}}
	for _, v := range result.Members {
		out.Members = append(out.Members, &pb.ContextMember{Id: v.ID, WorkspaceId: v.WorkspaceID, OwnerUserId: v.OwnerUserID, Name: v.Name, State: v.State})
	}
	c.JSON(200, out)
}
