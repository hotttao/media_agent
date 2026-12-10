package client

import (
	"context"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	managed "media_agent/hertz_gen/runtime/afsmanaged"
	"net"
	"net/url"
	"regexp"
	"strconv"
)

var afsName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

type AFSFuse struct {
	Port                 int
	TransportCredentials credentials.TransportCredentials
}

func (f AFSFuse) Reconcile(ctx context.Context, endpoint string, plan AFSMountPlan) error {
	if !afsName.MatchString(plan.Name) || plan.State != "mounted" && plan.State != "unmounted" {
		return ErrAFSConflict
	}
	u, e := url.Parse(endpoint)
	if e != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ErrAFSConflict
	}
	port := f.Port
	if port == 0 {
		port = 9101
	}
	if port < 1 || port > 65535 {
		return ErrAFSConflict
	}
	transport := f.TransportCredentials
	if transport == nil {
		transport = insecure.NewCredentials()
	}
	conn, e := grpc.NewClient(net.JoinHostPort(u.Hostname(), strconv.Itoa(port)), grpc.WithTransportCredentials(transport))
	if e != nil {
		return ErrAFSUnavailable
	}
	defer conn.Close()
	return ReconcileManagedAFS(ctx, managed.NewManagedFuseClient(conn), plan)
}

func ReconcileManagedAFS(ctx context.Context, api managed.ManagedFuseClient, plan AFSMountPlan) error {
	if !afsName.MatchString(plan.Name) || plan.MountID == "" || plan.AliasEpoch < 1 || plan.Revision < 1 || plan.ResourceUID == "" {
		return ErrAFSConflict
	}
	identity, e := api.Identity(ctx, &managed.IdentityRequest{})
	if e != nil {
		return ErrAFSUnavailable
	}
	if identity.ResourceUid != plan.ResourceUID || identity.BootId == "" {
		return ErrAFSConflict
	}
	result, e := api.Apply(ctx, &managed.ApplyRequest{ResourceUid: plan.ResourceUID, BootId: identity.BootId, Name: plan.Name, MountId: plan.MountID, AliasEpoch: plan.AliasEpoch, Revision: plan.Revision, State: plan.State, DirectoryId: plan.DirectoryID, AccessKey: plan.AccessKey, Access: plan.Access})
	if e != nil {
		return ErrAFSUnavailable
	}
	if result.MountId != plan.MountID || result.AliasEpoch != plan.AliasEpoch || result.Revision != plan.Revision || result.State != plan.State {
		return ErrAFSConflict
	}
	return nil
}
