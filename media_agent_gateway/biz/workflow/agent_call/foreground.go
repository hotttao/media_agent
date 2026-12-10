package agent_call

import (
	"context"
	d "media_agent/media_agent_gateway/biz/domain/agent_call"
	"media_agent/media_agent_gateway/biz/shared/client"
)

// OfferForeground commits the reservation before the MCP response leaves the
// server. A transport success is never a consumption receipt.
func (w *Workflow) OfferForeground(ctx context.Context, c Caller, v *d.Call) (*d.ForegroundClaim, error) {
	if v.DeliveryPolicy != "foreground_with_receipt" {
		return nil, nil
	}
	if _, e := w.Get(ctx, c, v.ID); e != nil {
		return nil, e
	}
	store, ok := w.Calls.(d.ForegroundRepository)
	if !ok {
		return nil, d.ErrInvalid
	}
	var marker *d.ForegroundClaim
	e := w.Tx.RunInTx(ctx, func(tx context.Context) error {
		if e := w.Calls.LockAdmission(tx, v.ParentSessionID); e != nil {
			return e
		}
		claim, e := store.Foreground(tx, v.ID)
		if e != nil {
			return e
		}
		if claim.State == "closed" || claim.ParentTurnID != c.TurnID {
			return nil
		}
		if v.ResultRevision == 0 || (!d.Terminal(v.Phase) && v.Phase != d.WaitingInput) {
			if claim.State == "waiting" {
				claim.State = "closed"
				return store.SaveForeground(tx, claim, claim.Version)
			}
			return nil
		}
		if claim.State == "offered" && claim.ResultRevision != v.ResultRevision {
			return nil
		}
		deliveries, e := w.Calls.Deliveries(tx, v.ID)
		if e != nil {
			return e
		}
		available := false
		for _, delivery := range deliveries {
			if delivery.ResultRevision == v.ResultRevision && (delivery.Status == "pending" || delivery.Status == "consumed") {
				available = true
			}
		}
		if !available {
			return nil
		}
		if claim.State == "waiting" {
			claim.State = "offered"
			claim.ResultRevision = v.ResultRevision
			if e = store.SaveForeground(tx, claim, claim.Version); e != nil {
				return e
			}
		}
		marker = claim
		return nil
	})
	return marker, e
}

func receiptMatches(proof *client.ToolResultReceipt, claim *d.ForegroundClaim, parent string, revision int64) bool {
	return proof != nil && proof.ProtocolVersion == 1 && proof.Status == "recorded" && proof.ReceiptID == claim.ReceiptID && proof.CallID == claim.CallID && proof.ResultRevision == revision && claim.ResultRevision == revision && proof.ParentSessionID == parent && proof.ParentTurnID == claim.ParentTurnID && proof.EventID != "" && proof.Sequence > 0
}
