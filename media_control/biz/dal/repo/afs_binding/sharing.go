package afs_binding

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"media_agent/media_control/biz/dal"
	"media_agent/media_control/biz/dal/model"
	d "media_agent/media_control/biz/domain/afs_binding"
)

var _ d.SharingRepository = (*Repository)(nil)

func afsError(e error) error {
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return d.ErrNotFound
	}
	var pg *pgconn.PgError
	if errors.As(e, &pg) && pg.Code == "23505" {
		return d.ErrConflict
	}
	return e
}
func (r *Repository) GetDirectory(ctx context.Context, id string) (*d.SharedDirectory, error) {
	var row model.AfsSharedDirectory
	if e := dal.FromContext(ctx, r.db).Where("binding_id=?", id).First(&row).Error; e != nil {
		return nil, afsError(e)
	}
	return directoryDomain(row), nil
}
func (r *Repository) FindDirectory(ctx context.Context, ws, name string) (*d.SharedDirectory, error) {
	var row model.AfsSharedDirectory
	if e := dal.FromContext(ctx, r.db).Where("owner_workspace_id=? AND name=? AND state<>?", ws, name, "revoked").First(&row).Error; e != nil {
		return nil, afsError(e)
	}
	return directoryDomain(row), nil
}
func (r *Repository) CreateDirectory(ctx context.Context, v *d.SharedDirectory) error {
	return afsError(dal.FromContext(ctx, r.db).Create(directoryRow(v)).Error)
}
func (r *Repository) SaveDirectory(ctx context.Context, v *d.SharedDirectory, expected int64) error {
	res := dal.FromContext(ctx, r.db).Model(&model.AfsSharedDirectory{}).Where("binding_id=? AND version=?", v.BindingID, expected).Updates(map[string]any{"provider_directory_id": v.ProviderDirectoryID, "permission": v.Permission, "state": v.State, "error_code": v.ErrorCode, "key_version": v.KeyVersion, "credential_ciphertext": v.CredentialCiphertext, "version": expected + 1, "updated_at": v.UpdatedAt})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return d.ErrConflict
	}
	v.Version = expected + 1
	return nil
}
func (r *Repository) PendingDirectories(ctx context.Context, limit int) ([]d.SharedDirectory, error) {
	if limit < 1 || limit > 1000 {
		limit = 100
	}
	var rows []model.AfsSharedDirectory
	if e := dal.FromContext(ctx, r.db).Where("state <> ?", "revoked").Order("updated_at,binding_id").Limit(limit).Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.SharedDirectory, 0, len(rows))
	for _, v := range rows {
		out = append(out, *directoryDomain(v))
	}
	return out, nil
}
func (r *Repository) Grants(ctx context.Context, id string) ([]d.DirectoryGrant, error) {
	var rows []model.AfsDirectoryGrant
	if e := dal.FromContext(ctx, r.db).Where("binding_id=?", id).Order("id").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.DirectoryGrant, 0, len(rows))
	for _, v := range rows {
		out = append(out, d.DirectoryGrant{ID: v.ID, BindingID: v.BindingID, SubjectType: v.SubjectType, SubjectID: v.SubjectID, Access: d.Access(v.Access), Status: v.Status, Revision: v.Revision, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt})
	}
	return out, nil
}
func (r *Repository) PutGrant(ctx context.Context, v *d.DirectoryGrant, expected int64) error {
	row := &model.AfsDirectoryGrant{ID: v.ID, BindingID: v.BindingID, SubjectType: v.SubjectType, SubjectID: v.SubjectID, Access: string(v.Access), Status: v.Status, Revision: v.Revision, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
	if expected == 0 {
		return afsError(dal.FromContext(ctx, r.db).Create(row).Error)
	}
	res := dal.FromContext(ctx, r.db).Model(&model.AfsDirectoryGrant{}).Where("id=? AND binding_id=? AND revision=?", v.ID, v.BindingID, expected).Updates(map[string]any{"access": v.Access, "status": v.Status, "revision": expected + 1, "updated_at": v.UpdatedAt})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return d.ErrConflict
	}
	v.Revision = expected + 1
	return nil
}
func (r *Repository) mounts(ctx context.Context, where string, arg string) ([]d.WorkspaceMount, error) {
	var rows []model.AfsWorkspaceMount
	if e := dal.FromContext(ctx, r.db).Where(where, arg).Order("id").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.WorkspaceMount, 0, len(rows))
	for _, v := range rows {
		out = append(out, *mountDomain(v))
	}
	return out, nil
}
func (r *Repository) Mounts(ctx context.Context, id string) ([]d.WorkspaceMount, error) {
	return r.mounts(ctx, "binding_id=?", id)
}
func (r *Repository) WorkspaceMounts(ctx context.Context, id string) ([]d.WorkspaceMount, error) {
	return r.mounts(ctx, "workspace_id=?", id)
}
func (r *Repository) GetMount(ctx context.Context, id string) (*d.WorkspaceMount, error) {
	var row model.AfsWorkspaceMount
	if e := dal.FromContext(ctx, r.db).Where("id=?", id).First(&row).Error; e != nil {
		return nil, afsError(e)
	}
	return mountDomain(row), nil
}
func (r *Repository) PutMount(ctx context.Context, v *d.WorkspaceMount, expected int64) error {
	row := &model.AfsWorkspaceMount{AliasEpoch: v.AliasEpoch, ID: v.ID, BindingID: v.BindingID, WorkspaceID: v.WorkspaceID, Name: v.Name, GrantID: v.GrantID, Access: string(v.Access), State: v.State, Revision: v.Revision, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
	if expected == 0 {
		return afsError(dal.FromContext(ctx, r.db).Create(row).Error)
	}
	res := dal.FromContext(ctx, r.db).Model(&model.AfsWorkspaceMount{}).Where("id=? AND binding_id=? AND workspace_id=? AND revision=?", v.ID, v.BindingID, v.WorkspaceID, expected).Updates(map[string]any{"alias_epoch": v.AliasEpoch, "grant_id": v.GrantID, "access": v.Access, "state": v.State, "revision": expected + 1, "updated_at": v.UpdatedAt})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return d.ErrConflict
	}
	v.Revision = expected + 1
	return nil
}
func (r *Repository) SaveObservation(ctx context.Context, v *d.MountObservation) error {
	row := &model.AfsMountObservation{AliasEpoch: v.AliasEpoch, MountID: v.MountID, InstanceID: v.InstanceID, IncarnationID: v.IncarnationID, DesiredRevision: v.DesiredRevision, Sequence: v.Sequence, State: v.State, ErrorCode: v.ErrorCode, ObservedAt: v.ObservedAt}
	res := dal.FromContext(ctx, r.db).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "mount_id"}, {Name: "instance_id"}, {Name: "incarnation_id"}}, DoUpdates: clause.AssignmentColumns([]string{"alias_epoch", "desired_revision", "sequence", "state", "error_code", "observed_at"}), Where: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "EXCLUDED.desired_revision >= afs_mount_observations.desired_revision AND EXCLUDED.sequence > afs_mount_observations.sequence"}}}}).Create(row)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return d.ErrConflict
	}
	return nil
}
func (r *Repository) Observations(ctx context.Context, id string) ([]d.MountObservation, error) {
	var rows []model.AfsMountObservation
	if e := dal.FromContext(ctx, r.db).Where("mount_id=?", id).Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.MountObservation, 0, len(rows))
	for _, v := range rows {
		out = append(out, d.MountObservation{AliasEpoch: v.AliasEpoch, MountID: v.MountID, InstanceID: v.InstanceID, IncarnationID: v.IncarnationID, DesiredRevision: v.DesiredRevision, Sequence: v.Sequence, State: v.State, ErrorCode: v.ErrorCode, ObservedAt: v.ObservedAt})
	}
	return out, nil
}
func directoryRow(v *d.SharedDirectory) *model.AfsSharedDirectory {
	return &model.AfsSharedDirectory{ManagedProjectID: v.ManagedProjectID, BindingID: v.BindingID, OwnerWorkspaceID: v.OwnerWorkspaceID, OrganizationID: v.OrganizationID, EnvironmentID: v.EnvironmentID, Name: v.Name, ProviderDirectoryID: v.ProviderDirectoryID, Permission: v.Permission, OperationID: v.OperationID, State: v.State, ErrorCode: v.ErrorCode, KeyVersion: v.KeyVersion, CredentialCiphertext: v.CredentialCiphertext, Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}
func directoryDomain(v model.AfsSharedDirectory) *d.SharedDirectory {
	return &d.SharedDirectory{ManagedProjectID: v.ManagedProjectID, BindingID: v.BindingID, OwnerWorkspaceID: v.OwnerWorkspaceID, OrganizationID: v.OrganizationID, EnvironmentID: v.EnvironmentID, Name: v.Name, ProviderDirectoryID: v.ProviderDirectoryID, Permission: v.Permission, OperationID: v.OperationID, State: v.State, ErrorCode: v.ErrorCode, KeyVersion: v.KeyVersion, CredentialCiphertext: v.CredentialCiphertext, Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}
func mountDomain(v model.AfsWorkspaceMount) *d.WorkspaceMount {
	return &d.WorkspaceMount{AliasEpoch: v.AliasEpoch, ID: v.ID, BindingID: v.BindingID, WorkspaceID: v.WorkspaceID, Name: v.Name, GrantID: v.GrantID, Access: d.Access(v.Access), State: v.State, Revision: v.Revision, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}

func (r *Repository) LockDirectory(ctx context.Context, id string) error {
	var row model.AfsSharedDirectory
	return afsError(dal.FromContext(ctx, r.db).Select("binding_id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("binding_id=?", id).First(&row).Error)
}

func (r *Repository) CandidateDirectories(ctx context.Context, organization string, subjects []d.GrantSubject) ([]d.SharedDirectory, error) {
	if len(subjects) == 0 {
		return []d.SharedDirectory{}, nil
	}
	filter := dal.FromContext(ctx, r.db).Where("1=0")
	for _, s := range subjects {
		filter = filter.Or("g.subject_type=? AND g.subject_id=?", s.Type, s.ID)
	}
	var rows []model.AfsSharedDirectory
	e := dal.FromContext(ctx, r.db).Table("afs_shared_directories AS a").Select("DISTINCT a.*").Joins("JOIN afs_directory_grants AS g ON g.binding_id=a.binding_id").Where("a.organization_id=? AND a.state NOT IN ? AND g.status=?", organization, []string{"revoking", "revoked"}, "active").Where(filter).Order("a.binding_id").Find(&rows).Error
	if e != nil {
		return nil, e
	}
	out := make([]d.SharedDirectory, 0, len(rows))
	for _, v := range rows {
		out = append(out, *directoryDomain(v))
	}
	return out, nil
}

func (r *Repository) ReconcileDirectories(ctx context.Context, after string, limit int) ([]d.SharedDirectory, error) {
	if limit < 1 || limit > 1000 {
		limit = 100
	}
	var rows []model.AfsSharedDirectory
	if e := dal.FromContext(ctx, r.db).Where("binding_id > ? AND state <> ?", after, "revoked").Order("binding_id").Limit(limit).Find(&rows).Error; e != nil {
		return nil, e
	}
	out := make([]d.SharedDirectory, 0, len(rows))
	for _, v := range rows {
		out = append(out, *directoryDomain(v))
	}
	return out, nil
}

func (r *Repository) HasWorkspaceResources(ctx context.Context, id string) (bool, error) {
	var count int64
	e := dal.FromContext(ctx, r.db).Raw("SELECT (SELECT count(*) FROM afs_shared_directories WHERE owner_workspace_id=?) + (SELECT count(*) FROM afs_workspace_mounts WHERE workspace_id=?)", id, id).Scan(&count).Error
	return count > 0, e
}

func (r *Repository) LastDirectory(ctx context.Context, workspace, name string) (*d.SharedDirectory, error) {
	var row model.AfsSharedDirectory
	if e := dal.FromContext(ctx, r.db).Where("owner_workspace_id=? AND name=?", workspace, name).Order("created_at DESC,binding_id DESC").Take(&row).Error; e != nil {
		return nil, afsError(e)
	}
	return directoryDomain(row), nil
}
func (r *Repository) ClaimAlias(ctx context.Context, m *d.WorkspaceMount) (int64, error) {
	var epoch int64
	res := dal.FromContext(ctx, r.db).Raw("INSERT INTO afs_alias_slots(workspace_id,name,epoch,mount_id) VALUES(?,?,1,?) ON CONFLICT(workspace_id,name) DO UPDATE SET epoch=afs_alias_slots.epoch+1,mount_id=EXCLUDED.mount_id WHERE afs_alias_slots.mount_id='' RETURNING epoch", m.WorkspaceID, m.Name, m.ID).Scan(&epoch)
	if res.Error != nil {
		return 0, res.Error
	}
	if epoch < 1 {
		return 0, d.ErrConflict
	}
	return epoch, nil
}
func (r *Repository) BumpAlias(ctx context.Context, m *d.WorkspaceMount) (int64, error) {
	var epoch int64
	res := dal.FromContext(ctx, r.db).Raw("UPDATE afs_alias_slots SET epoch=epoch+1 WHERE workspace_id=? AND name=? AND mount_id=? AND epoch=? RETURNING epoch", m.WorkspaceID, m.Name, m.ID, m.AliasEpoch).Scan(&epoch)
	if res.Error != nil {
		return 0, res.Error
	}
	if epoch < 1 {
		return 0, d.ErrConflict
	}
	return epoch, nil
}
func (r *Repository) FreeAlias(ctx context.Context, m *d.WorkspaceMount) error {
	res := dal.FromContext(ctx, r.db).Exec("UPDATE afs_alias_slots SET mount_id='' WHERE workspace_id=? AND name=? AND mount_id=? AND epoch=?", m.WorkspaceID, m.Name, m.ID, m.AliasEpoch)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return d.ErrConflict
	}
	return nil
}
