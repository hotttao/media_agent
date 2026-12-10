package model

import "time"

type AfsSharedDirectory struct {
	ManagedProjectID                                                           string
	BindingID                                                                  string `gorm:"primaryKey"`
	OwnerWorkspaceID, OrganizationID, EnvironmentID, Name                      string
	ProviderDirectoryID, Permission, OperationID, State, ErrorCode, KeyVersion string
	CredentialCiphertext                                                       []byte
	Version                                                                    int64
	CreatedAt, UpdatedAt                                                       time.Time
}

func (AfsSharedDirectory) TableName() string { return "afs_shared_directories" }

type AfsDirectoryGrant struct {
	ID, BindingID, SubjectType, SubjectID, Access, Status string
	Revision                                              int64
	CreatedAt, UpdatedAt                                  time.Time
}

func (AfsDirectoryGrant) TableName() string { return "afs_directory_grants" }

type AfsWorkspaceMount struct {
	AliasEpoch                                               int64
	ID, BindingID, WorkspaceID, Name, GrantID, Access, State string
	Revision                                                 int64
	CreatedAt, UpdatedAt                                     time.Time
}

func (AfsWorkspaceMount) TableName() string { return "afs_workspace_mounts" }

type AfsMountObservation struct {
	AliasEpoch                int64
	MountID                   string `gorm:"primaryKey"`
	InstanceID                string `gorm:"primaryKey"`
	IncarnationID             string `gorm:"primaryKey"`
	DesiredRevision, Sequence int64
	State, ErrorCode          string
	ObservedAt                time.Time
}

func (AfsMountObservation) TableName() string { return "afs_mount_observations" }
