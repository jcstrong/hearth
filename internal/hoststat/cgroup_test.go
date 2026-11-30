package hoststat

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseMounts(t *testing.T) {
	mounts, cgroup2, err := parseMounts([]byte(fixtureFiles["proc/self/mounts"]))
	if err != nil {
		t.Fatal(err)
	}
	want := []Disk{
		{Mount: "/", Device: "/dev/mapper/ubuntu--vg-ubuntu--lv", FSType: "ext4"},
		{Mount: "/boot", Device: "/dev/nvme0n1p2", FSType: "ext4"},
		{Mount: "/boot/efi", Device: "/dev/nvme0n1p1", FSType: "vfat"},
		{Mount: "/mnt/My Disk", Device: "/dev/sdb1", FSType: "ext4"},
		{Mount: "/mnt/backup", Device: "/dev/sdc1", FSType: "zfs"},
		{Mount: "/mnt/data", Device: "/dev/sda1", FSType: "ext4"},
		{Mount: "/mnt/media", Device: "nas.example:/exports/media", FSType: "nfs4"},
		{Mount: "/mnt/merged", Device: "/dev/fuse", FSType: "fuse.mergerfs"},
		{Mount: "/var/lib", Device: "rpool/ROOT/ubuntu_1234", FSType: "zfs"},
	}
	if len(mounts) != len(want) {
		t.Fatalf("%d mounts, want %d: %+v", len(mounts), len(want), mounts)
	}
	for i := range want {
		if mounts[i] != want[i] {
			t.Errorf("mount %d = %+v, want %+v", i, mounts[i], want[i])
		}
	}
	if cgroup2 != "/sys/fs/cgroup" {
		t.Fatalf("cgroup2 at %q", cgroup2)
	}

	// A machine without cgroup v2: no place to look, which is not an error.
	if _, where, err := parseMounts([]byte("/dev/sda1 / ext4 rw 0 0\n")); err != nil || where != "" {
		t.Fatalf("cgroup2 %q, %v", where, err)
	}
	// Every escape the table has.
	odd, _, err := parseMounts([]byte("/dev/vg/a\\040b\\011c\\012d\\134e /srv/x ext4 rw 0 0\n"))
	if err != nil || len(odd) != 1 || odd[0].Device != "/dev/vg/a b\tc\nd\\e" {
		t.Fatalf("escapes: %+v, %v", odd, err)
	}
	// The same device twice under two types is two filesystems; the same one
	// with no device at all is listed for each mount point.
	twice, _, err := parseMounts([]byte("none /a ext4 rw 0 0\n/dev/x /b ext4 rw 0 0\n/dev/x /c btrfs rw 0 0\nnone /d fuse.sshfs rw 0 0\nnone /e fuse.sshfs rw 0 0\n"))
	if err != nil || len(twice) != 4 {
		t.Fatalf("mounts: %+v, %v", twice, err)
	}
	if empty, _, err := parseMounts(nil); err != nil || empty != nil {
		t.Fatalf("an empty table: %+v, %v", empty, err)
	}
	if _, _, err := parseMounts([]byte("/dev/sda1 /\n")); err == nil {
		t.Fatal("a line with fewer than 3 columns: no error")
	}
}

func TestParseMountsPseudoFS(t *testing.T) {
	cases := []struct {
		name string
		line string
		keep bool
	}{
		{"nfsd kernel pseudo fs", "nfsd /proc/fs/nfsd nfsd rw,relatime 0 0\n", false},
		{"proc pseudo fs", "proc /proc proc rw 0 0\n", false},
		{"tmpfs pseudo fs", "tmpfs /run tmpfs rw 0 0\n", false},
		{"nfs4 real mount", "nas:/exports /mnt/nas nfs4 rw 0 0\n", true},
		{"ext4 real mount", "/dev/sda1 / ext4 rw 0 0\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := parseMounts([]byte(tc.line))
			if err != nil {
				t.Fatalf("parseMounts(%q): %v", tc.line, err)
			}
			if tc.keep && len(got) != 1 {
				t.Fatalf("got %+v, want 1 mount", got)
			}
			if !tc.keep && len(got) != 0 {
				t.Fatalf("got %+v, want ignored", got)
			}
		})
	}
}

