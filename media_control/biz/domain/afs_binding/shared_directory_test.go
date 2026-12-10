package afs_binding

import (
	"errors"
	"testing"
)

func TestMountNamesCannotEscapeOrShadowRoots(t *testing.T) {
	for _, name := range []string{"../escape", "a/b", "a\\b", ".", "..", "/workspace", "%2e%2e", string([]byte{'a', 0, 'b'})} {
		if _, e := ValidateMountName(name); !errors.Is(e, ErrInvalid) {
			t.Fatalf("accepted unsafe alias %q", name)
		}
	}
	if name, e := ValidateMountName("requirements-1"); e != nil || name != "requirements-1" {
		t.Fatal(name, e)
	}
}
func TestReadOnlyCeilingCannotGrantWrite(t *testing.T) {
	if Allows(ReadOnly, ReadWrite) || Allows("unknown", ReadOnly) {
		t.Fatal("permission escalation")
	}
	if !Allows(ReadWrite, ReadOnly) || !Allows(ReadOnly, ReadOnly) {
		t.Fatal("valid permission denied")
	}
}
func TestObservationCannotReviveRevokedOrDifferentInstance(t *testing.T) {
	mount := WorkspaceMount{AliasEpoch: 2, ID: "mount", Revision: 2, State: "active"}
	obs := MountObservation{AliasEpoch: 2, MountID: "mount", DesiredRevision: 2, InstanceID: "replica", IncarnationID: "current", Sequence: 1, State: "mounted"}
	if e := obs.Validate(mount, "replica", "current"); e != nil {
		t.Fatal(e)
	}
	if e := obs.Validate(mount, "replica", "old"); !errors.Is(e, ErrConflict) {
		t.Fatal("stale generation accepted", e)
	}
	obs.AliasEpoch = 1
	if e := obs.Validate(mount, "replica", "current"); !errors.Is(e, ErrConflict) {
		t.Fatal("old alias epoch accepted", e)
	}
	obs.AliasEpoch = 2
	mount.Revision = 3
	if e := obs.Validate(mount, "replica", "current"); !errors.Is(e, ErrConflict) {
		t.Fatal("old desired version accepted", e)
	}
	mount.Revision = 2
	mount.State = "revoked"
	if e := obs.Validate(mount, "replica", "current"); !errors.Is(e, ErrConflict) {
		t.Fatal("revocation undone by observation", e)
	}
}
