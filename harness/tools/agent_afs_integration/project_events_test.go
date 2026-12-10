package agent_afs_integration

import (
	"bytes"
	"context"
	"errors"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"gorm.io/gorm"
	"io"
	"media_agent/hertz_gen/config"
	gatewaydal "media_agent/media_agent_gateway/biz/dal"
	taskrepo "media_agent/media_agent_gateway/biz/dal/repo/agent_task"
	gatewayrepo "media_agent/media_agent_gateway/biz/dal/repo/teamwork_runtime"
	gatewayhandler "media_agent/media_agent_gateway/biz/handler/teamwork_project_runtime"
	gatewaymiddleware "media_agent/media_agent_gateway/biz/middleware"
	gatewayrouter "media_agent/media_agent_gateway/biz/router/teamwork_project_runtime"
	gatewayflow "media_agent/media_agent_gateway/biz/workflow/teamwork_project"
	controlrepo "media_agent/media_control/biz/dal/repo/teamwork"
	controlproject "media_agent/media_control/biz/domain/teamwork"
	controlclient "media_agent/media_control/biz/shared/client"
	projectflow "media_agent/media_control/biz/workflow/teamwork_project"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

type lostProjectAck struct {
	controlproject.ProjectOutboxRepository
	lost bool
}

func (l *lostProjectAck) ProjectEventDelivered(ctx context.Context, id string, now time.Time) error {
	if !l.lost {
		l.lost = true
		return errors.New("injected lost event acknowledgement")
	}
	return l.ProjectOutboxRepository.ProjectEventDelivered(ctx, id, now)
}
func proveProjectEventDelivery(t *testing.T, source *gorm.DB, project string) {
	t.Helper()
	dsn := os.Getenv("MEDIA_GATEWAY_CALL_TEST_DSN")
	if dsn == "" {
		t.Skip("Gateway PostgreSQL required for cross-service Outbox proof")
	}
	ctx := context.Background()
	cfg := &config.DatabaseConfig{Enabled: true, Driver: "postgres", Dsn: dsn, MigrateOnStart: true}
	if e := gatewaydal.Migrate("../../../media_agent_gateway/migrations", cfg); e != nil {
		t.Fatal(e)
	}
	target, e := gatewaydal.NewDB(cfg)
	if e != nil {
		t.Fatal(e)
	}
	pool, _ := target.DB()
	defer pool.Close()
	ids := []string{}
	if e = source.Table("teamwork_projects").Pluck("id", &ids).Error; e != nil {
		t.Fatal(e)
	}
	defer func() {
		if e := target.Exec("DELETE FROM media_agent_gateway.teamwork_project_inbox WHERE project_id IN ?", ids).Error; e != nil {
			t.Error(e)
		}
		if e := target.Exec("DELETE FROM media_agent_gateway.teamwork_project_admissions WHERE project_id IN ?", ids).Error; e != nil {
			t.Error(e)
		}
	}()
	store, tasks := gatewayrepo.New(target), taskrepo.New(target)
	gatewayhandler.Configure(&gatewayflow.Workflow{Store: store, Tx: gatewaydal.NewTxRunner(target), Cancellations: tasks, TaskOutbox: tasks})
	gatewaymiddleware.Configure("unused-fixture-jwt", "project-event-proof")
	h := server.New()
	gatewayrouter.Register(h)
	endpoint := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		headers := []ut.Header{}
		for k, vs := range r.Header {
			for _, v := range vs {
				headers = append(headers, ut.Header{Key: k, Value: v})
			}
		}
		response := ut.PerformRequest(h.Engine, r.Method, r.URL.RequestURI(), &ut.Body{Body: bytes.NewReader(body), Len: len(body)}, headers...).Result()
		out.WriteHeader(response.StatusCode())
		_, _ = out.Write(response.Body())
	}))
	defer endpoint.Close()
	publisher, e := controlclient.NewTeamworkProjectEventPublisher(endpoint.URL, "project-event-proof")
	if e != nil {
		t.Fatal(e)
	}
	sourceStore := controlrepo.New(source)
	ack := &lostProjectAck{ProjectOutboxRepository: sourceStore}
	relay := &projectflow.Relay{Outbox: ack, Publisher: publisher}
	if e = relay.Flush(ctx, 200); e == nil {
		t.Fatal("lost acknowledgement not observed")
	}
	if !ack.lost {
		t.Fatal("event never reached durable Gateway acknowledgement")
	}
	// The same first event must replay through the real generated client and
	// Gateway Inbox before subsequent versions can become available.
	remaining := int64(1)
	for attempts := 0; attempts < 100 && remaining > 0; attempts++ {
		if e = relay.Flush(ctx, 200); e != nil {
			t.Fatal(e)
		}
		if e = source.Table("teamwork_project_outbox").Where("delivered_at IS NULL").Count(&remaining).Error; e != nil {
			t.Fatal(e)
		}
	}
	if remaining != 0 {
		t.Fatal("project Outbox failed to drain", remaining)
	}
	p, e := sourceStore.GetProject(ctx, project, false)
	if e != nil {
		t.Fatal(e)
	}
	admission, e := store.ProjectAdmission(ctx, project)
	if e != nil || admission.Version != p.Version || admission.State != p.State || admission.CoordinatorWorkspaceID != p.CoordinatorWorkspaceID {
		t.Fatal("Gateway did not converge to Control project", admission, e)
	}
}
