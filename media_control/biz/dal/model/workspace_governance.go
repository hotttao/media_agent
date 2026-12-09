package model

import "time"

type WorkspaceInvocationGrant struct {
	ID, WorkspaceID, SubjectType, SubjectID, State string
	Revision                                       int64
	CreatedAt, UpdatedAt                           time.Time
}

func (WorkspaceInvocationGrant) TableName() string { return "workspace_invocation_grants" }
