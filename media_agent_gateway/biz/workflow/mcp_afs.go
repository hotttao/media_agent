package workflow

import (
	"context"
	"encoding/json"
	"media_agent/media_agent_gateway/biz/shared/client"
	"time"
)

type AFSSharing interface {
	Share(context.Context, string, string, string, string) (client.AFSDirectory, error)
	Shares(context.Context, string, string) ([]client.AFSDirectory, error)
	GrantWorkspace(context.Context, string, string, string, string) error
	Mount(context.Context, string, string, string, string, string) (client.AFSMount, error)
	Mounts(context.Context, string, string) ([]client.AFSMount, error)
	Revoke(context.Context, string, client.AFSDirectory) (client.AFSDirectory, error)
}

func (w *MCPGateway) WithAFS(v AFSSharing) *MCPGateway { w.afs = v; return w }
func (w *MCPGateway) afsTools() []map[string]any {
	if w.afs == nil {
		return nil
	}
	tools := []map[string]any{}
	for _, v := range []struct {
		name, description string
		properties        map[string]any
		required          []string
	}{
		{"share_folder", "Create or reuse this Workspace's shared directory. Returns pending until actual mounts converge; repeat safely by name to check readiness. Does not expose directory keys.", map[string]any{"name": map[string]any{"type": "string"}}, []string{"name"}},
		{"grant_access", "Grant a shared directory to a target Workspace you manage and mount it there. Verify observed_state=mounted before asking the target Agent to read files.", map[string]any{"name": map[string]any{"type": "string"}, "target_workspace_id": map[string]any{"type": "string"}, "access": map[string]any{"type": "string", "enum": []string{"read_only", "read_write"}}}, []string{"name", "target_workspace_id"}},
		{"unshare_from_all", "Revoke platform access and reconcile unmounts from all current instances. File contents are retained; this is not physical deletion.", map[string]any{"name": map[string]any{"type": "string"}}, []string{"name"}},
	} {
		tools = append(tools, map[string]any{"name": "platform__" + v.name, "description": v.description, "inputSchema": map[string]any{"type": "object", "properties": v.properties, "required": v.required, "additionalProperties": false}})
	}
	return tools
}
func (w *MCPGateway) afsCall(ctx context.Context, scope MCPContext, name string, args map[string]any) ([]byte, error) {
	if w.afs == nil || scope.Kind != "managed_agent" {
		return nil, ErrMCPForbidden
	}
	folder, ok := args["name"].(string)
	if !ok || !afsAlias(folder) {
		return nil, ErrMCPArgument
	}
	for key := range args {
		if key != "name" && (name != "platform__grant_access" || key != "target_workspace_id" && key != "access") {
			return nil, ErrMCPArgument
		}
	}
	var directory client.AFSDirectory
	var mount client.AFSMount
	var e error
	workspace := scope.WorkspaceID
	if name == "platform__share_folder" {
		directory, e = w.afs.Share(ctx, scope.UserID, workspace, folder, "share:"+folder)
	} else {
		shares, err := w.afs.Shares(ctx, scope.UserID, workspace)
		if err != nil {
			return nil, ErrMCPUnavailable
		}
		found := false
		for _, v := range shares {
			if v.Name == folder {
				directory = v
				found = true
				break
			}
		}
		if !found {
			return nil, ErrMCPForbidden
		}
	}
	if e != nil {
		return nil, ErrMCPUnavailable
	}
	if name == "platform__unshare_from_all" {
		directory, e = w.afs.Revoke(ctx, scope.UserID, directory)
		if e != nil {
			return nil, ErrMCPUnavailable
		}
		return afsResult(map[string]any{"binding_id": directory.ID, "name": directory.Name, "state": directory.State, "files_retained": true})
	}
	if name == "platform__grant_access" {
		target, ok := args["target_workspace_id"].(string)
		if !ok || target == "" {
			return nil, ErrMCPArgument
		}
		workspace = target
		access := "read_only"
		if v, exists := args["access"]; exists {
			var ok bool
			access, ok = v.(string)
			if !ok || access != "read_only" && access != "read_write" {
				return nil, ErrMCPArgument
			}
		}
		if e = w.afs.GrantWorkspace(ctx, scope.UserID, directory.ID, target, access); e != nil {
			return nil, ErrMCPUnavailable
		}
		mount, e = w.afs.Mount(ctx, scope.UserID, directory.ID, target, folder, access)
		if e != nil {
			return nil, ErrMCPUnavailable
		}
	}
	waiting, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		mounts, err := w.afs.Mounts(waiting, scope.UserID, workspace)
		if err == nil {
			for _, v := range mounts {
				if v.BindingID == directory.ID && v.Name == folder {
					mount = v
					break
				}
			}
		}
		if mount.ObservedState == "mounted" || mount.ObservedState == "error" {
			break
		}
		select {
		case <-waiting.Done():
			return afsMountResult(directory, mount, workspace, folder)
		case <-ticker.C:
		}
	}
	return afsMountResult(directory, mount, workspace, folder)
}
func afsAlias(s string) bool {
	if len(s) < 1 || len(s) > 64 {
		return false
	}
	for i, c := range s {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		if i == 0 || c != '-' && c != '_' {
			return false
		}
	}
	return true
}
func afsMountResult(d client.AFSDirectory, m client.AFSMount, workspace, name string) ([]byte, error) {
	state := m.ObservedState
	if state == "" {
		state = "pending"
	}
	return afsResult(map[string]any{"binding_id": d.ID, "mount_id": m.ID, "workspace_id": workspace, "path": "/mnt/afs/" + name, "access": m.Access, "desired_state": m.State, "observed_state": state})
}
func afsResult(v map[string]any) ([]byte, error) {
	raw, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	return json.Marshal(map[string]any{"content": []map[string]any{{"type": "text", "text": string(raw)}}, "structuredContent": v})
}
