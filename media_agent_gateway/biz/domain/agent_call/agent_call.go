package agent_call

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var (
	ErrNotFound  = errors.New("agent call not found")
	ErrForbidden = errors.New("agent call forbidden")
	ErrConflict  = errors.New("agent call conflict")
	ErrInvalid   = errors.New("invalid agent call")
	ErrBudget    = errors.New("agent call budget exceeded")
)

type Phase string

const (
	Reserved           Phase = "reserved"
	Running            Phase = "running"
	WaitingInput       Phase = "waiting_input"
	WaitingDescendants Phase = "waiting_descendants"
	Settling           Phase = "settling"
	Completed          Phase = "completed"
	Failed             Phase = "failed"
	Cancelled          Phase = "cancelled"
)

func Terminal(p Phase) bool { return p == Completed || p == Failed || p == Cancelled }

type Request struct {
	TargetWorkspaceID, Prompt, RequestKey, ChildSessionID, DeliveryPolicy string
}

func (r Request) Validate() (Request, error) {
	r.TargetWorkspaceID = strings.TrimSpace(r.TargetWorkspaceID)
	r.RequestKey = strings.TrimSpace(r.RequestKey)
	r.ChildSessionID = strings.TrimSpace(r.ChildSessionID)
	if r.DeliveryPolicy == "" {
		r.DeliveryPolicy = "automatic"
	}
	if r.TargetWorkspaceID == "" || strings.TrimSpace(r.Prompt) == "" || r.RequestKey == "" || len(r.Prompt) > 256<<10 || len(r.RequestKey) > 200 {
		return r, ErrInvalid
	}
	if r.DeliveryPolicy != "automatic" && r.DeliveryPolicy != "poll" && r.DeliveryPolicy != "foreground_with_receipt" {
		return r, ErrInvalid
	}
	return r, nil
}
func (r Request) Hash() string {
	// A fixed field order gives retries an unambiguous payload identity. Waiting
	// in the foreground is a transport preference, not a different invocation.
	raw, _ := json.Marshal([]string{r.TargetWorkspaceID, r.Prompt, r.ChildSessionID, r.DeliveryPolicy})
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

type Call struct {
	ProjectRunID, ProjectMemberID                                                             string
	ProjectRosterVersion                                                                      int64
	InitiatorUserID, RootCallerWorkspaceID, ExecutionUserID, InvocationGrantID                string
	InvocationGrantRevision                                                                   int64
	CancelRequested                                                                           bool
	ID, OwnerUserID, OrganizationID, CallerWorkspaceID, ParentSessionID, ParentCallID         string
	TargetWorkspaceID, ChildSessionID, InitialTaskID, RequestKey, RequestHash, DeliveryPolicy string
	Phase                                                                                     Phase
	ResultRevision, Version                                                                   int64
	ResultJSON, ErrorCode                                                                     string
	CreatedAt, UpdatedAt                                                                      time.Time
}
type Execution struct {
	CallID, TaskID, Role, CauseKey, TurnID string
	Sequence                               int64
	CreatedAt                              time.Time
}
type Result struct {
	CallID                               string
	Revision                             int64
	Kind, TurnID, RequestID, ContentJSON string
	CreatedAt                            time.Time
}
type Delivery struct {
	ID, CallID, ParentSessionID, ParentTaskID, Kind, Status, ReceiptJSON, ErrorCode string
	ResultRevision, Version                                                         int64
	CreatedAt, UpdatedAt                                                            time.Time
}

// Repository operations never open their own transaction. Mutations use the
// caller's transaction, expected version and stable source keys.
type Repository interface {
	LockAdmission(context.Context, string) error
	CountForParent(context.Context, string) (int64, error)
	Create(context.Context, *Call) error
	Get(context.Context, string) (*Call, error)
	FindByKey(context.Context, string, string) (*Call, error)
	ActiveForChild(context.Context, string) (*Call, error)
	ForChild(context.Context, string, int) ([]Call, error)
	ListPending(context.Context, int) ([]Call, error)
	Save(context.Context, *Call, int64) error
	AddExecution(context.Context, *Execution) error
	Executions(context.Context, string) ([]Execution, error)
	AddResult(context.Context, *Result) error
	Results(context.Context, string) ([]Result, error)
	Children(context.Context, string) ([]Call, error)
	CreateDelivery(context.Context, *Delivery) error
	Deliveries(context.Context, string) ([]Delivery, error)
	PendingDeliveries(context.Context, int) ([]Delivery, error)
	SaveDelivery(context.Context, *Delivery, int64) error
}

// Publish records a new immutable notification. A needs-input notice does not
// finish an invocation, and neither old workers nor late messages reopen it.
func (c *Call) Publish(result Result, phase Phase, now time.Time) error {
	if Terminal(c.Phase) || result.CallID != c.ID || result.Revision != c.ResultRevision+1 {
		return ErrConflict
	}
	switch result.Kind {
	case "needs_input":
		if phase != WaitingInput || result.RequestID == "" || result.TurnID == "" {
			return ErrInvalid
		}
	case "final":
		if !Terminal(phase) {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	if !json.Valid([]byte(result.ContentJSON)) {
		return ErrInvalid
	}
	c.ResultRevision = result.Revision
	c.ResultJSON = result.ContentJSON
	c.Phase = phase
	c.UpdatedAt = now
	return nil
}
func (d *Delivery) Accepted(receiptJSON string, now time.Time) error {
	if d.Status == "delivered" {
		if d.ReceiptJSON != receiptJSON {
			return ErrConflict
		}
		return nil
	}
	if d.Status != "submitted" || !json.Valid([]byte(receiptJSON)) || receiptJSON == "{}" {
		return ErrConflict
	}
	d.Status = "delivered"
	d.ReceiptJSON = receiptJSON
	d.ErrorCode = ""
	d.UpdatedAt = now
	return nil
}

func (c Call) ExecutionOwner() string {
	if c.ExecutionUserID != "" {
		return c.ExecutionUserID
	}
	return c.OwnerUserID
}
