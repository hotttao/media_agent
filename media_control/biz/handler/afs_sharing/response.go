package afs_sharing

import (
	"errors"
	"github.com/cloudwego/hertz/pkg/app"
	pb "media_agent/hertz_gen/model/media_control/afs_sharing"
	d "media_agent/media_control/biz/domain/afs_binding"
	ws "media_agent/media_control/biz/domain/workspace"
	flow "media_agent/media_control/biz/workflow/afs_sharing"
)

var application *flow.Workflow

func Configure(w *flow.Workflow) { application = w }
func toDirectory(v *d.SharedDirectory) *pb.DirectoryResponse {
	return &pb.DirectoryResponse{Id: v.BindingID, WorkspaceId: v.OwnerWorkspaceID, OrganizationId: v.OrganizationID, EnvironmentId: v.EnvironmentID, Name: v.Name, State: v.State, Permission: v.Permission, Version: v.Version, ErrorCode: v.ErrorCode}
}
func toGrant(v *d.DirectoryGrant) *pb.GrantResponse {
	return &pb.GrantResponse{Id: v.ID, BindingId: v.BindingID, SubjectType: v.SubjectType, SubjectId: v.SubjectID, Access: string(v.Access), Status: v.Status, Revision: v.Revision}
}
func toMount(v *d.WorkspaceMount, observed string) *pb.MountResponse {
	return &pb.MountResponse{AliasEpoch: v.AliasEpoch, Id: v.ID, BindingId: v.BindingID, WorkspaceId: v.WorkspaceID, Name: v.Name, Access: string(v.Access), State: v.State, Revision: v.Revision, Path: "/mnt/afs/" + v.Name, ObservedState: observed}
}
func writeError(c *app.RequestContext, e error) {
	status, code := 503, "afs_unavailable"
	switch {
	case errors.Is(e, d.ErrNotFound), errors.Is(e, ws.ErrNotFound):
		status, code = 404, "afs_not_found"
	case errors.Is(e, d.ErrForbidden):
		status, code = 403, "afs_forbidden"
	case errors.Is(e, d.ErrConflict), errors.Is(e, d.ErrUnknownOutcome):
		status, code = 409, "afs_conflict"
	case errors.Is(e, d.ErrInvalid):
		status, code = 400, "invalid_afs_request"
	}
	c.JSON(status, map[string]string{"error": code})
}
