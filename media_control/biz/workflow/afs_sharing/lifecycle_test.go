package afs_sharing

import (
	"context"
	"errors"
	d "media_agent/media_control/biz/domain/afs_binding"
	"testing"
)

type disabledStore bool

func (s disabledStore) HasWorkspaceResources(context.Context, string) (bool, error) {
	return bool(s), nil
}
func TestDisabledProviderDoesNotSkipExistingWorkspaceResources(t *testing.T) {
	if done, e := (DisabledLifecycle{Store: disabledStore(true)}).CleanupWorkspace(context.Background(), "ws"); done || !errors.Is(e, d.ErrProviderUnavailable) {
		t.Fatal("disabled provider bypassed cleanup", done, e)
	}
	if done, e := (DisabledLifecycle{Store: disabledStore(false)}).CleanupWorkspace(context.Background(), "ws"); !done || e != nil {
		t.Fatal("empty workspace cannot complete", done, e)
	}
}
