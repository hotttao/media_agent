package teamwork_runtime

import (
	"context"
	"errors"
	"strings"
	"time"
)

var (
	ErrProjectNotFound  = errors.New("teamwork project runtime not found")
	ErrProjectConflict  = errors.New("teamwork project runtime conflict")
	ErrProjectForbidden = errors.New("teamwork project runtime forbidden")
	ErrProjectInvalid   = errors.New("invalid teamwork project runtime command")
	ErrProjectNotReady  = errors.New("teamwork project resources are not ready")
)

type ProjectEvent struct {
	ID, ProjectID, OrganizationID, CoordinatorWorkspaceID, State string
	Version                                                      int64
}

func (e ProjectEvent) Validate() error {
	if e.ID == "" || e.ProjectID == "" || e.OrganizationID == "" || e.CoordinatorWorkspaceID == "" || e.Version < 1 {
		return ErrProjectInvalid
	}
	if e.State != "active" && e.State != "deleting" && e.State != "deleted" {
		return ErrProjectInvalid
	}
	return nil
}

type ProjectAdmission struct {
	ProjectID, OrganizationID, CoordinatorWorkspaceID, State string
	Version                                                  int64
	UpdatedAt                                                time.Time
}

func (a ProjectAdmission) Advance(e ProjectEvent, now time.Time) (ProjectAdmission, bool, error) {
	if err := e.Validate(); err != nil {
		return a, false, err
	}
	if a.ProjectID != "" && (a.ProjectID != e.ProjectID || a.OrganizationID != e.OrganizationID || a.CoordinatorWorkspaceID != e.CoordinatorWorkspaceID) {
		return a, false, ErrProjectConflict
	}
	if e.Version <= a.Version {
		if e.Version == a.Version && a.State != e.State {
			return a, false, ErrProjectConflict
		}
		return a, false, nil
	}
	if a.ProjectID != "" && a.State != "active" && e.State == "active" {
		return a, false, ErrProjectForbidden
	}
	return ProjectAdmission{ProjectID: e.ProjectID, OrganizationID: e.OrganizationID, CoordinatorWorkspaceID: e.CoordinatorWorkspaceID, State: e.State, Version: e.Version, UpdatedAt: now}, true, nil
}

type ProjectRun struct {
	ID, ProjectID, OwnerUserID, OrganizationID, CoordinatorWorkspaceID, CoordinatorSessionID string
	RequestKey, RequestHash, State                                                           string
	RosterVersion, Version                                                                   int64
	CreatedAt, UpdatedAt                                                                     time.Time
}
type ProjectSessionLink struct {
	RunID, MemberID, WorkspaceID, SessionID, Role, CallID, ParentSessionID string
	CreatedAt                                                              time.Time
}

func (l ProjectSessionLink) Validate() error {
	if l.RunID == "" || l.MemberID == "" || l.WorkspaceID == "" || l.SessionID == "" {
		return ErrProjectInvalid
	}
	switch l.Role {
	case "coordinator":
		if l.CallID != "" || l.ParentSessionID != "" {
			return ErrProjectInvalid
		}
	case "member":
		if l.CallID == "" || l.ParentSessionID == "" {
			return ErrProjectInvalid
		}
	default:
		return ErrProjectInvalid
	}
	return nil
}

type ProjectInput struct {
	RosterVersion                        int64
	RunID, RequestKey, InputHash, TaskID string
	CreatedAt                            time.Time
}

func ValidateRunKey(project, key string) error {
	if strings.TrimSpace(project) == "" || strings.TrimSpace(key) == "" || len(key) > 200 {
		return ErrProjectInvalid
	}
	return nil
}

type ProjectRepository interface {
	LockProject(context.Context, string) error
	ApplyProjectEvent(context.Context, ProjectEvent, time.Time) (bool, error)
	ProjectAdmission(context.Context, string) (*ProjectAdmission, error)
	FindRunByKey(context.Context, string, string) (*ProjectRun, error)
	CreateRun(context.Context, *ProjectRun, *ProjectSessionLink) error
	GetRun(context.Context, string, bool) (*ProjectRun, error)
	RunsForProject(context.Context, string, string, string, int) ([]ProjectRun, error)
	SaveRun(context.Context, *ProjectRun, int64) error
	LinkSession(context.Context, *ProjectSessionLink) error
	SessionLink(context.Context, string) (*ProjectSessionLink, error)
	Links(context.Context, string) ([]ProjectSessionLink, error)
	FindInput(context.Context, string, string) (*ProjectInput, error)
	AddInput(context.Context, *ProjectInput) error
	Inputs(context.Context, string) ([]ProjectInput, error)
}
