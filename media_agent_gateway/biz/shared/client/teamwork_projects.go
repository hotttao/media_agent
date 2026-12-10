package client

import (
	"context"
	"errors"
	hclient "github.com/cloudwego/hertz/pkg/app/client"
	"github.com/cloudwego/hertz/pkg/protocol"
	api "media_agent/hertz_gen/media_control/teamwork_project_service"
	pb "media_agent/hertz_gen/model/media_control/teamwork_project"
	"net/http"
)

var ErrTeamworkControlUnavailable = errors.New("teamwork Control unavailable")
var ErrTeamworkControlForbidden = errors.New("teamwork Control access denied")

type TeamworkMember struct{ ID, WorkspaceID, OwnerUserID, Name, State string }
type TeamworkProject struct {
	ID, OrganizationID, OwnerUserID, CoordinatorWorkspaceID, Name, Description, State string
	Version                                                                           int64
	SharedEnabled                                                                     bool
	SharedBindingID, ResourceState                                                    string
	Members                                                                           []TeamworkMember
}
type TeamworkControl struct{ BaseURL, ServiceToken string }

func (c TeamworkControl) api(actor string) (api.Client, error) {
	if actor == "" || c.ServiceToken == "" || c.BaseURL == "" {
		return nil, ErrTeamworkControlUnavailable
	}
	return api.NewTeamworkProjectServiceClient(c.BaseURL, api.WithHertzClientMiddleware(teamworkStatus), api.WithHeader(http.Header{"X-Control-Service-Token": {c.ServiceToken}, "X-Control-Acting-User-ID": {actor}}))
}
func teamworkStatus(next hclient.Endpoint) hclient.Endpoint {
	return func(ctx context.Context, req *protocol.Request, res *protocol.Response) error {
		if e := next(ctx, req, res); e != nil {
			return e
		}
		if res.StatusCode() != 200 {
			return teamworkResponseError(res.StatusCode())
		}
		return nil
	}
}
func projectFromDTO(v *pb.ProjectResponse) TeamworkProject {
	return TeamworkProject{ID: v.Id, OrganizationID: v.OrganizationId, OwnerUserID: v.OwnerUserId, CoordinatorWorkspaceID: v.CoordinatorWorkspaceId, Name: v.Name, Description: v.Description, State: v.State, Version: v.Version, SharedEnabled: v.SharedEnabled, SharedBindingID: v.SharedBindingId, ResourceState: v.ResourceState, Members: []TeamworkMember{}}
}
func teamworkResponseError(status int) error {
	if status == 401 || status == 403 || status == 404 {
		return ErrTeamworkControlForbidden
	}
	return ErrTeamworkControlUnavailable
}
func (c TeamworkControl) Inspect(ctx context.Context, actor, id string) (TeamworkProject, error) {
	service, e := c.api(actor)
	if e != nil {
		return TeamworkProject{}, e
	}
	v, response, e := service.GetProject(ctx, &pb.ProjectRequest{ProjectId: id})
	if errors.Is(e, ErrTeamworkControlForbidden) {
		return TeamworkProject{}, ErrTeamworkControlForbidden
	}
	if e != nil || response == nil || response.StatusCode() != 200 || v == nil {
		if response != nil {
			return TeamworkProject{}, teamworkResponseError(response.StatusCode())
		}
		return TeamworkProject{}, ErrTeamworkControlUnavailable
	}
	if v.Id != id || v.OrganizationId == "" || v.OwnerUserId == "" || v.CoordinatorWorkspaceId == "" || v.Version < 1 {
		return TeamworkProject{}, ErrTeamworkControlUnavailable
	}
	return projectFromDTO(v), nil
}
func (c TeamworkControl) Current(ctx context.Context, actor, id string) (TeamworkProject, error) {
	service, e := c.api(actor)
	if e != nil {
		return TeamworkProject{}, e
	}
	v, response, e := service.GetProjectContext(ctx, &pb.ProjectRequest{ProjectId: id})
	if errors.Is(e, ErrTeamworkControlForbidden) {
		return TeamworkProject{}, ErrTeamworkControlForbidden
	}
	if e != nil || response == nil || response.StatusCode() != 200 || v == nil || v.Project == nil {
		if response != nil {
			return TeamworkProject{}, teamworkResponseError(response.StatusCode())
		}
		return TeamworkProject{}, ErrTeamworkControlUnavailable
	}
	p := v.Project
	if p.Id != id || p.OrganizationId == "" || p.OwnerUserId != actor || p.CoordinatorWorkspaceId == "" || p.Version < 1 || p.State != "active" {
		return TeamworkProject{}, ErrTeamworkControlForbidden
	}
	out := projectFromDTO(p)
	seen := map[string]bool{}
	for _, m := range v.Members {
		if m.Id == "" || m.WorkspaceId == "" || m.OwnerUserId == "" || seen[m.WorkspaceId] {
			return TeamworkProject{}, ErrTeamworkControlUnavailable
		}
		seen[m.WorkspaceId] = true
		out.Members = append(out.Members, TeamworkMember{ID: m.Id, WorkspaceID: m.WorkspaceId, OwnerUserID: m.OwnerUserId, Name: m.Name, State: m.State})
	}
	return out, nil
}
