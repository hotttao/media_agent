package workspace

import (
	"context"
	"errors"
	"time"
)

var ErrInvocationDenied = errors.New("workspace invocation denied")

type InvocationGrant struct {
	ID, WorkspaceID, SubjectType, SubjectID, State string
	Revision                                       int64
	CreatedAt, UpdatedAt                           time.Time
}

func (g InvocationGrant) Validate() error {
	if g.ID == "" || g.WorkspaceID == "" || g.SubjectID == "" || g.Revision < 1 {
		return ErrInvocationDenied
	}
	if g.State != "active" && g.State != "revoked" {
		return ErrInvocationDenied
	}
	switch g.SubjectType {
	case "user", "workspace", "organization":
		return nil
	}
	return ErrInvocationDenied
}
func (g InvocationGrant) Matches(user, root, organization string) bool {
	if g.State != "active" {
		return false
	}
	switch g.SubjectType {
	case "user":
		return g.SubjectID == user
	case "workspace":
		return g.SubjectID == root
	case "organization":
		return g.SubjectID == organization
	}
	return false
}

type InvocationDecision struct {
	Allowed                                                     bool
	TargetWorkspaceID, ExecutionUserID, OrganizationID, GrantID string
	GrantRevision                                               int64
}
type GovernanceRepository interface {
	GetGoverned(context.Context, string) (*ConfiguredWorkspace, error)
	ListGoverned(context.Context, string, int) ([]ConfiguredWorkspace, error)
	SetLifecycle(context.Context, string, string, int64, string) error
	InvocationGrants(context.Context, string) ([]InvocationGrant, error)
	PutInvocationGrant(context.Context, *InvocationGrant, int64) error
}
