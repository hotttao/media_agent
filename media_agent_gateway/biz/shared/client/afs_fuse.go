package client

import (
	"context"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	afs "media_agent/hertz_gen/external/afs"
	"net"
	"net/url"
	"regexp"
	"strconv"
)

var afsName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

type AFSFuse struct {
	ControllerAddress    string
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
	return ReconcileAFSFuse(ctx, afs.NewFuseServiceClient(conn), f.ControllerAddress, plan)
}

// ReconcileAFSFuse uses generated RPCs and verifies the observed mount before
// acknowledging success. It never infers completion from an Unmount send.
func ReconcileAFSFuse(ctx context.Context, api afs.FuseServiceClient, controller string, plan AFSMountPlan) error {
	if !afsName.MatchString(plan.Name) {
		return ErrAFSConflict
	}
	path := "/mnt/afs/" + plan.Name
	list, e := api.ListMounts(ctx, &afs.ListMountsRequest{})
	if e != nil {
		return ErrAFSUnavailable
	}
	existing := ""
	permission := afs.Permission_READ_ONLY
	for _, m := range list.Mounts {
		if m.Mountpoint == path {
			existing = m.Id
			permission = m.Permission
			break
		}
	}
	if plan.State == "unmounted" {
		if existing != "" {
			if plan.DirectoryID == "" || existing != plan.DirectoryID {
				return ErrAFSConflict
			}
			if _, e = api.Unmount(ctx, &afs.UnmountRequest{Mountpoint: path}); e != nil {
				return ErrAFSUnavailable
			}
		}
	} else if plan.State == "mounted" {
		if plan.DirectoryID == "" || plan.AccessKey == "" || controller == "" || plan.Access != "read_only" && plan.Access != "read_write" {
			return ErrAFSConflict
		}
		desired := afs.Permission_READ_ONLY
		if plan.Access == "read_write" {
			desired = afs.Permission_READ_WRITE
		}
		if existing != "" && existing != plan.DirectoryID {
			return ErrAFSConflict
		}
		if existing != "" && permission != desired {
			if _, e = api.Unmount(ctx, &afs.UnmountRequest{Mountpoint: path}); e != nil {
				return ErrAFSUnavailable
			}
			existing = ""
		}
		if existing == "" {
			if _, e = api.Mount(ctx, &afs.MountRequest{Id: plan.DirectoryID, AccessKey: plan.AccessKey, Mountpoint: path, ControllerAddr: controller, Readonly: plan.Access == "read_only"}); e != nil {
				return ErrAFSUnavailable
			}
		}
	} else {
		return ErrAFSConflict
	}
	verified, e := api.ListMounts(ctx, &afs.ListMountsRequest{})
	if e != nil {
		return ErrAFSUnavailable
	}
	for _, m := range verified.Mounts {
		if m.Mountpoint == path {
			desired := afs.Permission_READ_ONLY
			if plan.Access == "read_write" {
				desired = afs.Permission_READ_WRITE
			}
			if plan.State == "mounted" && m.Id == plan.DirectoryID && m.Permission == desired {
				return nil
			}
			return ErrAFSConflict
		}
	}
	if plan.State == "unmounted" {
		return nil
	}
	return ErrAFSConflict
}
