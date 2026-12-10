package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	d "media_agent/media_agent_gateway/biz/domain/agent_call"
	calls "media_agent/media_agent_gateway/biz/workflow/agent_call"
)

func (w *MCPGateway) WithAgentCalls(flow *calls.Workflow) *MCPGateway { w.agentCalls = flow; return w }
func (w *MCPGateway) agentCallTools() []map[string]any {
	if w.agentCalls == nil {
		return nil
	}
	return []map[string]any{
		{"name": "platform__cancel_agent_call", "description": "Request cancellation of this invocation and its descendants. The Call remains pending until execution cancellation is confirmed.", "inputSchema": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"call_id"}, "properties": map[string]any{"call_id": map[string]any{"type": "string"}}}},
		{"name": "platform__call_agent", "description": "Delegate work to another authorized Workspace Agent. Use a stable request_key for retries. background returns immediately; foreground waits for a bounded time. A timeout does not cancel work. Foreground calls with a verified Turn use durable tool-result receipts and automatic fallback; poll reads do not consume results.", "inputSchema": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"target_workspace_id", "prompt", "request_key"}, "properties": map[string]any{"target_workspace_id": map[string]any{"type": "string"}, "prompt": map[string]any{"type": "string", "maxLength": 262144}, "request_key": map[string]any{"type": "string", "maxLength": 200}, "child_session_id": map[string]any{"type": "string"}, "background": map[string]any{"type": "boolean"}, "delivery_policy": map[string]any{"type": "string", "enum": []string{"automatic", "poll", "foreground_with_receipt"}}}}},
		{"name": "platform__get_agent_result", "description": "Read the exact invocation result by call_id. This does not consume or suppress automatic delivery.", "inputSchema": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"call_id"}, "properties": map[string]any{"call_id": map[string]any{"type": "string"}}}, "annotations": map[string]any{"readOnlyHint": true}},
	}
}
func (w *MCPGateway) agentCall(ctx context.Context, scope MCPContext, name string, args map[string]any) ([]byte, error) {
	if w.agentCalls == nil || scope.Kind != "managed_agent" {
		return nil, ErrMCPForbidden
	}
	caller := calls.Caller{UserID: scope.UserID, OrganizationID: scope.OrganizationID, WorkspaceID: scope.WorkspaceID, SessionID: scope.SessionID, TurnID: scope.TurnID, TaskID: scope.TaskID}
	var value *d.Call
	var e error
	foreground := false
	if name == "platform__get_agent_result" || name == "platform__cancel_agent_call" {
		id, ok := args["call_id"].(string)
		if !ok || id == "" || len(args) != 1 {
			return nil, ErrMCPArgument
		}
		if name == "platform__cancel_agent_call" {
			value, e = w.agentCalls.Cancel(ctx, caller, id)
		} else {
			value, e = w.agentCalls.Get(ctx, caller, id)
		}
	} else {
		for key := range args {
			switch key {
			case "target_workspace_id", "prompt", "request_key", "child_session_id", "background", "delivery_policy":
			default:
				return nil, ErrMCPArgument
			}
		}
		text := func(key string) (string, error) {
			v, ok := args[key]
			if !ok {
				return "", nil
			}
			s, ok := v.(string)
			if !ok {
				return "", ErrMCPArgument
			}
			return s, nil
		}
		target, x := text("target_workspace_id")
		if x != nil {
			return nil, x
		}
		prompt, x := text("prompt")
		if x != nil {
			return nil, x
		}
		key, x := text("request_key")
		if x != nil {
			return nil, x
		}
		child, x := text("child_session_id")
		if x != nil {
			return nil, x
		}
		policy, x := text("delivery_policy")
		if x != nil {
			return nil, x
		}
		background := false
		if v, exists := args["background"]; exists {
			var ok bool
			background, ok = v.(bool)
			if !ok {
				return nil, ErrMCPArgument
			}
		}
		if policy == "" {
			policy = "poll"
			if scope.TurnID != "" {
				policy = "foreground_with_receipt"
			}
			if background {
				policy = "automatic"
			}
		}
		if background && policy == "foreground_with_receipt" {
			return nil, ErrMCPArgument
		}
		foreground = !background && policy == "foreground_with_receipt"
		value, e = w.agentCalls.Create(ctx, caller, d.Request{TargetWorkspaceID: target, Prompt: prompt, RequestKey: key, ChildSessionID: child, DeliveryPolicy: policy})
		if e == nil && !background && !d.Terminal(value.Phase) {
			waiting, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			ticker := time.NewTicker(200 * time.Millisecond)
			defer ticker.Stop()
		waitLoop:
			for {
				select {
				case <-waiting.Done():
					break waitLoop
				case <-ticker.C:
					latest, err := w.agentCalls.Get(waiting, caller, value.ID)
					if err != nil {
						if waiting.Err() != nil {
							break waitLoop
						}
						return nil, callError(err)
					}
					value = latest
					if d.Terminal(value.Phase) || value.Phase == d.WaitingInput {
						break waitLoop
					}
				}
			}
		}
	}
	if e != nil {
		return nil, callError(e)
	}
	payload := map[string]any{"call_id": value.ID, "session_id": value.ChildSessionID, "status": value.Phase, "delivery_policy": value.DeliveryPolicy, "cancel_requested": value.CancelRequested, "result_revision": value.ResultRevision, "result": json.RawMessage(value.ResultJSON), "error_code": value.ErrorCode}
	if foreground {
		marker, err := w.agentCalls.OfferForeground(ctx, caller, value)
		if err != nil {
			return nil, callError(err)
		}
		if marker != nil {
			payload["_platform_delivery_receipt"] = map[string]any{"protocol_version": 1, "receipt_id": marker.ReceiptID, "call_id": marker.CallID, "result_revision": marker.ResultRevision, "parent_session_id": value.ParentSessionID, "parent_turn_id": marker.ParentTurnID}
		} else if value.ResultRevision > 0 {
			payload["result"] = nil
			payload["delivery_status"] = "automatic_or_already_offered"
		}
	}
	raw, e := json.Marshal(payload)
	if e != nil {
		return nil, e
	}
	return json.Marshal(map[string]any{"content": []map[string]any{{"type": "text", "text": string(raw)}}, "structuredContent": payload})
}
func callError(e error) error {
	switch {
	case errors.Is(e, d.ErrForbidden), errors.Is(e, d.ErrNotFound):
		return ErrMCPForbidden
	case errors.Is(e, d.ErrInvalid), errors.Is(e, d.ErrConflict), errors.Is(e, d.ErrBudget):
		return ErrMCPArgument
	default:
		return ErrMCPUnavailable
	}
}
