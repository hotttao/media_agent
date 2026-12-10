package client

import (
	"context"
	"errors"
	gateway "media_agent/hertz_gen/media_agent_gateway/teamwork_project_runtime_service"
	pb "media_agent/hertz_gen/model/media_agent_gateway/teamwork_project_runtime"
	"net/http"
)

type TeamworkProjectEventPublisher struct{ client gateway.Client }

func NewTeamworkProjectEventPublisher(base, token string) (*TeamworkProjectEventPublisher, error) {
	c, e := gateway.NewTeamworkProjectRuntimeServiceClient(base, gateway.WithHeader(http.Header{"X-Control-Service-Token": {token}}))
	if e != nil {
		return nil, e
	}
	return &TeamworkProjectEventPublisher{client: c}, nil
}
func (c *TeamworkProjectEventPublisher) PublishProject(ctx context.Context, event, project, org, coordinator string, version int64, state string) error {
	_, response, e := c.client.ApplyProjectChanged(ctx, &pb.ProjectEventRequest{EventId: event, ProjectId: project, OrganizationId: org, CoordinatorWorkspaceId: coordinator, ProjectVersion: version, State: state})
	if e != nil || response == nil || response.StatusCode() != 200 {
		return errors.New("gateway project event delivery failed")
	}
	return nil
}
