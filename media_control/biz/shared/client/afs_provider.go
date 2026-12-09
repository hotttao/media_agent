package client

import (
	"context"
	"errors"

	"google.golang.org/grpc"
	afs "media_agent/hertz_gen/external/afs"
	d "media_agent/media_control/biz/domain/afs_binding"
)

var ErrAFSProviderUnavailable = d.ErrProviderUnavailable
var ErrAFSProviderConflict = errors.New("AFS filesystem configuration conflict")

// AFSController adapts the external generated gRPC protocol. Connections and
// their TLS/network policy are assembled by the composition root.
type AFSController struct {
	Connection           grpc.ClientConnInterface
	Filesystem, BasePath string
}

func (c AFSController) ensureFilesystem(ctx context.Context) error {
	if c.Connection == nil || c.Filesystem == "" || c.BasePath == "" {
		return ErrAFSProviderUnavailable
	}
	api := afs.NewControllerServiceClient(c.Connection)
	list, e := api.ListFs(ctx, &afs.ListFsRequest{})
	if e != nil {
		return ErrAFSProviderUnavailable
	}
	for _, fs := range list.Filesystems {
		if fs.Name == c.Filesystem {
			if fs.FsType != "local" || fs.Config["base_path"] != c.BasePath {
				return ErrAFSProviderConflict
			}
			return nil
		}
	}
	_, e = api.RegisterFs(ctx, &afs.RegisterFsRequest{Name: c.Filesystem, FsType: "local", Config: map[string]string{"base_path": c.BasePath}})
	if e != nil {
		return ErrAFSProviderUnavailable
	}
	return nil
}
func (c AFSController) CreateDirectory(ctx context.Context) (d.ProviderDirectory, error) {
	if e := c.ensureFilesystem(ctx); e != nil {
		return d.ProviderDirectory{}, e
	}
	result, e := afs.NewControllerServiceClient(c.Connection).CreateDir(ctx, &afs.CreateDirRequest{FsName: c.Filesystem})
	if e != nil {
		return d.ProviderDirectory{}, d.ErrUnknownOutcome
	}
	if result.Id == "" || result.AccessKey == "" {
		return d.ProviderDirectory{}, d.ErrUnknownOutcome
	}
	permission := d.ReadOnly
	if result.Permission == afs.Permission_READ_WRITE {
		permission = d.ReadWrite
	}
	return d.ProviderDirectory{ID: result.Id, AccessKey: result.AccessKey, Permission: permission}, nil
}
func (c AFSController) ValidateDirectory(ctx context.Context, id, key string) (d.ProviderDirectory, error) {
	if c.Connection == nil || id == "" || key == "" {
		return d.ProviderDirectory{}, ErrAFSProviderUnavailable
	}
	result, e := afs.NewControllerServiceClient(c.Connection).ValidateToken(ctx, &afs.ValidateTokenRequest{Id: id, AccessKey: key})
	if e != nil {
		return d.ProviderDirectory{}, ErrAFSProviderUnavailable
	}
	if !result.Valid {
		return d.ProviderDirectory{}, d.ErrForbidden
	}
	if result.FsType != "local" || result.FsConfig["base_path"] != c.BasePath {
		return d.ProviderDirectory{}, ErrAFSProviderConflict
	}
	permission := d.ReadOnly
	if result.Permission == afs.Permission_READ_WRITE {
		permission = d.ReadWrite
	}
	return d.ProviderDirectory{ID: id, AccessKey: key, Permission: permission}, nil
}
func (c AFSController) RevokeSessions(ctx context.Context, id, key string) error {
	if c.Connection == nil || id == "" || key == "" {
		return ErrAFSProviderUnavailable
	}
	result, e := afs.NewControllerServiceClient(c.Connection).RevokeDir(ctx, &afs.RevokeDirRequest{Id: id, AccessKey: key})
	if e != nil || result.Errors != 0 {
		return ErrAFSProviderUnavailable
	}
	// This is a disconnect request, not confirmation of every unmount and not
	// permanent key invalidation. The workflow still reconciles each instance.
	return nil
}
