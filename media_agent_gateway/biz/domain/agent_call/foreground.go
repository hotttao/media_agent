package agent_call

import "context"

// ForegroundClaim reserves one exact inline result for the originating Turn.
// Waiting/offered claims never expire on a clock: only a durable Runtime fact
// or a response containing no result closes the reservation.
type ForegroundClaim struct {
	CallID, ParentTurnID, ReceiptID, State string
	ResultRevision, Version                int64
}
type ForegroundRepository interface {
	CreateForeground(context.Context, *ForegroundClaim) error
	Foreground(context.Context, string) (*ForegroundClaim, error)
	SaveForeground(context.Context, *ForegroundClaim, int64) error
}
