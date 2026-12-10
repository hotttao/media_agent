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
	out := &pb.ProjectResponse{Id: p.ID, OrganizationId: p.OrganizationID, OwnerUserId: p.OwnerUserID, CoordinatorWorkspaceId: p.CoordinatorWorkspaceID, Name: p.Name, Description: p.Description, State: p.State, Version: p.Version, Members: []*pb.Member{}}
	for _, m := range members {
		out.Members = append(out.Members, &pb.Member{Id: m.ID, WorkspaceId: m.WorkspaceID, State: m.State})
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
	p, e := application.Create(ctx, flow.CreateCommand{Actor: middleware.UserID(ctx), CoordinatorWorkspaceID: req.CoordinatorWorkspaceId, Name: req.Name, Description: req.Description})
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
	p, m, e := application.SetMember(ctx, flow.MemberCommand{Actor: middleware.UserID(ctx), ProjectID: req.ProjectId, WorkspaceID: req.WorkspaceId, ExpectedVersion: req.ExpectedVersion, Confirm: req.Confirm, Remove: req.Remove})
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
