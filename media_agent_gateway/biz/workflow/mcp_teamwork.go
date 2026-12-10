package workflow

import (
	"context"
	"encoding/json"
	"errors"
	d "media_agent/media_agent_gateway/biz/domain/teamwork_runtime"
	calls "media_agent/media_agent_gateway/biz/workflow/agent_call"
	projects "media_agent/media_agent_gateway/biz/workflow/teamwork_project"
)

func (w *MCPGateway) WithTeamworkProjects(flow *projects.Workflow) *MCPGateway {
	w.teamworkProjects = flow
	return w
}
func (w *MCPGateway) teamworkTools() []map[string]any {
	if w.teamworkProjects == nil {
		return nil
	}
	return []map[string]any{{"name": "platform__teamwork_context", "description": "Read the current Teamwork project brief, callable roster and shared directory status for this verified coordinator Turn. Call before delegating project work with platform__call_agent. Project identity is derived from the trusted task, never supplied as arguments. Ordinary Turns return active=false. Roster membership does not grant invoke or mount permission.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}, "annotations": map[string]any{"readOnlyHint": true}}}
}
func (w *MCPGateway) teamworkContext(ctx context.Context, scope MCPContext, params map[string]any) ([]byte, error) {
	if w.teamworkProjects == nil || scope.Kind != "managed_agent" {
		return nil, ErrMCPForbidden
	}
	args, ok := params["arguments"].(map[string]any)
	if !ok || len(args) != 0 {
		return nil, ErrMCPArgument
	}
	value, e := w.teamworkProjects.ContextForTurn(ctx, calls.Caller{UserID: scope.UserID, OrganizationID: scope.OrganizationID, WorkspaceID: scope.WorkspaceID, SessionID: scope.SessionID, TurnID: scope.TurnID, TaskID: scope.TaskID})
	if e != nil {
		if errors.Is(e, d.ErrProjectForbidden) || errors.Is(e, d.ErrProjectNotFound) {
			return nil, ErrMCPForbidden
		}
		return nil, ErrMCPUnavailable
	}
	payload := map[string]any{"active": false}
	if value != nil {
		p := value.Project
		members := []map[string]any{}
		for _, m := range p.Members {
			members = append(members, map[string]any{"member_id": m.ID, "workspace_id": m.WorkspaceID, "name": m.Name, "state": m.State})
		}
		payload = map[string]any{"active": true, "run_id": value.Run.ID, "project_id": p.ID, "name": p.Name, "brief": p.Description, "roster_version": p.Version, "coordinator_workspace_id": p.CoordinatorWorkspaceID, "members": members, "shared_enabled": p.SharedEnabled, "resource_state": p.ResourceState}
	}
	raw, e := json.Marshal(payload)
	if e != nil {
		return nil, e
	}
	return json.Marshal(map[string]any{"content": []map[string]any{{"type": "text", "text": string(raw)}}, "structuredContent": payload})
}
