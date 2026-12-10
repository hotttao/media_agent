package teamwork_runtime

import (
	"errors"
	"testing"
	"time"
)

func TestProjectAdmissionCannotTransferOrRevive(t *testing.T) {
	now := time.Now().UTC()
	first := ProjectEvent{ID: "event1", ProjectID: "p", OrganizationID: "org", CoordinatorWorkspaceID: "coord", Version: 1, State: "active"}
	admission, advanced, e := (ProjectAdmission{}).Advance(first, now)
	if e != nil || !advanced {
		t.Fatal(admission, advanced, e)
	}
	transfer := first
	transfer.ID = "foreign"
	transfer.Version = 2
	transfer.CoordinatorWorkspaceID = "foreign"
	if _, _, e = admission.Advance(transfer, now); !errors.Is(e, ErrProjectConflict) {
		t.Fatal("higher event transferred project", e)
	}
	deleted := first
	deleted.ID = "event3"
	deleted.Version = 3
	deleted.State = "deleted"
	admission, _, e = admission.Advance(deleted, now)
	if e != nil {
		t.Fatal(e)
	}
	if next, changed, e := admission.Advance(first, now); e != nil || changed || next.State != "deleted" {
		t.Fatal("old event revived project", next, changed, e)
	}
	revive := first
	revive.Version = 4
	if _, _, e = admission.Advance(revive, now); !errors.Is(e, ErrProjectForbidden) {
		t.Fatal("terminal identity revived", e)
	}
	equivocation := deleted
	equivocation.State = "active"
	if _, _, e = admission.Advance(equivocation, now); !errors.Is(e, ErrProjectConflict) {
		t.Fatal("same version changed its fact", e)
	}
}
func TestMemberSessionLinkNeedsTrustedCallProvenance(t *testing.T) {
	link := ProjectSessionLink{RunID: "run", MemberID: "member", WorkspaceID: "target", SessionID: "child", Role: "member"}
	if e := link.Validate(); !errors.Is(e, ErrProjectInvalid) {
		t.Fatal("unproven member session accepted", e)
	}
	link.CallID = "call"
	link.ParentSessionID = "parent"
	if e := link.Validate(); e != nil {
		t.Fatal(e)
	}
	link.Role = "coordinator"
	if e := link.Validate(); !errors.Is(e, ErrProjectInvalid) {
		t.Fatal("member provenance reused as coordinator", e)
	}
}
