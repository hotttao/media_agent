package contract

type TeamworkMember struct {
	ID           string `json:"id"`
	WorkspaceID  string `json:"workspace_id"`
	State        string `json:"state"`
	MountID      string `json:"mount_id"`
	MountConsent bool   `json:"mount_consent"`
}
type TeamworkProject struct {
	ID                     string           `json:"id"`
	OrganizationID         string           `json:"organization_id"`
	OwnerUserID            string           `json:"owner_user_id"`
	CoordinatorWorkspaceID string           `json:"coordinator_workspace_id"`
	Name                   string           `json:"name"`
	Description            string           `json:"description"`
	State                  string           `json:"state"`
	SharedBindingID        string           `json:"shared_binding_id"`
	ResourceState          string           `json:"resource_state"`
	ResourceErrorCode      string           `json:"resource_error_code"`
	Version                int64            `json:"version"`
	ResourceVersion        int64            `json:"resource_version"`
	SharedEnabled          bool             `json:"shared_enabled"`
	Members                []TeamworkMember `json:"members"`
}
type TeamworkCandidate struct {
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	OwnerUserID string `json:"owner_user_id"`
	State       string `json:"state"`
	Own         bool   `json:"own"`
	CanInvoke   bool   `json:"can_invoke"`
}
type TeamworkRun struct {
	ID                     string `json:"id"`
	ProjectID              string `json:"project_id"`
	CoordinatorWorkspaceID string `json:"coordinator_workspace_id"`
	CoordinatorSessionID   string `json:"coordinator_session_id"`
	State                  string `json:"state"`
	CreatedAt              string `json:"created_at"`
	RosterVersion          int64  `json:"roster_version"`
	Version                int64  `json:"version"`
}
type TeamworkSessionLink struct {
	RunID           string `json:"run_id"`
	MemberID        string `json:"member_id"`
	WorkspaceID     string `json:"workspace_id"`
	SessionID       string `json:"session_id"`
	Role            string `json:"role"`
	CallID          string `json:"call_id"`
	ParentSessionID string `json:"parent_session_id"`
	CreatedAt       string `json:"created_at"`
}
type TeamworkTimelineCall struct {
	CallID         string `json:"call_id"`
	MemberID       string `json:"member_id"`
	WorkspaceID    string `json:"workspace_id"`
	SessionID      string `json:"session_id"`
	Status         string `json:"status"`
	ResultJSON     string `json:"result_json"`
	ErrorCode      string `json:"error_code"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	ResultRevision int64  `json:"result_revision"`
}
type TeamworkTask struct {
	ID        string `json:"id"`
	TaskID    string `json:"task_id"`
	SessionID string `json:"session_id"`
	Status    string `json:"status"`
	TurnID    string `json:"turn_id"`
	ErrorCode string `json:"error_code"`
}
type TeamworkCreateInput struct {
	CoordinatorWorkspaceID string `json:"coordinator_workspace_id"`
	Name                   string `json:"name"`
	Description            string `json:"description"`
	RequestKey             string `json:"request_key"`
	SharedDirectory        bool   `json:"shared_directory"`
}
type TeamworkUpdateInput struct {
	ProjectID       string `json:"project_id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	ExpectedVersion int64  `json:"expected_version"`
}
type TeamworkMemberInput struct {
	ProjectID       string `json:"project_id"`
	WorkspaceID     string `json:"workspace_id"`
	MountConsent    string `json:"mount_consent"`
	ExpectedVersion int64  `json:"expected_version"`
	Confirm         bool   `json:"confirm"`
	Remove          bool   `json:"remove"`
}
type TeamworkVersionInput struct {
	ProjectID       string `json:"project_id"`
	ExpectedVersion int64  `json:"expected_version"`
}
type TeamworkPageInput struct {
	ProjectID string `json:"project_id"`
	After     string `json:"after"`
	Limit     int32  `json:"limit"`
}
type TeamworkRunCreateInput struct {
	ProjectID  string `json:"project_id"`
	RequestKey string `json:"request_key"`
	SessionID  string `json:"session_id"`
	Title      string `json:"title"`
}
type TeamworkRunCloseInput struct {
	RunID           string `json:"run_id"`
	ExpectedVersion int64  `json:"expected_version"`
}
type TeamworkChatInput struct {
	RunID      string `json:"run_id"`
	RequestKey string `json:"request_key"`
	Message    string `json:"message"`
}
type TeamworkTimelineInput struct {
	RunID string `json:"run_id"`
	After string `json:"after"`
	Limit int32  `json:"limit"`
}
type TeamworkProjects struct {
	Projects []TeamworkProject `json:"projects"`
}
type TeamworkCandidates struct {
	Candidates []TeamworkCandidate `json:"candidates"`
	NextCursor string              `json:"next_cursor"`
}
type TeamworkRuns struct {
	Runs       []TeamworkRun `json:"runs"`
	NextCursor string        `json:"next_cursor"`
}
type TeamworkRunDetail struct {
	Run      TeamworkRun           `json:"run"`
	Sessions []TeamworkSessionLink `json:"sessions"`
}
type TeamworkSessions struct {
	Sessions   []TeamworkSessionLink `json:"sessions"`
	NextCursor string                `json:"next_cursor"`
}
type TeamworkTimeline struct {
	Calls      []TeamworkTimelineCall `json:"calls"`
	NextCursor string                 `json:"next_cursor"`
}
