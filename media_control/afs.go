package main

import (
	"context"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"gorm.io/gorm"
	"log"
	pb "media_agent/hertz_gen/config"
	contract "media_agent/hertz_infra/agentworkload"
	"media_agent/media_control/biz/dal"
	afsrepo "media_agent/media_control/biz/dal/repo/afs_binding"
	envrepo "media_agent/media_control/biz/dal/repo/runtime_environment"
	wsrepo "media_agent/media_control/biz/dal/repo/workspace"
	handler "media_agent/media_control/biz/handler/afs_sharing"
	"media_agent/media_control/biz/middleware"
	client "media_agent/media_control/biz/shared/client"
	"media_agent/media_control/biz/shared/secret"
	flow "media_agent/media_control/biz/workflow/afs_sharing"
	"net"
	"os"
)

func initAFS(ctx context.Context, cfg *pb.Config, db *gorm.DB, teams flow.TeamAccess, projects flow.ProjectAccess, internal string) *flow.Workflow {
	c := cfg.GetAgentAfs()
	if !c.GetEnabled() {
		return nil
	}
	_, _, addressErr := net.SplitHostPort(c.GetControllerAddress())
	if !cfg.GetAgentWorkload().GetEnabled() || c.GetImage() == "" || addressErr != nil || c.GetEnvironmentId() == "" || c.GetFilesystem() == "" || c.GetBasePath() != "/data/afs" || c.GetGatewayCredential() == "" || c.GetKeyVersion() == "" || internal == "" {
		log.Fatal("invalid AFS provider configuration")
	}
	key := os.Getenv("CONTROL_SECRET_KEY")
	if key == "" {
		log.Fatal("AFS requires CONTROL_SECRET_KEY")
	}
	conn, e := grpc.NewClient(c.GetControllerAddress(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if e != nil {
		log.Fatal("AFS provider connection unavailable")
	}
	go func() { <-ctx.Done(); _ = conn.Close() }()
	store := afsrepo.New(db)
	workspaces := wsrepo.New(db)
	runtime := client.AFSRuntime{BaseURL: envOr("MEDIA_AGENT_GATEWAY_URL", "http://127.0.0.1:8006"), ServiceToken: internal}
	w := &flow.Workflow{Projects: projects, Runtime: runtime, Store: store, Bindings: store, Workspaces: workspaces, Placements: envrepo.New(db), Teams: teams, Providers: map[string]flow.Provider{c.GetEnvironmentId(): client.AFSController{Connection: conn, Filesystem: c.GetFilesystem(), BasePath: c.GetBasePath()}}, Secrets: secret.New(key), KeyVersion: c.GetKeyVersion(), Tx: dal.NewTxRunner(db)}
	middleware.ConfigureAFSGateway(c.GetGatewayCredential())
	handler.Configure(w)
	go (&flow.Reconciler{Workflow: w, Runtime: runtime, Lookup: workspaces}).Run(ctx)
	return w
}

func afsWorkloadProfile(cfg *pb.Config) (*contract.AFS, string) {
	c := cfg.GetAgentAfs()
	if !c.GetEnabled() {
		return nil, ""
	}
	controller := c.GetRuntimeControllerAddress()
	if controller == "" {
		controller = c.GetControllerAddress()
	}
	port := c.GetFusePort()
	if port == 0 {
		port = 9101
	}
	return &contract.AFS{Image: c.GetImage(), ControllerAddress: controller, StorageClaim: c.GetStorageClaim(), Port: port}, c.GetEnvironmentId()
}

func afsLifecycleGuard(db *gorm.DB) flow.DisabledLifecycle {
	return flow.DisabledLifecycle{Store: afsrepo.New(db)}
}
