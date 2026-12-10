package teamwork

import (
	"context"
	"errors"
	"strings"
	"time"
)

var ErrProjectDenied = errors.New("teamwork project access denied")
var ErrProjectInvalid = errors.New("invalid teamwork project")

type Project struct {
	ID, OrganizationID, TeamID, OwnerUserID, CoordinatorWorkspaceID, Name, Description, State string
	Version                                                                                   int64
	CreatedAt, UpdatedAt                                                                      time.Time
}
type ProjectMember struct {
	ID, ProjectID, WorkspaceID, State string
	CreatedAt, UpdatedAt              time.Time
}

func (p Project) Validate() error {
	if p.ID == "" || p.OrganizationID == "" || p.TeamID == "" || p.OwnerUserID == "" || p.CoordinatorWorkspaceID == "" || strings.TrimSpace(p.Name) == "" || len(p.Name) > 200 || len(p.Description) > 16000 || p.Version < 1 {
		return ErrProjectInvalid
	}
	if p.State != "active" && p.State != "deleted" {
		return ErrProjectInvalid
	}
	return nil
}
func (m ProjectMember) Validate() error {
	if m.ID == "" || m.ProjectID == "" || m.WorkspaceID == "" {
		return ErrProjectInvalid
	}
	switch m.State {
	case "pending_consent", "active", "removed":
		return nil
	}
	return ErrProjectInvalid
}

type ProjectRepository interface {
	GetProject(context.Context, string, bool) (*Project, error)
	ListProjects(context.Context, string) ([]Project, error)
	ProjectsForWorkspace(context.Context, string) ([]Project, error)
	CreateProject(context.Context, *Project, *ProjectMember) error
	SaveProject(context.Context, *Project, int64) error
	ProjectMembers(context.Context, string) ([]ProjectMember, error)
	SaveProjectMember(context.Context, *ProjectMember) error
}