func TestFSStatsUsage(t *testing.T) {
	// 256 MiB in 4 KiB blocks: 128 MiB used, 96 MiB free for everyone, the
	// other 32 MiB reserved for root.
	u, err := fsStats{Bsize: 4096, Blocks: 65536, Bfree: 32768, Bavail: 24576}.usage()
	if err != nil || u.Total != 268435456 || u.Used != 134217728 || u.Free != 100663296 {
		t.Fatalf("usage %+v, %v", u, err)
	}
	near(t, "usage percent", u.Percent, 57.142857, 1e-6)
	// The share is the one df prints, not used over total (which were 50%).
	if u.Percent == 50 {
		t.Fatal("the reserved blocks were counted as free")
	}
	// Some network filesystems report more free blocks than there are.
	if u, err = (fsStats{Bsize: 1024, Blocks: 10, Bfree: 40, Bavail: 15}).usage(); err != nil || u.Used != 0 || u.Percent != 0 {
		t.Fatalf("more free than blocks: %+v, %v", u, err)
	}
	if _, err = (fsStats{Bsize: 0}).usage(); err == nil {
		t.Fatal("a block size of 0: no error")
	}
	if _, err = (fsStats{Bsize: -1}).usage(); err == nil {
		t.Fatal("a negative block size: no error")
	}
	if share(0, 0) != 0 || share(3, 0) != 100 || share(0, 3) != 0 || math.IsNaN(share(1<<63, 1<<63)) {
		t.Fatal("share of nothing, of a full one, of an empty one, of a huge one")
	}
}

func TestCgroupMemory(t *testing.T) {
	fx := newFixture(t)
	root := filepath.Join(fx.root, "sys", "fs", "cgroup")
	m, reason := cgroupMemory(root, idWeb)
	if reason != "" || m == nil || *m != (ContainerMemory{Current: 52428800, Anon: 31457280, InactiveFile: 8388608, Limit: 268435456}) {
		t.Fatalf("web: %+v, %q", m, reason)
	}
	if m, reason = cgroupMemory(root, idDB); reason != "" || m == nil || m.Limit != 0 || m.Anon != 734003200 {
		t.Fatalf("db without a limit: %+v, %q", m, reason)
	}
	// No such cgroup: what a rootless daemon or cgroup v1 comes to.
	if m, reason = cgroupMemory(root, idWorker); m != nil || !strings.Contains(reason, "rootless Docker and cgroup v1 are not supported") {
		t.Fatalf("worker: %+v, %q", m, reason)
	}
	// An id that is not one never gets near a path.
	for _, bad := range []string{"", "../etc", strings.ToUpper(idWeb), idWeb[:63], idWeb + "0", idWeb[:62] + "/."} {
		if m, reason = cgroupMemory(root, bad); m != nil || !strings.Contains(reason, "64 hexadecimal digits") {
			t.Errorf("id %q: %+v, %q", bad, m, reason)
		}
	}
	scope := filepath.Join(root, "system.slice", "docker-"+idWeb+".scope")
	rewrite := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(scope, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rewrite("memory.max", "much\n")
	if m, reason = cgroupMemory(root, idWeb); m != nil || !strings.Contains(reason, "neither a number nor max") {
		t.Fatalf("memory.max: %+v, %q", m, reason)
	}
	rewrite("memory.max", " 536870912 \n")
	rewrite("memory.stat", "file 1\nslab 2\n")
	if m, reason = cgroupMemory(root, idWeb); m != nil || !strings.Contains(reason, "memory.stat") {
		t.Fatalf("memory.stat without anon: %+v, %q", m, reason)
	}
	rewrite("memory.current", "many\n")
	if m, reason = cgroupMemory(root, idWeb); m != nil || !strings.Contains(reason, "memory.current") {
		t.Fatalf("memory.current: %+v, %q", m, reason)
	}
	rewrite("memory.current", "1024\n")
	if err := os.Remove(filepath.Join(scope, "memory.stat")); err != nil {
		t.Fatal(err)
	}
	if m, reason = cgroupMemory(root, idWeb); m != nil || !strings.Contains(reason, "is not under system.slice") || strings.Contains(reason, root) {
		t.Fatalf("memory.stat gone: %+v, %q (the reason must not name the mount point)", m, reason)
	}
	if os.Geteuid() == 0 {
		return // root reads through any mode
	}
	rewrite("memory.stat", "anon 1\ninactive_file 2\n")
	if err := os.Chmod(filepath.Join(scope, "memory.stat"), 0); err != nil {
		t.Fatal(err)
	}
	if m, reason = cgroupMemory(root, idWeb); m != nil || !strings.Contains(reason, "permission denied") {
		t.Fatalf("an unreadable memory.stat: %+v, %q", m, reason)
	}
}

func TestParseMemoryStat(t *testing.T) {
	anon, inactive, err := parseMemoryStat("anon 10\nfile 20\ninactive_file 30\r\n")
	if err != nil || anon != 10 || inactive != 30 {
		t.Fatalf("anon %d, inactive_file %d, %v", anon, inactive, err)
	}
	for _, bad := range []string{"", "file 1\n", "inactive_file 1\n", "anon x\n", "anon 1 2\n"} {
		if _, _, err := parseMemoryStat(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}
