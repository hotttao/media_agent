// afs-sidecar repairs kernel mounts left by an interrupted external FUSE
// process, then supervises its managed fencing adapter and raw provider.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path"
	"regexp"
	"strings"
	"syscall"
)

var alias = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

func staleMounts(input io.Reader) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 7 {
			continue
		}
		separator := -1
		for i, f := range fields {
			if f == "-" {
				separator = i
				break
			}
		}
		if separator < 0 || separator+1 >= len(fields) {
			continue
		}
		kind := fields[separator+1]
		mount := fields[4]
		if kind != "fuse" && !strings.HasPrefix(kind, "fuse.") {
			continue
		}
		if path.Dir(mount) != "/mnt/afs" || !alias.MatchString(path.Base(mount)) || seen[mount] {
			continue
		}
		seen[mount] = true
		out = append(out, mount)
	}
	return out, scanner.Err()
}
func clean(input io.Reader, unmount func(string, int) error) error {
	mounts, e := staleMounts(input)
	if e != nil {
		return e
	}
	for _, mount := range mounts {
		// UMOUNT_NOFOLLOW prevents an Agent-created symlink from redirecting this
		// privileged operation outside the reserved mount directory.
		if e = unmount(mount, syscall.MNT_DETACH|8); e != nil && !errors.Is(e, syscall.EINVAL) && !errors.Is(e, syscall.ENOENT) {
			return fmt.Errorf("AFS mount cleanup failed: %w", e)
		}
	}
	return nil
}
func main() {

	// Shared propagation may leave more than one mount at the same path after
	// abrupt provider termination. Re-read inventory after each detach pass.
	for attempt := 0; attempt < 64; attempt++ {
		info, e := os.Open("/proc/self/mountinfo")
		if e != nil {
			fmt.Fprintln(os.Stderr, "AFS mount inventory unavailable")
			os.Exit(1)
		}
		mounts, e := staleMounts(info)
		_ = info.Close()
		if e != nil {
			fmt.Fprintln(os.Stderr, "AFS mount inventory unavailable")
			os.Exit(1)
		}
		if len(mounts) == 0 {
			break
		}
		for _, mount := range mounts {
			if e = syscall.Unmount(mount, syscall.MNT_DETACH|8); e != nil && !errors.Is(e, syscall.EINVAL) && !errors.Is(e, syscall.ENOENT) {
				fmt.Fprintln(os.Stderr, "AFS mount cleanup failed")
				os.Exit(1)
			}
		}
		if attempt == 63 {
			fmt.Fprintln(os.Stderr, "AFS mount cleanup did not converge")
			os.Exit(1)
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	if e := runManaged(ctx, os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, "AFS managed runtime failed")
		os.Exit(1)
	}
}
