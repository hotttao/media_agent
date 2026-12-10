package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	tasks "media_agent/media_agent_gateway/biz/domain/agent_task"
	d "media_agent/media_agent_gateway/biz/domain/teamwork_runtime"
	"media_agent/media_agent_gateway/biz/shared/client"
	projects "media_agent/media_agent_gateway/biz/workflow/teamwork_project"
	"testing"
)

type projectScopeStore struct {
	d.ProjectRepository
	run   d.ProjectRun
	input d.ProjectInput
}

func (s projectScopeStore) SessionLink(context.Context, string) (*d.ProjectSessionLink, error) {
	return &d.ProjectSessionLink{RunID: s.run.ID, Role: "coordinator"}, nil
}
func (s projectScopeStore) GetRun(context.Context, string, bool) (*d.ProjectRun, error) {
	v := s.run
	return &v, nil
}
func (s projectScopeStore) FindInput(context.Context, string, string) (*d.ProjectInput, error) {
	v := s.input
	return &v, nil
}

type projectScopeTasks struct{ task tasks.Task }

func (s projectScopeTasks) Get(context.Context, string) (*tasks.Task, error) {
	v := s.task
	return &v, nil
}

type projectScopeControl struct {
	projects.Control
	value client.TeamworkProject
}

func (s projectScopeControl) Current(context.Context, string, string) (client.TeamworkProject, error) {
	return s.value, nil
}
func TestTeamworkToolUsesNativeTaskProvenanceAndRejectsProjectArguments(t *testing.T) {
	taskID := uuid.NewString()
	scope := MCPContext{Kind: "managed_agent", TaskID: taskID, TurnID: "turn", UserID: "owner", OrganizationID: "org", WorkspaceID: "coordinator", SessionID: "parent"}
	run := d.ProjectRun{ID: "run", ProjectID: "project", OwnerUserID: "owner", OrganizationID: "org", CoordinatorWorkspaceID: "coordinator", CoordinatorSessionID: "parent", State: "active"}
	w := (&MCPGateway{}).WithTeamworkProjects(&projects.Workflow{Store: projectScopeStore{run: run, input: d.ProjectInput{TaskID: taskID}}, TaskFacts: projectScopeTasks{tasks.Task{ID: taskID, RequestedBy: "owner", WorkspaceID: "coordinator", SessionID: "parent", Source: "teamwork_chat", SourceResourceID: "run", Status: tasks.StatusRunning, SubmissionStarted: true, TurnID: "turn"}}, Control: projectScopeControl{value: client.TeamworkProject{ID: "project", OwnerUserID: "owner", OrganizationID: "org", CoordinatorWorkspaceID: "coordinator", Name: "Review", Description: "current brief", Version: 7, Members: []client.TeamworkMember{{ID: "member", WorkspaceID: "target", OwnerUserID: "private-execution-owner"}}}}})
	ctx := context.Background()
	params := map[string]any{"name": "platform__teamwork_context", "arguments": map[string]any{}}
	raw, e := w.platformCall(ctx, scope, "tools/call", params, "")
	if e != nil {
		t.Fatal(e)
	}
	var result struct {
		StructuredContent struct {
			Active  bool   `json:"active"`
			Brief   string `json:"brief"`
			Version int64  `json:"roster_version"`
		} `json:"structuredContent"`
	}
	if json.Unmarshal(raw, &result) != nil || !result.StructuredContent.Active || result.StructuredContent.Brief != "current brief" || result.StructuredContent.Version != 7 {
		t.Fatal(string(raw))
	}
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	members := body["structuredContent"].(map[string]any)["members"].([]any)
	if _, exists := members[0].(map[string]any)["owner_user_id"]; exists {
		t.Fatal("tool exposed execution owner")
	}
	forged := map[string]any{"name": "platform__teamwork_context", "arguments": map[string]any{"project_id": "other"}}
	if _, e = w.platformCall(ctx, scope, "tools/call", forged, ""); !errors.Is(e, ErrMCPArgument) {
		t.Fatal("caller selected authority", e)
	}
	scope.TaskID = ""
	raw, e = w.platformCall(ctx, scope, "tools/call", params, "")
	if e != nil {
		t.Fatal(e)
	}
	_ = json.Unmarshal(raw, &result)
	if result.StructuredContent.Active {
		t.Fatal("ordinary Session acquired project context")
	}
	scope.TaskID = taskID
	scope.TurnID = "different"
	if _, e = w.platformCall(ctx, scope, "tools/call", params, ""); !errors.Is(e, ErrMCPForbidden) {
		t.Fatal("unrelated Turn acquired project", e)
	}
}
