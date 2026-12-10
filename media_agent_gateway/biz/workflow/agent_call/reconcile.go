package agent_call

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	d "media_agent/media_agent_gateway/biz/domain/agent_call"
	sessions "media_agent/media_agent_gateway/biz/domain/agent_session"
	task "media_agent/media_agent_gateway/biz/domain/agent_task"
	taskservice "media_agent/media_agent_gateway/biz/service/agent_task"
	"media_agent/media_agent_gateway/biz/shared/client"
)

type TurnMessages interface {
	ListTurnMessages(context.Context, string, string, int64) ([]client.Message, error)
}

// Reconciler uses durable business rows as its recovery cursor. All execution
// side effects go through AgentTask's existing transactional Outbox and worker.
type Reconciler struct {
	*Workflow
	Runtimes client.Registry
	Routing  client.RuntimeRouter
}

func (r *Reconciler) runtime(ctx context.Context, s *sessions.Session) (client.Runtime, error) {
	if r.Routing != nil {
		return r.Routing.Facts(ctx, s)
	}
	v, ok := r.Runtimes.Get(s.AgentType)
	if !ok {
		return nil, fmt.Errorf("runtime unavailable")
	}
	return v, nil
}
func (r *Reconciler) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if e := r.Reconcile(ctx, 100); e != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "agent call reconciliation incomplete", "error", e)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (r *Reconciler) Reconcile(ctx context.Context, limit int) error {
	calls, e := r.Calls.ListPending(ctx, limit)
	if e != nil {
		return e
	}
	var combined error
	for _, c := range calls {
		operation, cancel := context.WithTimeout(ctx, 20*time.Second)
		e = r.reconcileCall(operation, c.ID)
		cancel()
		if e != nil && !errors.Is(e, d.ErrConflict) {
			combined = errors.Join(combined, e)
		}
	}
	deliveries, e := r.Calls.PendingDeliveries(ctx, limit)
	if e != nil {
		return errors.Join(combined, e)
	}
	for _, v := range deliveries {
		operation, cancel := context.WithTimeout(ctx, 20*time.Second)
		e = r.reconcileDelivery(operation, v)
		cancel()
		if e != nil && !errors.Is(e, d.ErrConflict) {
			combined = errors.Join(combined, e)
		}
	}
	return combined
}
func (r *Reconciler) touch(ctx context.Context, c *d.Call, phase d.Phase) error {
	c.Phase = phase
	c.UpdatedAt = time.Now().UTC()
	return r.Calls.Save(ctx, c, c.Version)
}
func (r *Reconciler) reconcileCall(ctx context.Context, id string) error {
	c, e := r.Calls.Get(ctx, id)
	if e != nil {
		return e
	}
	if d.Terminal(c.Phase) {
		return nil
	}
	if r.Invocations != nil && !c.CancelRequested {
		active, e := r.Invocations.WorkspaceActive(ctx, c.CallerWorkspaceID)
		if e != nil {
			return e
		}
		targetActive, e := r.Invocations.WorkspaceActive(ctx, c.TargetWorkspaceID)
		if e != nil {
			return e
		}
		allowed := active && targetActive
		if allowed && c.InvocationGrantID != "" {
			decision, e := r.Invocations.ResolveInvocation(ctx, c.InitiatorUserID, c.RootCallerWorkspaceID, c.TargetWorkspaceID)
			if e != nil {
				return e
			}
			allowed = decision.Allowed && decision.GrantID == c.InvocationGrantID && decision.GrantRevision == c.InvocationGrantRevision && decision.ExecutionUserID == c.ExecutionOwner()
		}
		if !allowed {
			if e := r.requestCancellation(ctx, c); e != nil {
				return e
			}
		}
	}
	// Rotate before external queries so one unavailable runtime cannot starve
	// every other invocation in a bounded batch.
	if e = r.touch(ctx, c, c.Phase); e != nil {
		return e
	}
	if c.CancelRequested {
		children, e := r.Calls.Children(ctx, c.ID)
		if e != nil {
			return e
		}
		for _, child := range children {
			if e = r.requestCancellation(ctx, &child); e != nil {
				return e
			}
		}
	}
	executions, e := r.Calls.Executions(ctx, c.ID)
	if e != nil {
		return e
	}
	if len(executions) == 0 {
		return d.ErrConflict
	}
	s, e := r.Registrations.GetOwned(ctx, c.ChildSessionID, c.ExecutionOwner())
	if e != nil {
		return e
	}
	runtime, e := r.runtime(ctx, s)
	if e != nil {
		return e
	}
	var last *task.Task
	allTerminal := true
	phase := d.Completed
	for _, execution := range executions {
		t, e := r.Tasks.Get(ctx, execution.TaskID, c.ExecutionOwner())
		if e != nil {
			return e
		}
		if t.SessionID != c.ChildSessionID || t.WorkspaceID != c.TargetWorkspaceID {
			return d.ErrConflict
		}
		if c.CancelRequested && !task.IsTerminal(t.Status) {
			t, e = r.Tasks.Cancel(ctx, t.ID, c.ExecutionOwner())
			if e != nil && !errors.Is(e, task.ErrConflict) {
				return e
			}
			if t == nil {
				return d.ErrConflict
			}
		}
		last = t
		if t.Status == task.StatusFailed && phase != d.Cancelled {
			phase = d.Failed
		}
		if t.Status == task.StatusCancelled {
			phase = d.Cancelled
			if t.TurnID == "" && t.SubmissionStarted {
				c.ErrorCode = "cancel_outcome_unknown"
				return r.touch(ctx, c, d.Settling)
			}
			if t.TurnID != "" {
				observed, e := runtime.GetTurn(ctx, s.ID, t.TurnID)
				if e != nil {
					return e
				}
				if observed.SessionID != s.ID || observed.TurnID != t.TurnID {
					return d.ErrConflict
				}
				switch observed.Status {
				case "completed", "failed", "interrupted", "cancelled":
				default:
					return r.touch(ctx, c, d.Settling)
				}
			}
		}
		if !task.IsTerminal(t.Status) {
			allTerminal = false
		}
		if t.TurnID != "" && !task.IsTerminal(t.Status) {
			requests, e := runtime.ListAgentRequests(ctx, s.ID, t.TurnID)
			if e != nil {
				return e
			}
			for _, req := range requests {
				if req.Status != "pending" || req.TurnID != t.TurnID || req.SessionID != s.ID {
					continue
				}
				results, e := r.Calls.Results(ctx, c.ID)
				if e != nil {
					return e
				}
				known := false
				for _, old := range results {
					if old.RequestID == req.RequestID {
						known = true
						break
					}
				}
				if !known {
					raw, _ := json.Marshal(map[string]any{"request_id": req.RequestID, "request_type": req.RequestType, "payload": req.Payload, "turn_id": req.TurnID, "session_id": s.ID})
					return r.publish(ctx, c, "needs_input", req.TurnID, req.RequestID, string(raw), d.WaitingInput)
				}
				return r.touch(ctx, c, d.WaitingInput)
			}
		}
	}
	children, e := r.Calls.Children(ctx, c.ID)
	if e != nil {
		return e
	}
	for _, child := range children {
		if !d.Terminal(child.Phase) {
			return r.touch(ctx, c, d.WaitingDescendants)
		}
		ds, e := r.Calls.Deliveries(ctx, child.ID)
		if e != nil {
			return e
		}
		for _, delivery := range ds {
			if delivery.Status == "pending" || delivery.Status == "submitted" {
				return r.touch(ctx, c, d.WaitingDescendants)
			}
		}
	}
	if !allTerminal {
		return r.touch(ctx, c, d.Running)
	}
	if last == nil {
		return d.ErrConflict
	}
	if c.CancelRequested {
		phase = d.Cancelled
	}
	if e = r.touch(ctx, c, d.Settling); e != nil {
		return e
	}
	payload := map[string]any{"call_id": c.ID, "session_id": c.ChildSessionID, "turn_id": last.TurnID, "task_id": last.ID, "status": phase, "error_code": last.ErrorCode}
	if last.TurnID != "" {
		query, ok := runtime.(TurnMessages)
		if !ok {
			return fmt.Errorf("runtime lacks exact Turn result queries")
		}
		refs := []string{}
		parts := []string{}
		var after int64
		size := 0
		truncated := false
		for page := 0; ; page++ {
			if page >= 1024 {
				return fmt.Errorf("result query page budget exceeded")
			}
			messages, e := query.ListTurnMessages(ctx, s.ID, last.TurnID, after)
			if e != nil {
				return e
			}
			if len(messages) == 0 {
				break
			}
			for _, m := range messages {
				if m.SessionID != s.ID || m.TurnID != last.TurnID || m.Sequence <= after {
					return fmt.Errorf("runtime result query violated invocation identity or sequence")
				}
				after = m.Sequence
				if m.Role != "assistant" {
					continue
				}
				if len(refs) < 10000 {
					refs = append(refs, m.MessageID)
				} else {
					truncated = true
				}
				raw := string(m.ContentRef)
				if size+len(raw) > 16<<10 {
					raw = truncateUTF8(raw, (16<<10)-size)
					truncated = true
				}
				if raw != "" {
					parts = append(parts, raw)
					size += len(raw)
				}
			}
		}
		payload["message_ids"] = refs
		payload["summary"] = strings.Join(parts, "\n")
		payload["truncated"] = truncated
	}
	if phase == d.Cancelled {
		c.ErrorCode = "cancelled"
	}
	raw, _ := json.Marshal(payload)
	return r.publish(ctx, c, "final", last.TurnID, "", string(raw), phase)
}
func truncateUTF8(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
func (r *Reconciler) publish(ctx context.Context, c *d.Call, kind, turnID, requestID, content string, phase d.Phase) error {
	now := time.Now().UTC()
	result := &d.Result{CallID: c.ID, Revision: c.ResultRevision + 1, Kind: kind, TurnID: turnID, RequestID: requestID, ContentJSON: content, CreatedAt: now}
	return r.Tx.RunInTx(ctx, func(tx context.Context) error {
		// Creation of nested calls uses the same admission lock. A child cannot be
		// attached after we have concluded there are no unsettled descendants.
		if e := r.Calls.LockAdmission(tx, c.ChildSessionID); e != nil {
			return e
		}
		current, e := r.Calls.Get(tx, c.ID)
		if e != nil {
			return e
		}
		if current.Version != c.Version {
			return d.ErrConflict
		}
		if kind == "final" {
			children, e := r.Calls.Children(tx, c.ID)
			if e != nil {
				return e
			}
			for _, child := range children {
				if !d.Terminal(child.Phase) {
					return d.ErrConflict
				}
			}
		}
		if e = c.Publish(*result, phase, now); e != nil {
			return e
		}
		if e = r.Calls.AddResult(tx, result); e != nil {
			return e
		}
		if e = r.Calls.Save(tx, c, c.Version); e != nil {
			return e
		}
		if c.DeliveryPolicy == "poll" {
			return nil
		}
		return r.Calls.CreateDelivery(tx, &d.Delivery{ID: uuid.NewString(), CallID: c.ID, ParentSessionID: c.ParentSessionID, ParentTaskID: uuid.NewString(), Kind: kind, ResultRevision: result.Revision, Status: "pending", ReceiptJSON: "{}", Version: 1, CreatedAt: now, UpdatedAt: now})
	})
}
func (r *Reconciler) reconcileDelivery(ctx context.Context, v d.Delivery) error {
	v.UpdatedAt = time.Now().UTC()
	if e := r.Calls.SaveDelivery(ctx, &v, v.Version); e != nil {
		return e
	}
	c, e := r.Calls.Get(ctx, v.CallID)
	if e != nil {
		return e
	}
	if r.Invocations != nil {
		active, e := r.Invocations.WorkspaceActive(ctx, c.CallerWorkspaceID)
		if e != nil {
			return e
		}
		if !active {
			v.Status = "dropped"
			v.ErrorCode = "parent_workspace_inactive"
			v.UpdatedAt = time.Now().UTC()
			return r.Calls.SaveDelivery(ctx, &v, v.Version)
		}
	}
	parent, e := r.Registrations.GetOwned(ctx, v.ParentSessionID, c.OwnerUserID)
	if errors.Is(e, sessions.ErrNotFound) {
		v.Status = "dropped"
		v.ErrorCode = "parent_deleted"
		return r.Calls.SaveDelivery(ctx, &v, v.Version)
	}
	if e != nil {
		return e
	}
	if parent.Status != "active" && parent.Status != "starting" {
		v.Status = "dropped"
		v.ErrorCode = "parent_inactive"
		return r.Calls.SaveDelivery(ctx, &v, v.Version)
	}
	var foreground *d.ForegroundClaim
	if v.Status == "pending" && c.DeliveryPolicy == "foreground_with_receipt" {
		store, ok := r.Calls.(d.ForegroundRepository)
		if !ok {
			return d.ErrInvalid
		}
		foreground, e = store.Foreground(ctx, c.ID)
		if e != nil {
			return e
		}
		if foreground.State != "closed" && (foreground.ResultRevision == 0 || foreground.ResultRevision == v.ResultRevision) {
			runtime, e := r.runtime(ctx, parent)
			if e != nil {
				return e
			}
			reader, ok := runtime.(client.ToolReceiptReader)
			if !ok {
				return d.ErrInvalid
			}
			proof, e := reader.ToolResultReceipt(ctx, parent.ID, foreground.ParentTurnID, foreground.ReceiptID)
			if e != nil {
				return e
			}
			if receiptMatches(proof, foreground, parent.ID, v.ResultRevision) {
				raw, _ := json.Marshal(proof)
				return r.Tx.RunInTx(ctx, func(tx context.Context) error {
					if e := r.Calls.LockAdmission(tx, parent.ID); e != nil {
						return e
					}
					foreground.State = "closed"
					if e := store.SaveForeground(tx, foreground, foreground.Version); e != nil {
						return e
					}
					v.Status = "consumed"
					v.ReceiptJSON = string(raw)
					return r.Calls.SaveDelivery(tx, &v, v.Version)
				})
			}
			if proof == nil || proof.Status != "closed" || proof.ReceiptID != foreground.ReceiptID || proof.ParentSessionID != parent.ID || proof.ParentTurnID != foreground.ParentTurnID {
				return nil
			}
			// Terminal Turn with no receipt: its session lock prevents late writes.
			foreground.State = "closed"
		} else {
			foreground = nil
		}
	}
	if v.Status == "pending" {
		runtime, e := r.runtime(ctx, parent)
		if e != nil {
			return e
		}
		state, e := runtime.GetRuntimeSession(ctx, parent.ID)
		if e != nil {
			return e
		}
		if state.Status == "paused" {
			return nil
		}
		if state.Status != "active" {
			v.ErrorCode = "parent_unavailable"
			return r.Calls.SaveDelivery(ctx, &v, v.Version)
		}
		results, e := r.Calls.Results(ctx, c.ID)
		if e != nil {
			return e
		}
		content := ""
		for _, result := range results {
			if result.Revision == v.ResultRevision {
				content = result.ContentJSON
				break
			}
		}
		if content == "" {
			return d.ErrConflict
		}
		// The metadata is presentation only. Trusted provenance is supplied by the
		// stable Task source/execution link, never parsed from this text by an authorization policy.
		input, _ := json.Marshal(map[string]any{"message": fmt.Sprintf("Agent call %s result (%s, revision %d):\n%s", c.ID, v.Kind, v.ResultRevision, content)})
		return r.Tx.RunInTx(ctx, func(tx context.Context) error {
			if e := r.Calls.LockAdmission(tx, parent.ID); e != nil {
				return e
			}
			if foreground != nil {
				if e := r.Calls.(d.ForegroundRepository).SaveForeground(tx, foreground, foreground.Version); e != nil {
					return e
				}
			}
			incoming, e := r.Calls.ActiveForChild(tx, parent.ID)
			if e != nil && !errors.Is(e, d.ErrNotFound) {
				return e
			}
			if c.ParentCallID != "" && (incoming == nil || incoming.ID != c.ParentCallID) {
				v.Status = "dropped"
				v.ErrorCode = "parent_invocation_changed"
				return r.Calls.SaveDelivery(tx, &v, v.Version)
			}
			if incoming != nil && incoming.ID == c.ParentCallID && incoming.CancelRequested {
				v.Status = "dropped"
				v.ErrorCode = "parent_call_cancelled"
				return r.Calls.SaveDelivery(tx, &v, v.Version)
			}
			t, e := r.Tasks.Create(tx, taskservice.CreateCommand{Internal: true, TaskID: v.ParentTaskID, Owner: c.OwnerUserID, WorkspaceID: parent.WorkspaceID, SessionID: parent.ID, Source: "agent_call_result", SourceResourceID: v.ID, IdempotencyKey: v.ID, InputJSON: string(input)})
			if e != nil {
				return e
			}
			// Pending rows reserve their ID before submission. The Task service uses
			// its source key to return the same Task on every interrupted retry.
			v.ParentTaskID = t.ID

			if incoming != nil && incoming.ID == c.ParentCallID {
				executions, e := r.Calls.Executions(tx, incoming.ID)
				if e != nil {
					return e
				}
				known := false
				for _, old := range executions {
					if old.TaskID == t.ID {
						known = true
						break
					}
				}
				if !known {
					if e = r.Calls.AddExecution(tx, &d.Execution{CallID: incoming.ID, TaskID: t.ID, Role: "descendant_continuation", CauseKey: v.ID, Sequence: int64(len(executions) + 1), CreatedAt: time.Now().UTC()}); e != nil {
						return e
					}
					incoming.UpdatedAt = time.Now().UTC()
					incoming.Phase = d.Running
					if e = r.Calls.Save(tx, incoming, incoming.Version); e != nil {
						return e
					}
				}
			}
			v.Status = "submitted"
			return r.Calls.SaveDelivery(tx, &v, v.Version)
		})
	}
	t, e := r.Tasks.Get(ctx, v.ParentTaskID, c.OwnerUserID)
	if e != nil {
		return e
	}
	if t.SessionID != parent.ID || t.SourceResourceID != v.ID {
		return d.ErrConflict
	}
	if t.TurnID != "" {
		raw, _ := json.Marshal(map[string]any{"turn_id": t.TurnID, "task_id": t.ID, "session_id": parent.ID})
		if e = v.Accepted(string(raw), time.Now().UTC()); e != nil {
			return e
		}
		return r.Calls.SaveDelivery(ctx, &v, v.Version)
	}
	if task.IsTerminal(t.Status) {
		v.Status = "dropped"
		v.ErrorCode = t.ErrorCode
		return r.Calls.SaveDelivery(ctx, &v, v.Version)
	}
	return nil
}

func (r *Reconciler) QuiesceWorkspace(ctx context.Context, id string) (bool, error) {
	if id == "" {
		return false, d.ErrInvalid
	}
	reader, ok := r.Calls.(interface {
		ActiveForWorkspace(context.Context, string) ([]d.Call, error)
	})
	if !ok {
		return false, d.ErrInvalid
	}
	if r.Invocations == nil {
		return false, d.ErrForbidden
	}
	active, e := r.Invocations.WorkspaceActive(ctx, id)
	if e != nil {
		return false, e
	}
	if active {
		return false, d.ErrForbidden
	}
	store, ok := r.Calls.(workspaceFenceStore)
	if !ok {
		return false, d.ErrInvalid
	}
	if e = r.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := r.Calls.LockAdmission(tx, "workspace:"+id); e != nil {
			return e
		}
		return store.FenceWorkspace(tx, id)
	}); e != nil {
		return false, e
	}
	rows, e := reader.ActiveForWorkspace(ctx, id)
	if e != nil {
		return false, e
	}
	for _, c := range rows {
		if e = r.requestCancellation(ctx, &c); e != nil {
			return false, e
		}
	}
	return len(rows) == 0, nil
}
