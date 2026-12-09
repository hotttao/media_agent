// afs-sidecar repairs kernel mounts left by an interrupted external FUSE
// process, then execs that provider. It is runtime infrastructure, not a domain.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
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
	info, e := os.Open("/proc/self/mountinfo")
	if e != nil {
		fmt.Fprintln(os.Stderr, "AFS mount inventory unavailable")
		os.Exit(1)
	}
	e = clean(info, syscall.Unmount)
	_ = info.Close()
	if e != nil {
		fmt.Fprintln(os.Stderr, "AFS mount cleanup failed")
		os.Exit(1)
	}
	binary, e := exec.LookPath("afs-fuse")
	if e != nil {
		fmt.Fprintln(os.Stderr, "AFS provider binary unavailable")
		os.Exit(1)
	}
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"/etc/afs/fuse-server.toml"}
	}
	if e = syscall.Exec(binary, append([]string{binary}, args...), os.Environ()); e != nil {
		fmt.Fprintln(os.Stderr, "AFS provider startup failed")
		os.Exit(1)
	}
}
