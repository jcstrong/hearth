package hoststat

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// cgroupMemory reads what cgroup v2 counts for one container. root is where
// cgroup v2 is mounted; a Docker daemon with root rights keeps every container
// in system.slice/docker-<id>.scope under it. The second answer is why there
// is no memory figure.
// (The path is how the daemon and systemd name a container's cgroup; it has
// not been checked on a real Linux.)
func cgroupMemory(root, id string) (*ContainerMemory, string) {
	if !isHex64(id) {
		return nil, "the daemon gave a container id that is not 64 hexadecimal digits"
	}
	dir := filepath.Join(root, "system.slice", "docker-"+id+".scope")
	current, err := readCgroupUint(dir, "memory.current")
	if err != nil {
		return nil, cgroupReason(err)
	}
	rawMax, err := readCgroupFile(dir, "memory.max")
	if err != nil {
		return nil, cgroupReason(err)
	}
	rawStat, err := readCgroupFile(dir, "memory.stat")
	if err != nil {
		return nil, cgroupReason(err)
	}
	anon, inactiveFile, err := parseMemoryStat(rawStat)
	if err != nil {
		return nil, fmt.Sprintf("parse memory.stat: %v", err)
	}
	m := &ContainerMemory{Current: current, Anon: anon, InactiveFile: inactiveFile}
	if max := strings.TrimSpace(rawMax); max != "max" {
		m.Limit, err = strconv.ParseUint(max, 10, 64)
		if err != nil {
			return nil, fmt.Sprintf("parse memory.max: %q is neither a number nor max", max)
		}
	}
	return m, ""
}

// cgroupReason words a failed read of the container's own cgroup. A missing
// directory is the usual case: a rootless daemon, a daemon with another cgroup
// driver, or cgroup v1 keep their containers somewhere else than
// system.slice/docker-<id>.scope.
func cgroupReason(err error) string {
	if errors.Is(err, fs.ErrNotExist) {
		return "its cgroup is not under system.slice, where a daemon with root rights keeps it (rootless Docker and cgroup v1 are not supported)"
	}
	return err.Error()
}

// readCgroupFile reads one file of the container's cgroup. The reason names
// the file and not the path, so that it does not depend on where cgroup v2 is
// mounted.
func readCgroupFile(dir, name string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", name, err)
	}
	return string(b), nil
}

func readCgroupUint(dir, name string) (uint64, error) {
	raw, err := readCgroupFile(dir, name)
	if err != nil {
		return 0, err
	}
	raw = strings.TrimSpace(raw)
	v, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %q is not a number", name, raw)
	}
	return v, nil
}

// parseMemoryStat keeps anon and inactive_file out of memory.stat, the two
// lines a container's memory figure is worked out from.
func parseMemoryStat(raw string) (anon, inactiveFile uint64, err error) {
	var haveAnon, haveInactive bool
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 2 {
			return 0, 0, fmt.Errorf("%q is not a name and a number", line)
		}
		v, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("%s: %q is not a number", f[0], f[1])
		}
		switch f[0] {
		case "anon":
			anon, haveAnon = v, true
		case "inactive_file":
			inactiveFile, haveInactive = v, true
		}
	}
	if !haveAnon || !haveInactive {
		return 0, 0, errors.New("no anon line or no inactive_file line")
	}
	return anon, inactiveFile, nil
}

// isHex64 says whether s is a container id as the Docker daemon reports it,
// 64 hexadecimal digits. It is what keeps an id out of a path unless it is
// one.
func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
