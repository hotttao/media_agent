package model

import "time"

type TeamworkProject struct {
	SharedEnabled                                                                             bool
	SharedBindingID, ResourceState, ResourceErrorCode                                         string
	ResourceVersion                                                                           int64
	RequestKey, RequestHash                                                                   string
	ID, OrganizationID, TeamID, OwnerUserID, CoordinatorWorkspaceID, Name, Description, State string
	Version                                                                                   int64
	CreatedAt, UpdatedAt                                                                      time.Time
}

func (TeamworkProject) TableName() string { return "teamwork_projects" }

type TeamworkProjectMember struct {
	MountConsent                      bool
	MountID                           string
	ID, ProjectID, WorkspaceID, State string
	CreatedAt, UpdatedAt              time.Time
}

func (TeamworkProjectMember) TableName() string { return "teamwork_project_roster" }

type TeamworkProjectOutbox struct {
	ID                                                       string `gorm:"primaryKey"`
	ProjectID, OrganizationID, CoordinatorWorkspaceID, State string
	ProjectVersion                                           int64
	Attempts                                                 int
	AvailableAt, CreatedAt                                   time.Time
	DeliveredAt                                              *time.Time
	LastError                                                string
}

func (TeamworkProjectOutbox) TableName() string { return "teamwork_project_outbox" }
