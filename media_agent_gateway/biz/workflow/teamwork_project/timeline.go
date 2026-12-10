package teamwork_project

import (
	"context"
	d "media_agent/media_agent_gateway/biz/domain/teamwork_runtime"
	"time"
)

// Timeline exposes delegated Call results; it does not read member-private
// Session messages or turn a SessionLink into permission to browse that history.
type TimelineCall struct {
	CallID, MemberID, WorkspaceID, SessionID, Status, ResultJSON, ErrorCode string
	ResultRevision                                                          int64
	CreatedAt, UpdatedAt                                                    time.Time
}

func (w *Workflow) Timeline(ctx context.Context, actor, runID, after string, limit int) ([]TimelineCall, string, error) {
	if _, _, e := w.Get(ctx, actor, runID); e != nil {
		return nil, "", e
	}
	if w.CallFacts == nil {
		return nil, "", d.ErrProjectInvalid
	}
	if limit < 1 {
		limit = 100
	}
	if limit > 200 {
		limit = 200
	}
	calls, e := w.CallFacts.CallsForRun(ctx, runID, after, limit)
	if e != nil {
		return nil, "", e
	}
	out := make([]TimelineCall, 0, len(calls))
	for _, c := range calls {
		if c.OwnerUserID != actor || c.ProjectRunID != runID {
			return nil, "", d.ErrProjectForbidden
		}
		out = append(out, TimelineCall{CallID: c.ID, MemberID: c.ProjectMemberID, WorkspaceID: c.TargetWorkspaceID, SessionID: c.ChildSessionID, Status: string(c.Phase), ResultRevision: c.ResultRevision, ResultJSON: c.ResultJSON, ErrorCode: c.ErrorCode, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt})
	}
	next := ""
	if len(calls) == limit {
		next = calls[len(calls)-1].ID
	}
	return out, next, nil
}
