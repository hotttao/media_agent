package workspace_lifecycle

import (
	"context"
	"encoding/json"
	"github.com/cloudwego/hertz/pkg/app"
	pb "media_agent/hertz_gen/model/media_agent_gateway/workspace_lifecycle"
	contract "media_agent/hertz_infra/agentworkload"
	flow "media_agent/media_agent_gateway/biz/workflow"
)

type Calls interface {
	QuiesceWorkspace(context.Context, string) (bool, error)
}

var application Calls

func Configure(w Calls) { application = w }
func QuiesceWorkspaceCalls(ctx context.Context, c *app.RequestContext) {
	if application == nil {
		c.Status(503)
		return
	}
	var req pb.WorkspaceRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	done, e := application.QuiesceWorkspace(ctx, req.WorkspaceId)
	if e != nil {
		c.JSON(503, map[string]string{"error": "workspace_calls_not_quiesced"})
		return
	}
	c.JSON(200, &pb.Quiescence{Complete: done})
}

// RetireWorkspaceRuntime is called only after the Control cleanup barrier.
func RetireWorkspaceRuntime(ctx context.Context, c *app.RequestContext) {
	if retirement == nil {
		c.Status(503)
		return
	}
	var req pb.RetireRequest
	if c.BindAndValidate(&req) != nil {
		c.Status(400)
		return
	}
	spec, e := contract.Decode(json.RawMessage(req.SpecJson))
	if e != nil {
		c.Status(400)
		return
	}
	done, e := retirement.Retire(ctx, req.WorkspaceId, spec)
	if e != nil {
		c.JSON(503, map[string]string{"error": "runtime_retirement_not_confirmed"})
		return
	}
	c.JSON(200, &pb.Quiescence{Complete: done})
}

var retirement *flow.WorkspaceRetirement

func ConfigureRetirement(w *flow.WorkspaceRetirement) { retirement = w }
