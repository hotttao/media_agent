package afs_binding

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

var (
	ErrForbidden           = errors.New("AFS resource forbidden")
	ErrConflict            = errors.New("AFS resource version conflict")
	ErrInvalid             = errors.New("invalid AFS command")
	ErrProviderUnavailable = errors.New("AFS provider temporarily unavailable")
	ErrUnknownOutcome      = errors.New("AFS provider outcome unknown; resolve before retrying")
)
var safeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

func ValidateMountName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !safeName.MatchString(name) {
		return "", ErrInvalid
	}
	return name, nil
}

type Access string

const (
	ReadOnly  Access = "read_only"
	ReadWrite Access = "read_write"
)

func ParseAccess(v string) (Access, error) {
	if v == "" {
		return ReadOnly, nil
	}
	a := Access(v)
	if a != ReadOnly && a != ReadWrite {
		return "", ErrInvalid
	}
	return a, nil
}
func Allows(ceiling, requested Access) bool {
	return ceiling == ReadWrite && (requested == ReadOnly || requested == ReadWrite) || ceiling == ReadOnly && requested == ReadOnly
}

// SharedDirectory is a native AFS Binding extension. Legacy bindings retain
// their IDs and do not acquire native credentials or sharing rights implicitly.
type SharedDirectory struct {
	ManagedProjectID                                                           string
	BindingID, OwnerWorkspaceID, OrganizationID, EnvironmentID, Name           string
	ProviderDirectoryID, Permission, OperationID, State, ErrorCode, KeyVersion string
	CredentialCiphertext                                                       []byte
	Version                                                                    int64
	CreatedAt, UpdatedAt                                                       time.Time
}
type DirectoryGrant struct {
	ID, BindingID, SubjectType, SubjectID, Status string
	Access                                        Access
	Revision                                      int64
	CreatedAt, UpdatedAt                          time.Time
}

func ValidateGrantSubject(kind, id string) error {
	if strings.TrimSpace(id) == "" {
		return ErrInvalid
	}
	switch kind {
	case "user", "team", "workspace", "project":
		return nil
	default:
		return ErrInvalid
	}
}

type WorkspaceMount struct {
	AliasEpoch                                       int64
	ID, BindingID, WorkspaceID, Name, GrantID, State string
	Access                                           Access
	Revision                                         int64
	CreatedAt, UpdatedAt                             time.Time
}
type MountObservation struct {
	AliasEpoch                                           int64
	MountID, InstanceID, IncarnationID, State, ErrorCode string
	DesiredRevision, Sequence                            int64
	ObservedAt                                           time.Time
}

func (o MountObservation) Validate(m WorkspaceMount, instance, incarnation string) error {
	if m.AliasEpoch < 1 || o.AliasEpoch < 1 || o.MountID != m.ID || o.AliasEpoch != m.AliasEpoch || o.DesiredRevision != m.Revision || o.InstanceID != instance || o.IncarnationID != incarnation || instance == "" || incarnation == "" || o.Sequence < 1 {
		return ErrConflict
	}
	switch o.State {
	case "mounted", "unmounted", "error", "unknown":
	default:
		return ErrInvalid
	}
	if m.State != "active" && o.State == "mounted" {
		return ErrConflict
	}
	return nil
}

// SharingRepository persists business facts and scoped runtime observations.
// Its methods join the caller transaction; no provider calls occur in DAL.
type SharingRepository interface {
	ClaimAlias(context.Context, *WorkspaceMount) (int64, error)
	BumpAlias(context.Context, *WorkspaceMount) (int64, error)
	FreeAlias(context.Context, *WorkspaceMount) error
	LastDirectory(context.Context, string, string) (*SharedDirectory, error)
	LockDirectory(context.Context, string) error
	CandidateDirectories(context.Context, string, []GrantSubject) ([]SharedDirectory, error)
	ReconcileDirectories(context.Context, string, int) ([]SharedDirectory, error)
	GetDirectory(context.Context, string) (*SharedDirectory, error)
	FindDirectory(context.Context, string, string) (*SharedDirectory, error)
	CreateDirectory(context.Context, *SharedDirectory) error
	SaveDirectory(context.Context, *SharedDirectory, int64) error
	PendingDirectories(context.Context, int) ([]SharedDirectory, error)
	Grants(context.Context, string) ([]DirectoryGrant, error)
	PutGrant(context.Context, *DirectoryGrant, int64) error
	Mounts(context.Context, string) ([]WorkspaceMount, error)
	WorkspaceMounts(context.Context, string) ([]WorkspaceMount, error)
	GetMount(context.Context, string) (*WorkspaceMount, error)
	PutMount(context.Context, *WorkspaceMount, int64) error
	SaveObservation(context.Context, *MountObservation) error
	Observations(context.Context, string) ([]MountObservation, error)
}

// ProviderDirectory is a transient result for an application-side port. The
// access key is encrypted before persistence and never part of a public model.
type ProviderDirectory struct {
	ID, AccessKey string
	Permission    Access
}

type GrantSubject struct{ Type, ID string }

type RuntimeInstance struct{ WorkspaceID, AgentConfigID, ReplicaID, IncarnationID, Admission string }
