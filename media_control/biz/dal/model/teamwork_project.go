package model

import "time"

type TeamworkProject struct {
	ID, OrganizationID, TeamID, OwnerUserID, CoordinatorWorkspaceID, Name, Description, State string
	Version                                                                                   int64
	CreatedAt, UpdatedAt                                                                      time.Time
}

func (TeamworkProject) TableName() string { return "teamwork_projects" }

type TeamworkProjectMember struct {
	ID, ProjectID, WorkspaceID, State string
	CreatedAt, UpdatedAt              time.Time
}

func (TeamworkProjectMember) TableName() string { return "teamwork_project_roster" }
