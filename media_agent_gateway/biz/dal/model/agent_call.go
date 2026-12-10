package model

import "time"

type AgentCall struct {
	ProjectRunID, ProjectMemberID                                                             string
	ProjectRosterVersion                                                                      int64
	InitiatorUserID, RootCallerWorkspaceID, ExecutionUserID, InvocationGrantID                string
	InvocationGrantRevision                                                                   int64
	CancelRequested                                                                           bool
	ID, OwnerUserID, OrganizationID, CallerWorkspaceID, ParentSessionID, ParentCallID         string
	TargetWorkspaceID, ChildSessionID, InitialTaskID, RequestKey, RequestHash, DeliveryPolicy string
	Phase                                                                                     string
	ResultRevision, Version                                                                   int64
	ResultJSON                                                                                string `gorm:"column:result_json;type:jsonb"`
	ErrorCode                                                                                 string
	CreatedAt, UpdatedAt                                                                      time.Time
}

func (AgentCall) TableName() string { return "media_agent_gateway.agent_calls" }

type AgentCallExecution struct {
	CallID                         string `gorm:"primaryKey"`
	Sequence                       int64  `gorm:"primaryKey"`
	TaskID, Role, CauseKey, TurnID string
	CreatedAt                      time.Time
}

func (AgentCallExecution) TableName() string { return "media_agent_gateway.agent_call_executions" }

type AgentCallResult struct {
	CallID                  string `gorm:"primaryKey"`
	Revision                int64  `gorm:"primaryKey"`
	Kind, TurnID, RequestID string
	ContentJSON             string `gorm:"column:content_json;type:jsonb"`
	CreatedAt               time.Time
}

func (AgentCallResult) TableName() string { return "media_agent_gateway.agent_call_results" }

type AgentCallDelivery struct {
	ID, CallID, ParentSessionID, ParentTaskID, Kind, Status string
	ResultRevision, Version                                 int64
	ReceiptJSON                                             string `gorm:"column:receipt_json;type:jsonb"`
	ErrorCode                                               string
	CreatedAt, UpdatedAt                                    time.Time
}

func (AgentCallDelivery) TableName() string { return "media_agent_gateway.agent_call_deliveries" }

type AgentCallForegroundClaim struct {
	CallID                         string `gorm:"primaryKey"`
	ParentTurnID, ReceiptID, State string
	ResultRevision, Version        int64
}

func (AgentCallForegroundClaim) TableName() string {
	return "media_agent_gateway.agent_call_foreground_claims"
}
