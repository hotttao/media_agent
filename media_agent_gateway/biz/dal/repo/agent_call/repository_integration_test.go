package agent_call_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"media_agent/hertz_gen/config"
	"media_agent/media_agent_gateway/biz/dal"
	repo "media_agent/media_agent_gateway/biz/dal/repo/agent_call"
	d "media_agent/media_agent_gateway/biz/domain/agent_call"
)

func TestPostgresAdmissionCASAndNestedRollback(t *testing.T) {
	dsn := os.Getenv("MEDIA_GATEWAY_CALL_TEST_DSN")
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
	sql, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	defer sql.Close()
	r := repo.New(db)
	tx := dal.NewTxRunner(db)
	ctx := context.Background()
	now := time.Now().UTC()
	makeCall := func(parent, key, child string) *d.Call {
		return &d.Call{ID: uuid.NewString(), ParentSessionID: parent, RequestKey: key, ChildSessionID: child, InitialTaskID: uuid.NewString(), OwnerUserID: "owner", OrganizationID: "org", CallerWorkspaceID: "source", TargetWorkspaceID: "target", RequestHash: "hash", DeliveryPolicy: "automatic", Phase: d.Reserved, Version: 1, ResultJSON: "{}", CreatedAt: now, UpdatedAt: now}
	}
	parent, child := uuid.NewString(), uuid.NewString()
	defer db.Exec("DELETE FROM media_agent_gateway.agent_call_deliveries WHERE call_id IN (SELECT id FROM media_agent_gateway.agent_calls WHERE parent_session_id=?)", parent)
	defer db.Exec("DELETE FROM media_agent_gateway.agent_calls WHERE parent_session_id=?", parent)
	rollback := makeCall(parent, "rollback", child)
	sentinel := errors.New("abort workflow")
	e = tx.RunInTx(ctx, func(outer context.Context) error {
		if e := tx.RunInTx(outer, func(inner context.Context) error { return r.Create(inner, rollback) }); e != nil {
			return e
		}
		return sentinel
	})
	if !errors.Is(e, sentinel) {
		t.Fatal(e)
	}
	if _, e = r.Get(ctx, rollback.ID); !errors.Is(e, d.ErrNotFound) {
		t.Fatal("nested use case committed independently", e)
	}
	candidates := []*d.Call{makeCall(parent, "first", child), makeCall(parent, "second", child)}
	results := make([]error, 2)
	var wg sync.WaitGroup
	for i := range candidates {
		wg.Add(1)
		go func(i int) { defer wg.Done(); results[i] = r.Create(ctx, candidates[i]) }(i)
	}
	wg.Wait()
	winner := 0
	if results[0] != nil {
		winner = 1
	}
	if results[winner] != nil || !errors.Is(results[1-winner], d.ErrConflict) {
		t.Fatalf("active child slot did not fence: %v", results)
	}
	current := candidates[winner]
	stale := *current
	current.Phase = d.Completed
	current.UpdatedAt = now.Add(time.Second)
	if e = r.Save(ctx, current, 1); e != nil {
		t.Fatal(e)
	}
	stale.Phase = d.Running
	if e = r.Save(ctx, &stale, 1); !errors.Is(e, d.ErrConflict) {
		t.Fatal("stale worker overwrote terminal", e)
	}
	next := makeCall(parent, "next", child)
	if e = r.Create(ctx, next); e != nil {
		t.Fatal("terminal call did not release child slot", e)
	}
	duplicate := makeCall(parent, "next", uuid.NewString())
	if e = r.Create(ctx, duplicate); !errors.Is(e, d.ErrConflict) {
		t.Fatal("duplicate request key accepted", e)
	}
}
