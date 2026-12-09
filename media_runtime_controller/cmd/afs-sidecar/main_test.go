package main

import (
	"errors"
	"strings"
	"syscall"
	"testing"
)

func TestCleanupOnlyReservedDirectFuseMounts(t *testing.T) {
	input := `1 0 0:1 / / rw - ext4 /dev/a rw
2 1 0:2 / /data/afs rw - fuse.other other rw
3 1 0:3 / /mnt/afs/requirements rw - fuse afs rw
4 1 0:4 / /mnt/afs/requirements/child rw - fuse afs rw
5 1 0:5 / /mnt/afs/../outside rw - fuse afs rw
6 1 0:6 / /mnt/afs/other rw - ext4 /dev/a rw
7 1 0:7 / /mnt/afs/old\040mount rw - fuse afs rw
8 1 0:8 / /mnt/afs/reviewer rw - fuse.afs afs rw
`
	var calls []string
	e := clean(strings.NewReader(input), func(target string, flags int) error {
		if flags&syscall.MNT_DETACH == 0 || flags&8 == 0 {
			t.Fatal("unsafe unmount flags", flags)
		}
		calls = append(calls, target)
		return nil
	})
	if e != nil || len(calls) != 2 || calls[0] != "/mnt/afs/requirements" || calls[1] != "/mnt/afs/reviewer" {
		t.Fatal(calls, e)
	}
}
func TestCleanupFailurePreventsStartingProvider(t *testing.T) {
	input := "3 1 0:3 / /mnt/afs/requirements rw - fuse afs rw\n"
	if e := clean(strings.NewReader(input), func(string, int) error { return syscall.EPERM }); !errors.Is(e, syscall.EPERM) {
		t.Fatal(e)
	}
}
