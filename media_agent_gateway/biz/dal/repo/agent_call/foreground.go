package agent_call

import (
	"context"
	"media_agent/media_agent_gateway/biz/dal"
	"media_agent/media_agent_gateway/biz/dal/model"
	d "media_agent/media_agent_gateway/biz/domain/agent_call"
)

var _ d.ForegroundRepository = (*Repository)(nil)

func (r *Repository) CreateForeground(ctx context.Context, v *d.ForegroundClaim) error {
	return mapped(dal.FromContext(ctx, r.db).Create(&model.AgentCallForegroundClaim{CallID: v.CallID, ParentTurnID: v.ParentTurnID, ReceiptID: v.ReceiptID, State: v.State, ResultRevision: v.ResultRevision, Version: v.Version}).Error)
}
func (r *Repository) Foreground(ctx context.Context, id string) (*d.ForegroundClaim, error) {
	var v model.AgentCallForegroundClaim
	if e := dal.FromContext(ctx, r.db).Where("call_id=?", id).First(&v).Error; e != nil {
		return nil, mapped(e)
	}
	return &d.ForegroundClaim{CallID: v.CallID, ParentTurnID: v.ParentTurnID, ReceiptID: v.ReceiptID, State: v.State, ResultRevision: v.ResultRevision, Version: v.Version}, nil
}
func (r *Repository) SaveForeground(ctx context.Context, v *d.ForegroundClaim, expected int64) error {
	res := dal.FromContext(ctx, r.db).Model(&model.AgentCallForegroundClaim{}).Where("call_id=? AND version=?", v.CallID, expected).Updates(map[string]any{"state": v.State, "result_revision": v.ResultRevision, "version": expected + 1})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return d.ErrConflict
	}
	v.Version = expected + 1
	return nil
}
