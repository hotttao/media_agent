package teamwork_access

import (
	"context"
	"errors"
	"media_agent/packages/platform-go-sdk/biz/shared/contract"
	"strings"
)

type API interface {
	CreateProject(context.Context, string, contract.TeamworkCreateInput) (contract.TeamworkProject, error)
	ListProjects(context.Context, string, string) (contract.TeamworkProjects, error)
	GetProject(context.Context, string, string) (contract.TeamworkProject, error)
	UpdateProject(context.Context, string, contract.TeamworkUpdateInput) (contract.TeamworkProject, error)
	PutProjectMember(context.Context, string, contract.TeamworkMemberInput) (contract.TeamworkProject, error)
	DeleteProject(context.Context, string, contract.TeamworkVersionInput) (contract.TeamworkProject, error)
	ListRosterCandidates(context.Context, string, contract.TeamworkPageInput) (contract.TeamworkCandidates, error)
	CreateRun(context.Context, string, contract.TeamworkRunCreateInput) (contract.TeamworkRun, error)
	RegisterProjectSession(context.Context, string, contract.TeamworkRunCreateInput) (contract.TeamworkRun, error)
	ListRuns(context.Context, string, contract.TeamworkPageInput) (contract.TeamworkRuns, error)
	GetRun(context.Context, string, string) (contract.TeamworkRunDetail, error)
	CloseRun(context.Context, string, contract.TeamworkRunCloseInput) (contract.TeamworkRun, error)
	SendProjectChat(context.Context, string, contract.TeamworkChatInput) (contract.TeamworkTask, error)
	ListProjectSessions(context.Context, string, contract.TeamworkPageInput) (contract.TeamworkSessions, error)
	GetRunTimeline(context.Context, string, contract.TeamworkTimelineInput) (contract.TeamworkTimeline, error)
	GetProjectTask(context.Context, string, string) (contract.TeamworkTask, error)
	CancelProjectTask(context.Context, string, string) (contract.TeamworkTask, error)
}
type Flow struct {
	api   API
	token func(context.Context) (string, error)
}

func New(api API, token func(context.Context) (string, error)) *Flow { return &Flow{api, token} }
func (u *Flow) CreateProject(ctx context.Context, in contract.TeamworkCreateInput) (contract.TeamworkProject, error) {
	var zero contract.TeamworkProject
	if e := contract.ValidateSegments(in.CoordinatorWorkspaceID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.CreateProject(ctx, "Bearer "+token, in)
}
func (u *Flow) ListProjects(ctx context.Context, in string) (contract.TeamworkProjects, error) {
	var zero contract.TeamworkProjects
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.ListProjects(ctx, "Bearer "+token, in)
}
func (u *Flow) GetProject(ctx context.Context, in string) (contract.TeamworkProject, error) {
	var zero contract.TeamworkProject
	if e := contract.ValidateSegments(in); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.GetProject(ctx, "Bearer "+token, in)
}
func (u *Flow) UpdateProject(ctx context.Context, in contract.TeamworkUpdateInput) (contract.TeamworkProject, error) {
	var zero contract.TeamworkProject
	if e := contract.ValidateSegments(in.ProjectID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.UpdateProject(ctx, "Bearer "+token, in)
}
func (u *Flow) PutProjectMember(ctx context.Context, in contract.TeamworkMemberInput) (contract.TeamworkProject, error) {
	var zero contract.TeamworkProject
	if e := contract.ValidateSegments(in.ProjectID, in.WorkspaceID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.PutProjectMember(ctx, "Bearer "+token, in)
}
func (u *Flow) DeleteProject(ctx context.Context, in contract.TeamworkVersionInput) (contract.TeamworkProject, error) {
	var zero contract.TeamworkProject
	if e := contract.ValidateSegments(in.ProjectID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.DeleteProject(ctx, "Bearer "+token, in)
}
func (u *Flow) ListRosterCandidates(ctx context.Context, in contract.TeamworkPageInput) (contract.TeamworkCandidates, error) {
	var zero contract.TeamworkCandidates
	if e := contract.ValidateSegments(in.ProjectID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.ListRosterCandidates(ctx, "Bearer "+token, in)
}
func (u *Flow) CreateRun(ctx context.Context, in contract.TeamworkRunCreateInput) (contract.TeamworkRun, error) {
	var zero contract.TeamworkRun
	if e := contract.ValidateSegments(in.ProjectID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.CreateRun(ctx, "Bearer "+token, in)
}
func (u *Flow) RegisterProjectSession(ctx context.Context, in contract.TeamworkRunCreateInput) (contract.TeamworkRun, error) {
	var zero contract.TeamworkRun
	if e := contract.ValidateSegments(in.ProjectID, in.SessionID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.RegisterProjectSession(ctx, "Bearer "+token, in)
}
func (u *Flow) ListRuns(ctx context.Context, in contract.TeamworkPageInput) (contract.TeamworkRuns, error) {
	var zero contract.TeamworkRuns
	if e := contract.ValidateSegments(in.ProjectID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.ListRuns(ctx, "Bearer "+token, in)
}
func (u *Flow) GetRun(ctx context.Context, in string) (contract.TeamworkRunDetail, error) {
	var zero contract.TeamworkRunDetail
	if e := contract.ValidateSegments(in); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.GetRun(ctx, "Bearer "+token, in)
}
func (u *Flow) CloseRun(ctx context.Context, in contract.TeamworkRunCloseInput) (contract.TeamworkRun, error) {
	var zero contract.TeamworkRun
	if e := contract.ValidateSegments(in.RunID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.CloseRun(ctx, "Bearer "+token, in)
}
func (u *Flow) SendProjectChat(ctx context.Context, in contract.TeamworkChatInput) (contract.TeamworkTask, error) {
	var zero contract.TeamworkTask
	if e := contract.ValidateSegments(in.RunID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.SendProjectChat(ctx, "Bearer "+token, in)
}
func (u *Flow) ListProjectSessions(ctx context.Context, in contract.TeamworkPageInput) (contract.TeamworkSessions, error) {
	var zero contract.TeamworkSessions
	if e := contract.ValidateSegments(in.ProjectID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.ListProjectSessions(ctx, "Bearer "+token, in)
}
func (u *Flow) GetRunTimeline(ctx context.Context, in contract.TeamworkTimelineInput) (contract.TeamworkTimeline, error) {
	var zero contract.TeamworkTimeline
	if e := contract.ValidateSegments(in.RunID); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.GetRunTimeline(ctx, "Bearer "+token, in)
}
func (u *Flow) GetProjectTask(ctx context.Context, in string) (contract.TeamworkTask, error) {
	var zero contract.TeamworkTask
	if e := contract.ValidateSegments(in); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.GetProjectTask(ctx, "Bearer "+token, in)
}
func (u *Flow) CancelProjectTask(ctx context.Context, in string) (contract.TeamworkTask, error) {
	var zero contract.TeamworkTask
	if e := contract.ValidateSegments(in); e != nil {
		return zero, e
	}
	token, e := u.token(ctx)
	if e != nil {
		return zero, e
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return zero, errors.New("invalid platform credential")
	}
	return u.api.CancelProjectTask(ctx, "Bearer "+token, in)
}
