package model

import "time"

type TeamworkProjectAdmission struct {
	ProjectID                                     string `gorm:"primaryKey"`
	OrganizationID, CoordinatorWorkspaceID, State string
	Version                                       int64
	UpdatedAt                                     time.Time
}

func (TeamworkProjectAdmission) TableName() string {
	return "media_agent_gateway.teamwork_project_admissions"
}

type TeamworkProjectInbox struct {
	EventID                                                  string `gorm:"primaryKey"`
	ProjectID, OrganizationID, CoordinatorWorkspaceID, State string
	ProjectVersion                                           int64
	ProcessedAt                                              time.Time
}

func (TeamworkProjectInbox) TableName() string { return "media_agent_gateway.teamwork_project_inbox" }

type TeamworkProjectRun struct {
	ID                                                                                   string `gorm:"primaryKey"`
	ProjectID, OwnerUserID, OrganizationID, CoordinatorWorkspaceID, CoordinatorSessionID string
	RequestKey, RequestHash, State                                                       string
	RosterVersion, Version                                                               int64
	CreatedAt, UpdatedAt                                                                 time.Time
}

func (TeamworkProjectRun) TableName() string { return "media_agent_gateway.teamwork_project_runs" }

type TeamworkProjectSessionLink struct {
	SessionID                                                   string `gorm:"primaryKey"`
	RunID, MemberID, WorkspaceID, Role, CallID, ParentSessionID string
	CreatedAt                                                   time.Time
}

func (TeamworkProjectSessionLink) TableName() string {
	return "media_agent_gateway.teamwork_project_session_links"
}

type TeamworkProjectInput struct {
	RunID             string `gorm:"primaryKey"`
	RequestKey        string `gorm:"primaryKey"`
	InputHash, TaskID string
	RosterVersion     int64
	CreatedAt         time.Time
}

func (TeamworkProjectInput) TableName() string { return "media_agent_gateway.teamwork_project_inputs" }
