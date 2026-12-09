package workflow

import (
	"context"
	d "media_agent/media_agent_gateway/biz/domain/agent_instance"
	"media_agent/media_agent_gateway/biz/shared/client"
	"testing"
)

type afsRuntimeFixture struct {
	d.ResourceAuthority
	plan             client.AFSMountPlan
	instance         d.Instance
	facts            d.ResourceFacts
	calls            int
	changeAfterMount bool
}

func (f *afsRuntimeFixture) MountPlan(context.Context, string, string, int64) (client.AFSMountPlan, error) {
	return f.plan, nil
}
func (f *afsRuntimeFixture) Get(context.Context, string, string, string, string) (*d.Instance, error) {
	v := f.instance
	return &v, nil
}
func (f *afsRuntimeFixture) Observe(context.Context, d.Instance) (d.ResourceFacts, error) {
	return f.facts, nil
}
func (f *afsRuntimeFixture) Reconcile(_ context.Context, endpoint string, plan client.AFSMountPlan) error {
	if endpoint != f.facts.Endpoint || plan.AccessKey != "private-key" {
		panic("unverified mount destination or plan")
	}
	f.calls++
	if f.changeAfterMount {
		f.instance.IncarnationID = "restarted"
	}
	return nil
}
func TestAFSRuntimeFencesNativeIdentityAndRestart(t *testing.T) {
	for _, scenario := range []string{"current", "old_incarnation", "wrong_native_uid", "wrong_native_generation", "draining", "restart_during_apply", "cross_environment"} {
		t.Run(scenario, func(t *testing.T) {
			f := &afsRuntimeFixture{
				plan:     client.AFSMountPlan{MountID: "mount", WorkspaceID: "ws", AgentConfigID: "cfg", EnvironmentID: "env", Revision: 4, State: "mounted", AccessKey: "private-key"},
				instance: d.Instance{IncarnationID: "boot", ResourceUID: "uid", ResourceGeneration: "gen", Admission: "active"},
				facts:    d.ResourceFacts{Running: true, Eligible: true, Generation: "gen", Endpoint: "http://verified-runtime:3001", Locator: d.ResourceLocator{ResourceUID: "uid"}},
			}
			command := ApplyAFSMount{MountID: "mount", OwnerUserID: "owner", ReplicaID: "0", IncarnationID: "boot", Revision: 4}
			switch scenario {
			case "old_incarnation":
				command.IncarnationID = "old"
			case "wrong_native_uid":
				f.facts.Locator.ResourceUID = "foreign"
			case "wrong_native_generation":
				f.facts.Generation = "new"
			case "draining":
				f.instance.Admission = "draining"
			case "restart_during_apply":
				f.changeAfterMount = true
			case "cross_environment":
				f.plan.EnvironmentID = "other"
			}
			w := AFSRuntime{Plans: f, Instances: f, Native: f, Fuse: f, EnvironmentID: "env"}
			observation, e := w.Apply(context.Background(), command)
			if scenario == "current" {
				if e != nil || observation.State != "mounted" || observation.IncarnationID != "boot" || f.calls != 1 {
					t.Fatalf("current instance did not converge: %+v %v", observation, e)
				}
			} else {
				if e == nil || observation.State != "" {
					t.Fatal("unverified observation accepted", observation)
				}
				if scenario != "restart_during_apply" && f.calls != 0 {
					t.Fatal("credentials sent to an unverified instance")
				}
			}
		})
	}
}
