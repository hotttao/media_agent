package agent_call

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"media_agent/media_agent_gateway/biz/dal"
	"media_agent/media_agent_gateway/biz/dal/model"
	d "media_agent/media_agent_gateway/biz/domain/agent_call"
)

type Repository struct{ db *gorm.DB }

func New(db *gorm.DB) *Repository { return &Repository{db: db} }

var _ d.Repository = (*Repository)(nil)

func mapped(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return d.ErrNotFound
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return d.ErrConflict
	}
	return err
}
func (r *Repository) Create(ctx context.Context, v *d.Call) error {
	return mapped(dal.FromContext(ctx, r.db).Create(callRow(v)).Error)
}
func (r *Repository) find(ctx context.Context, where string, args ...any) (*d.Call, error) {
	var row model.AgentCall
	if e := dal.FromContext(ctx, r.db).Where(where, args...).First(&row).Error; e != nil {
		return nil, mapped(e)
	}
	return callDomain(row), nil
}
func (r *Repository) Get(ctx context.Context, id string) (*d.Call, error) {
	return r.find(ctx, "id=?", id)
}
func (r *Repository) FindByKey(ctx context.Context, parent, key string) (*d.Call, error) {
	return r.find(ctx, "parent_session_id=? AND request_key=?", parent, key)
}
func (r *Repository) ActiveForChild(ctx context.Context, id string) (*d.Call, error) {
	return r.find(ctx, "child_session_id=? AND phase NOT IN ?", id, []string{"completed", "failed", "cancelled"})
}
func (r *Repository) list(ctx context.Context, limit int, where string, args ...any) ([]d.Call, error) {
	var rows []model.AgentCall
	q := dal.FromContext(ctx, r.db).Where(where, args...).Order("updated_at,id")
	if limit > 0 {
		q = q.Limit(bounded(limit))
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]d.Call, 0, len(rows))
	for _, v := range rows {
		out = append(out, *callDomain(v))
	}
	return out, nil
}
func (r *Repository) ForChild(ctx context.Context, id string, limit int) ([]d.Call, error) {
	return r.list(ctx, limit, "child_session_id=?", id)
}
func (r *Repository) ListPending(ctx context.Context, limit int) ([]d.Call, error) {
	return r.list(ctx, bounded(limit), "phase NOT IN ?", []string{"completed", "failed", "cancelled"})
}
func (r *Repository) Children(ctx context.Context, id string) ([]d.Call, error) {
	return r.list(ctx, 0, "parent_call_id=?", id)
}
func (r *Repository) Save(ctx context.Context, v *d.Call, expected int64) error {
	res := dal.FromContext(ctx, r.db).Model(&model.AgentCall{}).Where("id=? AND version=?", v.ID, expected).Updates(map[string]any{"cancel_requested": v.CancelRequested, "phase": string(v.Phase), "result_revision": v.ResultRevision, "result_json": v.ResultJSON, "error_code": v.ErrorCode, "version": expected + 1, "updated_at": v.UpdatedAt})
	if res.Error != nil {
		return mapped(res.Error)
	}
	if res.RowsAffected == 0 {
		return d.ErrConflict
	}
	v.Version = expected + 1
	return nil
}
func (r *Repository) AddExecution(ctx context.Context, v *d.Execution) error {
	return mapped(dal.FromContext(ctx, r.db).Create(&model.AgentCallExecution{CallID: v.CallID, Sequence: v.Sequence, TaskID: v.TaskID, Role: v.Role, CauseKey: v.CauseKey, TurnID: v.TurnID, CreatedAt: v.CreatedAt}).Error)
}
func (r *Repository) Executions(ctx context.Context, id string) ([]d.Execution, error) {
	var rows []model.AgentCallExecution
	if e := dal.FromContext(ctx, r.db).Where("call_id=?", id).Order("sequence").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.Execution, 0, len(rows))
	for _, v := range rows {
		out = append(out, d.Execution{CallID: v.CallID, Sequence: v.Sequence, TaskID: v.TaskID, Role: v.Role, CauseKey: v.CauseKey, TurnID: v.TurnID, CreatedAt: v.CreatedAt})
	}
	return out, nil
}
func (r *Repository) AddResult(ctx context.Context, v *d.Result) error {
	return mapped(dal.FromContext(ctx, r.db).Create(&model.AgentCallResult{CallID: v.CallID, Revision: v.Revision, Kind: v.Kind, TurnID: v.TurnID, RequestID: v.RequestID, ContentJSON: v.ContentJSON, CreatedAt: v.CreatedAt}).Error)
}
func (r *Repository) Results(ctx context.Context, id string) ([]d.Result, error) {
	var rows []model.AgentCallResult
	if e := dal.FromContext(ctx, r.db).Where("call_id=?", id).Order("revision").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.Result, 0, len(rows))
	for _, v := range rows {
		out = append(out, d.Result{CallID: v.CallID, Revision: v.Revision, Kind: v.Kind, TurnID: v.TurnID, RequestID: v.RequestID, ContentJSON: v.ContentJSON, CreatedAt: v.CreatedAt})
	}
	return out, nil
}
func (r *Repository) CreateDelivery(ctx context.Context, v *d.Delivery) error {
	return mapped(dal.FromContext(ctx, r.db).Create(&model.AgentCallDelivery{ID: v.ID, CallID: v.CallID, ParentSessionID: v.ParentSessionID, ParentTaskID: v.ParentTaskID, Kind: v.Kind, Status: v.Status, ResultRevision: v.ResultRevision, Version: v.Version, ReceiptJSON: v.ReceiptJSON, ErrorCode: v.ErrorCode, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}).Error)
}
func (r *Repository) deliveries(ctx context.Context, limit int, where string, args ...any) ([]d.Delivery, error) {
	var rows []model.AgentCallDelivery
	q := dal.FromContext(ctx, r.db).Where(where, args...).Order("updated_at,id")
	if limit > 0 {
		q = q.Limit(bounded(limit))
	}
	if e := q.Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.Delivery, 0, len(rows))
	for _, v := range rows {
		out = append(out, d.Delivery{ID: v.ID, CallID: v.CallID, ParentSessionID: v.ParentSessionID, ParentTaskID: v.ParentTaskID, Kind: v.Kind, Status: v.Status, ResultRevision: v.ResultRevision, Version: v.Version, ReceiptJSON: v.ReceiptJSON, ErrorCode: v.ErrorCode, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt})
	}
	return out, nil
}
func (r *Repository) Deliveries(ctx context.Context, id string) ([]d.Delivery, error) {
	return r.deliveries(ctx, 0, "call_id=?", id)
}
func (r *Repository) PendingDeliveries(ctx context.Context, limit int) ([]d.Delivery, error) {
	return r.deliveries(ctx, bounded(limit), "status IN ?", []string{"pending", "submitted"})
}
func (r *Repository) SaveDelivery(ctx context.Context, v *d.Delivery, expected int64) error {
	res := dal.FromContext(ctx, r.db).Model(&model.AgentCallDelivery{}).Where("id=? AND version=?", v.ID, expected).Updates(map[string]any{"status": v.Status, "receipt_json": v.ReceiptJSON, "error_code": v.ErrorCode, "version": expected + 1, "updated_at": v.UpdatedAt})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return d.ErrConflict
	}
	v.Version = expected + 1
	return nil
}
func bounded(n int) int {
	if n <= 0 || n > 1000 {
		return 100
	}
	return n
}
func callRow(v *d.Call) *model.AgentCall {
	return &model.AgentCall{ProjectRunID: v.ProjectRunID, ProjectMemberID: v.ProjectMemberID, ProjectRosterVersion: v.ProjectRosterVersion, InitiatorUserID: v.InitiatorUserID, RootCallerWorkspaceID: v.RootCallerWorkspaceID, ExecutionUserID: v.ExecutionUserID, InvocationGrantID: v.InvocationGrantID, InvocationGrantRevision: v.InvocationGrantRevision, CancelRequested: v.CancelRequested, ID: v.ID, OwnerUserID: v.OwnerUserID, OrganizationID: v.OrganizationID, CallerWorkspaceID: v.CallerWorkspaceID, ParentSessionID: v.ParentSessionID, ParentCallID: v.ParentCallID, TargetWorkspaceID: v.TargetWorkspaceID, ChildSessionID: v.ChildSessionID, InitialTaskID: v.InitialTaskID, RequestKey: v.RequestKey, RequestHash: v.RequestHash, DeliveryPolicy: v.DeliveryPolicy, Phase: string(v.Phase), ResultRevision: v.ResultRevision, Version: v.Version, ResultJSON: v.ResultJSON, ErrorCode: v.ErrorCode, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}
func callDomain(v model.AgentCall) *d.Call {
	return &d.Call{ProjectRunID: v.ProjectRunID, ProjectMemberID: v.ProjectMemberID, ProjectRosterVersion: v.ProjectRosterVersion, InitiatorUserID: v.InitiatorUserID, RootCallerWorkspaceID: v.RootCallerWorkspaceID, ExecutionUserID: v.ExecutionUserID, InvocationGrantID: v.InvocationGrantID, InvocationGrantRevision: v.InvocationGrantRevision, CancelRequested: v.CancelRequested, ID: v.ID, OwnerUserID: v.OwnerUserID, OrganizationID: v.OrganizationID, CallerWorkspaceID: v.CallerWorkspaceID, ParentSessionID: v.ParentSessionID, ParentCallID: v.ParentCallID, TargetWorkspaceID: v.TargetWorkspaceID, ChildSessionID: v.ChildSessionID, InitialTaskID: v.InitialTaskID, RequestKey: v.RequestKey, RequestHash: v.RequestHash, DeliveryPolicy: v.DeliveryPolicy, Phase: d.Phase(v.Phase), ResultRevision: v.ResultRevision, Version: v.Version, ResultJSON: v.ResultJSON, ErrorCode: v.ErrorCode, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}

// LockAdmission serializes invocation creation with settling in the caller's
// local transaction. It never opens a transaction or holds a lock across RPC.
func (r *Repository) LockAdmission(ctx context.Context, sessionID string) error {
	return dal.FromContext(ctx, r.db).Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", sessionID).Error
}

func (r *Repository) CountForParent(ctx context.Context, id string) (int64, error) {
	var count int64
	e := dal.FromContext(ctx, r.db).Model(&model.AgentCall{}).Where("parent_session_id=?", id).Count(&count).Error
	return count, e
}

func (r *Repository) ActiveForWorkspace(ctx context.Context, id string) ([]d.Call, error) {
	return r.list(ctx, 1000, "phase NOT IN ('completed','failed','cancelled') AND (caller_workspace_id=? OR target_workspace_id=? OR root_caller_workspace_id=?)", id, id, id)
}
func (r *Repository) FenceWorkspace(ctx context.Context, id string) error {
	return dal.FromContext(ctx, r.db).Exec("INSERT INTO media_agent_gateway.workspace_call_fences(workspace_id) VALUES(?) ON CONFLICT DO NOTHING", id).Error
}
func (r *Repository) WorkspaceFenced(ctx context.Context, id string) (bool, error) {
	var count int64
	e := dal.FromContext(ctx, r.db).Table("media_agent_gateway.workspace_call_fences").Where("workspace_id=?", id).Count(&count).Error
	return count > 0, e
}

// DeliveryCall resolves trusted continuation provenance, never presentation text.
func (r *Repository) DeliveryCall(ctx context.Context, delivery, parent, task string) (*d.Call, error) {
	var row model.AgentCall
	e := dal.FromContext(ctx, r.db).Table("media_agent_gateway.agent_calls c").Select("c.*").Joins("JOIN media_agent_gateway.agent_call_deliveries d ON d.call_id=c.id").Where("d.id=? AND d.parent_session_id=? AND d.parent_task_id=?", delivery, parent, task).Take(&row).Error
	if e != nil {
		return nil, mapped(e)
	}
	return callDomain(row), nil
}
func (r *Repository) CallsForRun(ctx context.Context, run, after string, limit int) ([]d.Call, error) {
	var rows []model.AgentCall
	e := dal.FromContext(ctx, r.db).Where("project_run_id=? AND id>?", run, after).Order("id").Limit(bounded(limit)).Find(&rows).Error
	if e != nil {
		return nil, e
	}
	out := make([]d.Call, 0, len(rows))
	for _, v := range rows {
		out = append(out, *callDomain(v))
	}
	return out, nil
}
