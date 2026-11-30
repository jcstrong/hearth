package hoststat

import (
	"errors"
	"slices"
	"strings"
)

// pseudoFSTypes are mounted from memory or by the kernel itself, or are
// images: there is no capacity of their own to show.
var pseudoFSTypes = map[string]bool{
	"proc": true, "sysfs": true, "tmpfs": true, "devtmpfs": true, "devpts": true,
	"cgroup": true, "cgroup2": true, "debugfs": true, "tracefs": true,
	"securityfs": true, "pstore": true, "configfs": true, "bpf": true,
	"hugetlbfs": true, "mqueue": true, "fusectl": true, "binfmt_misc": true,
	"nsfs": true, "autofs": true, "overlay": true, "squashfs": true,
	"ramfs": true, "efivarfs": true, "rpc_pipefs": true, "selinuxfs": true, "nfsd": true,
	"systemd-1": true, "iso9660": true, "udf": true, "erofs": true,
	"romfs": true, "cramfs": true,
	"fuse.portal": true, "fuse.gvfsd-fuse": true, "fuse.snapfuse": true,
}

// parseMounts lists the filesystems that hold data, by mount point, and says
// where cgroup v2 is mounted ("" when it is not). A device mounted more than
// once — btrfs subvolumes, the private /tmp of a systemd unit — is listed
// once, at the first of its mount points.
// (The escapes and the filesystem types are taken from the kernel's
// documentation; the list has not been checked on a real Linux.)
func parseMounts(b []byte) ([]Disk, string, error) {
	var out []Disk
	seen := map[string]bool{}
	cgroup2 := ""
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			if strings.TrimSpace(line) != "" {
				return nil, "", errors.New("a line with fewer than 3 columns")
			}
			continue
		}
		device, mount, fstype := unescapeMountField(f[0]), unescapeMountField(f[1]), f[2]
		if fstype == "cgroup2" && cgroup2 == "" {
			cgroup2 = mount
		}
		if pseudoFSTypes[fstype] {
			continue
		}
		key := device + "\x00" + fstype
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, Disk{Mount: mount, Device: device, FSType: fstype})
	}
	slices.SortFunc(out, func(a, d Disk) int { return strings.Compare(a.Mount, d.Mount) })
	return out, cgroup2, nil
}

// unescapeMountField undoes the four escapes the mount table writes in place
// of whitespace and of the backslash itself: \040, \011, \012 and \134.
func unescapeMountField(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}
