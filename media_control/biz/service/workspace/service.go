package workspace

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	domain "media_agent/media_control/biz/domain/workspace"
	"media_agent/media_control/biz/shared/secret"
)

type CreateCommand struct{ UserID, OrganizationID, TeamID, Name, AgentType, APIKey, ModelConnectionID, ModelProtocol, ModelName, ModelBaseURL string }
type UpdateCommand struct {
	WorkspaceID, UserID, Name, AgentType, APIKey string
	ModelConnectionID                            *string
	ModelProtocol, ModelName, ModelBaseURL       *string
}

var ErrForbidden = errors.New("workspace access denied")
var ErrInvalidAction = errors.New("invalid workspace action")

type ModelConnections interface {
	ValidateBinding(context.Context, string, string, string) error
}

type TxRunner interface {
	RunInTx(context.Context, func(context.Context) error) error
}

type Service struct {
	connections ModelConnections
	repo        domain.AccessRepository
	tx          TxRunner
	cipher      *secret.Cipher
	teams       domain.TeamAccess
}

func New(repo domain.AccessRepository, tx TxRunner, cipher *secret.Cipher, teams domain.TeamAccess) *Service {
	return &Service{repo: repo, tx: tx, cipher: cipher, teams: teams}
}

func (s *Service) WithModelConnections(c ModelConnections) *Service { s.connections = c; return s }
func (s *Service) validateModelConnection(ctx context.Context, id, owner, agent, key string) error {
	if id == "" {
		return nil
	}
	if key != "" || s.connections == nil {
		return fmt.Errorf("choose one model authentication source")
	}
	return s.connections.ValidateBinding(ctx, id, owner, agent)
}
func (s *Service) Create(ctx context.Context, cmd CreateCommand) (*domain.ConfiguredWorkspace, error) {
	value, err := s.PrepareCreate(ctx, cmd)
	if err != nil {
		return nil, err
	}
	err = s.tx.RunInTx(ctx, func(tx context.Context) error { return s.StorePrepared(tx, value) })
	if err != nil {
		return nil, err
	}
	return value, nil
}

// StorePrepared persists a prepared creation in the caller's transaction.
func (s *Service) StorePrepared(ctx context.Context, value *domain.ConfiguredWorkspace) error {
	return s.repo.Create(ctx, &value.Workspace, &value.AgentConfiguration)
}
func (s *Service) PrepareCreate(ctx context.Context, cmd CreateCommand) (*domain.ConfiguredWorkspace, error) {
	cmd.Name = strings.TrimSpace(cmd.Name)
	if cmd.UserID == "" || cmd.OrganizationID == "" || cmd.TeamID == "" || cmd.Name == "" {
		return nil, fmt.Errorf("user, organization_id, team_id and name are required")
	}
	decision, err := s.teams.Authorize(ctx, cmd.UserID, cmd.TeamID, "create_workspace")
	if err != nil {
		return nil, fmt.Errorf("authorize team: %w", err)
	}
	if !decision.Allowed || decision.OrganizationID != cmd.OrganizationID {
		return nil, ErrForbidden
	}
	agentType, err := domain.ParseAgentType(cmd.AgentType)
	if err != nil {
		return nil, err
	}
	if err := s.validateModelConnection(ctx, cmd.ModelConnectionID, cmd.UserID, string(agentType), strings.TrimSpace(cmd.APIKey)); err != nil {
		return nil, err
	}
	encrypted, err := s.cipher.Encrypt(strings.TrimSpace(cmd.APIKey))
	if err != nil {
		return nil, err
	}
	protocol, modelName, baseURL, err := domain.NormalizeModelSettings(string(agentType), cmd.ModelProtocol, cmd.ModelName, cmd.ModelBaseURL)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	workspaceID := uuid.NewString()
	w := &domain.Workspace{ID: workspaceID, OrganizationID: cmd.OrganizationID, TeamID: cmd.TeamID, CreatedBy: cmd.UserID, OwnerUserID: cmd.UserID, Name: cmd.Name, DesiredState: "running", Version: 1, CreatedAt: now, UpdatedAt: now}
	a := &domain.AgentConfiguration{ID: uuid.NewString(), WorkspaceID: workspaceID, AgentID: string(agentType), AgentType: string(agentType), EncryptedAPIKey: encrypted, ModelConnectionID: cmd.ModelConnectionID, ModelProtocol: protocol, ModelName: modelName, ModelBaseURL: baseURL, Version: 1, CreatedAt: now, UpdatedAt: now}
	return &domain.ConfiguredWorkspace{Workspace: *w, AgentConfiguration: *a}, nil
}

