package client

import (
	"context"
	"github.com/cloudwego/hertz/pkg/common/config"
	tp "media_agent/hertz_gen/model/media_agent_gateway/agent_task"
	gp "media_agent/hertz_gen/model/media_agent_gateway/teamwork_project_runtime"
	cp "media_agent/hertz_gen/model/media_control/teamwork_project"
	"media_agent/packages/platform-go-sdk/biz/shared/contract"
	"time"
)

func (c *Clients) CreateProject(ctx context.Context, authorization string, in contract.TeamworkCreateInput) (contract.TeamworkProject, error) {
	var out contract.TeamworkProject
	value, raw, e := c.projects.CreateProject(withAuthorization(ctx, authorization), &cp.CreateRequest{CoordinatorWorkspaceId: in.CoordinatorWorkspaceID, Name: in.Name, Description: in.Description, RequestKey: in.RequestKey, SharedDirectory: in.SharedDirectory}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) ListProjects(ctx context.Context, authorization string, in string) (contract.TeamworkProjects, error) {
	var out contract.TeamworkProjects
	value, raw, e := c.projects.ListProjects(withAuthorization(ctx, authorization), &cp.ListRequest{WorkspaceId: in}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) GetProject(ctx context.Context, authorization string, in string) (contract.TeamworkProject, error) {
	var out contract.TeamworkProject
	value, raw, e := c.projects.GetProject(withAuthorization(ctx, authorization), &cp.ProjectRequest{ProjectId: in}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) UpdateProject(ctx context.Context, authorization string, in contract.TeamworkUpdateInput) (contract.TeamworkProject, error) {
	var out contract.TeamworkProject
	value, raw, e := c.projects.UpdateProject(withAuthorization(ctx, authorization), &cp.UpdateRequest{ProjectId: in.ProjectID, Name: in.Name, Description: in.Description, ExpectedVersion: in.ExpectedVersion}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) PutProjectMember(ctx context.Context, authorization string, in contract.TeamworkMemberInput) (contract.TeamworkProject, error) {
	var out contract.TeamworkProject
	value, raw, e := c.projects.PutProjectMember(withAuthorization(ctx, authorization), &cp.MemberRequest{ProjectId: in.ProjectID, WorkspaceId: in.WorkspaceID, ExpectedVersion: in.ExpectedVersion, Confirm: in.Confirm, Remove: in.Remove, MountConsent: in.MountConsent}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) DeleteProject(ctx context.Context, authorization string, in contract.TeamworkVersionInput) (contract.TeamworkProject, error) {
	var out contract.TeamworkProject
	value, raw, e := c.projects.DeleteProject(withAuthorization(ctx, authorization), &cp.DeleteRequest{ProjectId: in.ProjectID, ExpectedVersion: in.ExpectedVersion}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) ListRosterCandidates(ctx context.Context, authorization string, in contract.TeamworkPageInput) (contract.TeamworkCandidates, error) {
	var out contract.TeamworkCandidates
	value, raw, e := c.projects.ListRosterCandidates(withAuthorization(ctx, authorization), &cp.CandidatesRequest{ProjectId: in.ProjectID, After: in.After, Limit: in.Limit}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) CreateRun(ctx context.Context, authorization string, in contract.TeamworkRunCreateInput) (contract.TeamworkRun, error) {
	var out contract.TeamworkRun
	value, raw, e := c.projectRuns.CreateRun(withAuthorization(ctx, authorization), &gp.CreateRunRequest{ProjectId: in.ProjectID, RequestKey: in.RequestKey, SessionId: in.SessionID, Title: in.Title}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) RegisterProjectSession(ctx context.Context, authorization string, in contract.TeamworkRunCreateInput) (contract.TeamworkRun, error) {
	var out contract.TeamworkRun
	value, raw, e := c.projectRuns.RegisterProjectSession(withAuthorization(ctx, authorization), &gp.CreateRunRequest{ProjectId: in.ProjectID, RequestKey: in.RequestKey, SessionId: in.SessionID, Title: in.Title}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) ListRuns(ctx context.Context, authorization string, in contract.TeamworkPageInput) (contract.TeamworkRuns, error) {
	var out contract.TeamworkRuns
	value, raw, e := c.projectRuns.ListRuns(withAuthorization(ctx, authorization), &gp.ListRunsRequest{ProjectId: in.ProjectID, After: in.After, Limit: in.Limit}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) GetRun(ctx context.Context, authorization string, in string) (contract.TeamworkRunDetail, error) {
	var out contract.TeamworkRunDetail
	value, raw, e := c.projectRuns.GetRun(withAuthorization(ctx, authorization), &gp.RunRequest{RunId: in}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) CloseRun(ctx context.Context, authorization string, in contract.TeamworkRunCloseInput) (contract.TeamworkRun, error) {
	var out contract.TeamworkRun
	value, raw, e := c.projectRuns.CloseRun(withAuthorization(ctx, authorization), &gp.CloseRunRequest{RunId: in.RunID, ExpectedVersion: in.ExpectedVersion}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) SendProjectChat(ctx context.Context, authorization string, in contract.TeamworkChatInput) (contract.TeamworkTask, error) {
	var out contract.TeamworkTask
	value, raw, e := c.projectRuns.SendProjectChat(withAuthorization(ctx, authorization), &gp.ChatRequest{RunId: in.RunID, RequestKey: in.RequestKey, Message: in.Message}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) ListProjectSessions(ctx context.Context, authorization string, in contract.TeamworkPageInput) (contract.TeamworkSessions, error) {
	var out contract.TeamworkSessions
	value, raw, e := c.projectRuns.ListProjectSessions(withAuthorization(ctx, authorization), &gp.ListRunsRequest{ProjectId: in.ProjectID, After: in.After, Limit: in.Limit}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) GetRunTimeline(ctx context.Context, authorization string, in contract.TeamworkTimelineInput) (contract.TeamworkTimeline, error) {
	var out contract.TeamworkTimeline
	value, raw, e := c.projectRuns.GetRunTimeline(withAuthorization(ctx, authorization), &gp.TimelineRequest{RunId: in.RunID, After: in.After, Limit: in.Limit}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) GetProjectTask(ctx context.Context, authorization string, in string) (contract.TeamworkTask, error) {
	var out contract.TeamworkTask
	value, raw, e := c.projectTasks.GetTask(withAuthorization(ctx, authorization), &tp.GetTaskRequest{TaskId: in}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
func (c *Clients) CancelProjectTask(ctx context.Context, authorization string, in string) (contract.TeamworkTask, error) {
	var out contract.TeamworkTask
	value, raw, e := c.projectTasks.CancelTask(withAuthorization(ctx, authorization), &tp.CancelTaskRequest{TaskId: in}, config.WithRequestTimeout(30*time.Second))
	e = result(ctx, raw, e, value, &out)
	return out, e
}
