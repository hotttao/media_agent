package agent_call

import (
	"errors"
	"testing"
	"time"
)

func TestInvocationIdentityAndValidation(t *testing.T) {
	r := Request{TargetWorkspaceID: " target ", Prompt: "analyze", RequestKey: "tool-1"}
	n, e := r.Validate()
	if e != nil {
		t.Fatal(e)
	}
	if n.TargetWorkspaceID != "target" || n.DeliveryPolicy != "automatic" {
		t.Fatal(n)
	}
	same, _ := (Request{TargetWorkspaceID: "target", Prompt: "analyze", RequestKey: "tool-1", DeliveryPolicy: "automatic"}).Validate()
	if n.Hash() != same.Hash() {
		t.Fatal("equivalent retries differ")
	}
	changed := same
	changed.Prompt = "delete"
	if changed.Hash() == n.Hash() {
		t.Fatal("changed command reused hash")
	}
	for _, bad := range []Request{{TargetWorkspaceID: "target", Prompt: "a"}, {TargetWorkspaceID: "target", Prompt: "a", RequestKey: "k", DeliveryPolicy: "consumed"}} {
		if _, e := bad.Validate(); !errors.Is(e, ErrInvalid) {
			t.Fatal(bad, e)
		}
	}
}
func TestNeedsInputDoesNotFinishAndLateResultCannotReopen(t *testing.T) {
	c := Call{ID: "call", Phase: Running, Version: 1}
	now := time.Now()
	r := Result{CallID: "call", Revision: 1, Kind: "needs_input", RequestID: "req", TurnID: "turn", ContentJSON: `{"question":"confirm"}`}
	if e := c.Publish(r, WaitingInput, now); e != nil {
		t.Fatal(e)
	}
	if Terminal(c.Phase) {
		t.Fatal("input request terminated call")
	}
	r.Revision = 2
	r.Kind = "final"
	r.RequestID = ""
	r.ContentJSON = `{"turn_id":"turn"}`
	if e := c.Publish(r, Completed, now); e != nil {
		t.Fatal(e)
	}
	r.Revision = 3
	if e := c.Publish(r, Failed, now); !errors.Is(e, ErrConflict) {
		t.Fatal("late worker rewrote final result", e)
	}
	if c.Phase != Completed || c.ResultRevision != 2 {
		t.Fatal(c)
	}
}
func TestDeliveryRequiresDurableReceiptAndRejectsChangedReceipt(t *testing.T) {
	d := Delivery{Status: "pending"}
	if e := d.Accepted(`{"turn_id":"t"}`, time.Now()); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	d.Status = "submitted"
	if e := d.Accepted(`{}`, time.Now()); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if e := d.Accepted(`{"turn_id":"t"}`, time.Now()); e != nil {
		t.Fatal(e)
	}
	if e := d.Accepted(`{"turn_id":"other"}`, time.Now()); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
}