func (s *Service) List(ctx context.Context, userID string) ([]domain.ConfiguredWorkspace, error) {
	teamIDs, err := s.teams.ListTeams(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list authorized teams: %w", err)
	}
	return s.repo.ListByTeams(ctx, teamIDs)
}
func (s *Service) Get(ctx context.Context, id, userID string) (*domain.ConfiguredWorkspace, error) {
	value, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if value.TeamID == "" || value.DesiredState != "running" && value.DesiredState != "stopped" {
		return nil, domain.ErrNotFound
	}
	decision, err := s.teams.Authorize(ctx, userID, value.TeamID, "view")
	if err != nil {
		return nil, fmt.Errorf("authorize workspace view: %w", err)
	}
	if !decision.Allowed || decision.OrganizationID != value.OrganizationID {
		return nil, domain.ErrNotFound
	}
	return value, nil
}
func (s *Service) PrepareUpdate(ctx context.Context, cmd UpdateCommand) (*domain.ConfiguredWorkspace, error) {
	cmd.Name = strings.TrimSpace(cmd.Name)
	if cmd.WorkspaceID == "" || cmd.UserID == "" || cmd.Name == "" {
		return nil, fmt.Errorf("workspace, user and name are required")
	}
	agentType, err := domain.ParseAgentType(cmd.AgentType)
	if err != nil {
		return nil, err
	}
	value, err := s.repo.Get(ctx, cmd.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if value.TeamID == "" {
		return nil, domain.ErrNotFound
	}
	decision, err := s.teams.Authorize(ctx, cmd.UserID, value.TeamID, "manage")
	if err != nil {
		return nil, fmt.Errorf("authorize workspace manage: %w", err)
	}
	if !decision.Allowed || decision.OrganizationID != value.OrganizationID {
		return nil, ErrForbidden
	}
	secretValue := value.EncryptedAPIKey
	configurationChanged := value.AgentType != string(agentType)
	newAPIKey := strings.TrimSpace(cmd.APIKey)
	if newAPIKey != "" {
		oldAPIKey, decryptErr := s.cipher.Decrypt(value.EncryptedAPIKey)
		if decryptErr != nil {
			return nil, decryptErr
		}
		if oldAPIKey != newAPIKey {
			configurationChanged = true
			secretValue, err = s.cipher.Encrypt(newAPIKey)
			if err != nil {
				return nil, err
			}
		}
	}

	connectionID := value.ModelConnectionID
	if cmd.ModelConnectionID != nil {
		connectionID = strings.TrimSpace(*cmd.ModelConnectionID)
		if connectionID != "" {
			if newAPIKey != "" {
				return nil, fmt.Errorf("choose one model authentication source")
			}
			if connectionID != value.ModelConnectionID {
				if err := s.validateModelConnection(ctx, connectionID, cmd.UserID, string(agentType), newAPIKey); err != nil {
					return nil, err
				}
			}
			secretValue = nil
		}
	}
	if newAPIKey != "" {
		connectionID = ""
	}
	if connectionID != "" && string(agentType) != "codex" {
		return nil, fmt.Errorf("Codex connection requires Codex runtime")
	}
	configurationChanged = configurationChanged || connectionID != value.ModelConnectionID
	value.ModelConnectionID = connectionID
	protocol, modelName, baseURL := value.ModelProtocol, value.ModelName, value.ModelBaseURL
	if value.AgentType != string(agentType) {
		protocol, modelName, baseURL = "", "", ""
	}
	if cmd.ModelProtocol != nil {
		protocol = *cmd.ModelProtocol
	}
	if cmd.ModelName != nil {
		modelName = *cmd.ModelName
	}
	if cmd.ModelBaseURL != nil {
		baseURL = *cmd.ModelBaseURL
	}
	protocol, modelName, baseURL, err = domain.NormalizeModelSettings(string(agentType), protocol, modelName, baseURL)
	if err != nil {
		return nil, err
	}
	configurationChanged = configurationChanged || protocol != value.ModelProtocol || modelName != value.ModelName || baseURL != value.ModelBaseURL
	value.ModelProtocol, value.ModelName, value.ModelBaseURL = protocol, modelName, baseURL
	now := time.Now().UTC()
	if value.Name != cmd.Name {
		value.Workspace.Version++
	}
	value.Name = cmd.Name
	value.Workspace.UpdatedAt = now
	value.AgentID = string(agentType)
	value.AgentType = string(agentType)
	value.EncryptedAPIKey = secretValue
	if configurationChanged {
		value.AgentConfiguration.Version++
		value.AgentConfiguration.UpdatedAt = now
	}
	return value, nil
}
func (s *Service) StoreUpdate(ctx context.Context, v *domain.ConfiguredWorkspace) error {
	return s.repo.Update(ctx, &v.Workspace, &v.AgentConfiguration)
}
func (s *Service) Update(ctx context.Context, cmd UpdateCommand) (*domain.ConfiguredWorkspace, error) {
	v, e := s.PrepareUpdate(ctx, cmd)
	if e != nil {
		return nil, e
	}
	e = s.tx.RunInTx(ctx, func(ctx context.Context) error { return s.StoreUpdate(ctx, v) })
	return v, e
}

func (s *Service) RuntimeContext(ctx context.Context, id, userID string) (*domain.ConfiguredWorkspace, string, error) {
	value, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if value.TeamID == "" {
		return nil, "", domain.ErrNotFound
	}
	decision, err := s.teams.Authorize(ctx, userID, value.TeamID, "manage")
	if err != nil {
		return nil, "", fmt.Errorf("authorize runtime context: %w", err)
	}
	if !decision.Allowed || decision.OrganizationID != value.OrganizationID {
		return nil, "", ErrForbidden
	}
	apiKey, err := s.cipher.Decrypt(value.EncryptedAPIKey)
	return value, apiKey, err
}

func (s *Service) CheckAccess(ctx context.Context, workspaceID, userID, action string) (bool, error) {
	value, err := s.repo.Get(ctx, workspaceID)
	if err != nil {
		return false, err
	}
	if value.TeamID == "" || value.OrganizationID == "" || value.DesiredState != "running" && value.DesiredState != "stopped" {
		return false, nil
	}
	permission := action
	switch action {
	case "view", "manage", "use_materials", "use_workflow":
	default:
		return false, ErrInvalidAction
	}
	decision, err := s.teams.Authorize(ctx, userID, value.TeamID, permission)
	if err != nil {
		return false, fmt.Errorf("authorize workspace %s: %w", action, err)
	}
	return decision.Allowed && decision.OrganizationID == value.OrganizationID, nil
}

func (s *Service) RuntimeContextVersion(ctx context.Context, id, user string, version int64) (*domain.ConfiguredWorkspace, string, string, error) {
	value, key, err := s.RuntimeContext(ctx, id, user)
	if err != nil {
		return nil, "", "", err
	}
	reader, ok := s.repo.(interface {
		GetConfigurationVersion(context.Context, string, int64) (*domain.AgentConfiguration, string, error)
	})
	if !ok {
		return nil, "", "", fmt.Errorf("configuration history unavailable")
	}
	if version == 0 {
		version = value.AgentConfiguration.Version
		if selected, ok := s.repo.(interface {
			ConfirmedContextVersion(context.Context, string) (int64, error)
		}); ok {
			confirmed, err := selected.ConfirmedContextVersion(ctx, value.AgentConfiguration.ID)
			if err != nil {
				return nil, "", "", err
			}
			if confirmed > 0 {
				version = confirmed
			}
		}
	}
	previous, target, err := reader.GetConfigurationVersion(ctx, value.AgentConfiguration.ID, version)
	if err != nil {
		return nil, "", "", err
	}
	previous.WorkspaceID = id
	value.AgentConfiguration = *previous
	key, err = s.cipher.Decrypt(previous.EncryptedAPIKey)
	return value, key, target, err
}
