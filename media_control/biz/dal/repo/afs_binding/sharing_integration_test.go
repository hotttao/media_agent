package afs_binding_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"media_agent/hertz_gen/config"
	"media_agent/media_control/biz/dal"
	repo "media_agent/media_control/biz/dal/repo/afs_binding"
	d "media_agent/media_control/biz/domain/afs_binding"
)

func TestPostgresSharingVersionAndObservationFences(t *testing.T) {
	dsn := os.Getenv("MEDIA_CONTROL_AFS_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	cfg := &config.DatabaseConfig{Enabled: true, Driver: "postgres", Dsn: dsn, MigrateOnStart: true}
	if e := dal.Migrate("../../../../migrations", cfg); e != nil {
		t.Fatal(e)
	}
	db, e := dal.NewDB(cfg)
	if e != nil {
		t.Fatal(e)
	}
	sql, _ := db.DB()
	defer sql.Close()
	ctx := context.Background()
	r := repo.New(db)
	tx := dal.NewTxRunner(db)
	now := time.Now().UTC()
	ws, id, grantID, mountID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if e = db.Exec("INSERT INTO workspaces(id,owner_user_id,name,created_at,updated_at) VALUES(?,?,?,?,?)", ws, "owner", "afs-test", now, now).Error; e != nil {
		t.Fatal(e)
	}
	defer func() {
		db.Exec("DELETE FROM afs_mount_observations WHERE mount_id=?", mountID)
		db.Exec("DELETE FROM afs_workspace_mounts WHERE id=?", mountID)
		db.Exec("DELETE FROM afs_directory_grants WHERE binding_id=?", id)
		db.Exec("DELETE FROM afs_shared_directories WHERE binding_id=?", id)
		db.Exec("DELETE FROM afs_bindings WHERE id=?", id)
		db.Exec("DELETE FROM workspaces WHERE id=?", ws)
	}()
	directory := &d.SharedDirectory{BindingID: id, OwnerWorkspaceID: ws, OrganizationID: "org", EnvironmentID: "env", Name: "requirements", OperationID: uuid.NewString(), State: "pending", Permission: "read_write", Version: 1, CreatedAt: now, UpdatedAt: now}
	if e = tx.RunInTx(ctx, func(ctx context.Context) error {
		if e := r.Create(ctx, &d.Binding{ID: id, WorkspaceID: ws, ExternalRef: "pending", DesiredState: "active", ObservedState: "unknown", Version: 1, CreatedAt: now, UpdatedAt: now}); e != nil {
			return e
		}
		return r.CreateDirectory(ctx, directory)
	}); e != nil {
		t.Fatal(e)
	}
	directory.State = "creating"
	if e = r.SaveDirectory(ctx, directory, 1); e != nil {
		t.Fatal(e)
	}
	if e = r.SaveDirectory(ctx, directory, 1); !errors.Is(e, d.ErrConflict) {
		t.Fatal("stale directory worker accepted", e)
	}
	g := &d.DirectoryGrant{ID: grantID, BindingID: id, SubjectType: "workspace", SubjectID: ws, Access: d.ReadOnly, Status: "active", Revision: 1, CreatedAt: now, UpdatedAt: now}
	if e = r.PutGrant(ctx, g, 0); e != nil {
		t.Fatal(e)
	}
	m := &d.WorkspaceMount{AliasEpoch: 1, ID: mountID, BindingID: id, WorkspaceID: ws, Name: "requirements", GrantID: grantID, Access: d.ReadOnly, State: "active", Revision: 1, CreatedAt: now, UpdatedAt: now}
	if e = r.PutMount(ctx, m, 0); e != nil {
		t.Fatal(e)
	}
	o := &d.MountObservation{AliasEpoch: 1, MountID: mountID, InstanceID: "replica", IncarnationID: "current", DesiredRevision: 1, Sequence: 2, State: "mounted", ObservedAt: now}
	if e = r.SaveObservation(ctx, o); e != nil {
		t.Fatal(e)
	}
	o.Sequence = 1
	o.State = "error"
	if e = r.SaveObservation(ctx, o); !errors.Is(e, d.ErrConflict) {
		t.Fatal("out-of-order observation overwrote ready", e)
	}
	got, e := r.Observations(ctx, mountID)
	if e != nil || len(got) != 1 || got[0].State != "mounted" {
		t.Fatal(got, e)
	}
	m.State = "revoked"
	if e = r.PutMount(ctx, m, 1); e != nil {
		t.Fatal(e)
	}
	replacement := *m
	replacement.ID = uuid.NewString()
	replacement.State = "active"
	replacement.Revision = 1
	if e = r.PutMount(ctx, &replacement, 0); !errors.Is(e, d.ErrConflict) {
		t.Fatal("unsafe alias reused before cleanup", e)
	}
	if e = r.PutMount(ctx, m, 1); !errors.Is(e, d.ErrConflict) {
		t.Fatal("stale mount intent overwritten", e)
	}
}
