package hoststat

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseCPUStat(t *testing.T) {
	tick, err := parseCPUStat([]byte(fixtureFiles["proc/stat"]))
	if err != nil {
		t.Fatal(err)
	}
	if tick.cores != 4 || tick.total != 4949181 || tick.idle != 4841171 {
		t.Fatalf("cpu times %+v, want 4 cores, total 4949181, idle 4841171", tick)
	}
	// Guest time is already in user and nice: it is taken back out, so the
	// total is 60 + 20 + 100 + 700 and not 40 + 10 more.
	guest, err := parseCPUStat([]byte("cpu  100 30 100 700 0 0 0 0 40 10\n"))
	if err != nil || guest.total != 880 || guest.idle != 700 {
		t.Fatalf("guest: %+v, %v", guest, err)
	}
	// A kernel from before the extra columns: five are enough.
	old, err := parseCPUStat([]byte("cpu  1 2 3 4 5\ncpu0 1 2 3 4 5\n"))
	if err != nil || old.total != 15 || old.idle != 9 || old.cores != 1 {
		t.Fatalf("old kernel: %+v, %v", old, err)
	}
	for _, bad := range []string{"", "intr 1\n", "cpu  1 2 3\n", "cpu  a 2 3 4 5\n", "cpu  1 2 3 4 x\n", "cpu  1 2 3 4 -5\n"} {
		if _, err := parseCPUStat([]byte(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestParseLoadAvg(t *testing.T) {
	l, err := parseLoadAvg([]byte(fixtureFiles["proc/loadavg"]))
	if err != nil || l != (Load{Load1: 0.52, Load5: 0.41, Load15: 0.33}) {
		t.Fatalf("load %+v, %v", l, err)
	}
	for _, bad := range []string{"", "1 2", "NaN 1 2", "1 Inf 2", "-1 2 3", "a b c"} {
		if _, err := parseLoadAvg([]byte(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestParseUptime(t *testing.T) {
	up, err := parseUptime([]byte(fixtureFiles["proc/uptime"]))
	if err != nil || up != 2015040 {
		t.Fatalf("uptime %d, %v", up, err)
	}
	for _, bad := range []string{"", "NaN 1", "-1 2", "Inf 2", "soon"} {
		if _, err := parseUptime([]byte(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestParseMemInfo(t *testing.T) {
	m, err := parseMemInfo([]byte(fixtureFiles["proc/meminfo"]))
	if err != nil {
		t.Fatal(err)
	}
	if m.Total != 16256384*1024 || m.Free != 8300000*1024 || m.Used != 7956384*1024 {
		t.Fatalf("memory %+v", m)
	}
	near(t, "memory percent", m.Percent, 48.943, 0.001)

	// A kernel without MemAvailable: free, buffers, cached and reclaimable
	// slab stand in for it (1924000 + 210000 + 5400000 + 390000 = 7924000).
	old := strings.ReplaceAll(fixtureFiles["proc/meminfo"], "MemAvailable:", "Hogged:")
	m, err = parseMemInfo([]byte(old))
	if err != nil || m.Free != 7924000*1024 || m.Used != 8332384*1024 {
		t.Fatalf("memory without MemAvailable: %+v, %v", m, err)
	}
	// More available than there is (a container's lxcfs can do that) is no
	// negative usage.
	odd := strings.ReplaceAll(fixtureFiles["proc/meminfo"], "MemAvailable:    8300000", "MemAvailable:   99999999")
	if m, err = parseMemInfo([]byte(odd)); err != nil || m.Used != 0 || m.Percent != 0 || m.Free != m.Total {
		t.Fatalf("memory with more available than total: %+v, %v", m, err)
	}
	for _, bad := range []string{"", "MemFree: 1 kB\n", "MemTotal: 0 kB\n", "MemTotal: 1 MB\n", "MemTotal: x kB\n", "MemTotal: -1 kB\n"} {
		if _, err := parseMemInfo([]byte(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestParseDiskstats(t *testing.T) {
	disks, err := parseDiskstats([]byte(fixtureFiles["proc/diskstats"]))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]sectors{
		"sda":     {read: 4821930, written: 30105870},
		"sdb":     {read: 10368000, written: 10368000},
		"nvme0n1": {read: 8192000, written: 35604928},
	}
	if len(disks) != len(want) {
		t.Fatalf("whole disks %v, want %v", disks, want)
	}
	for name, s := range want {
		if disks[name] != s {
			t.Errorf("%s: %+v, want %+v", name, disks[name], s)
		}
	}
	// The p in front of a partition number is the driver's, not the disk's:
	// mmcblk0 and pmem0 are whole disks, mmcblk0p1 and pmem0p1 are not, and
	// neither is the boot partition an eMMC chip has next to its own number.
	row := func(major, minor, name string) string {
		return strings.Join([]string{major, minor, name, "1", "0", "2", "0", "3", "0", "4", "0", "0", "0", "0", "0", "0", "0", "0", "0"}, " ") + "\n"
	}
	table := row("179", "0", "mmcblk0") + row("179", "1", "mmcblk0p1") + row("259", "0", "pmem0") + row("259", "1", "pmem0p1") +
		row("8", "0", "vda") + row("8", "1", "vda1") + row("254", "0", "mmcblk0boot0")
	disks, err = parseDiskstats([]byte(table))
	if err != nil {
		t.Fatal(err)
	}
	names := strings.Join(slices.Sorted(maps.Keys(disks)), ",")
	if names != "mmcblk0,pmem0,vda" {
		t.Fatalf("whole disks %q", names)
	}
	for _, bad := range []string{"8 0 sda 1 2 3\n", "8 0 sda 1 2 x 4 5 6 7 8 9\n", "8 0 sda 1 2 3 4 5 6 x 7 8 9\n"} {
		if _, err := parseDiskstats([]byte(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestParseNetDev(t *testing.T) {
	ifaces, err := parseNetDev([]byte(fixtureFiles["proc/net/dev"]))
	if err != nil {
		t.Fatal(err)
	}
	if len(ifaces) != 6 || ifaces["eth0"] != (netCounters{rx: 987654321098, tx: 543210987654}) || ifaces["veth1a2b3c4"] != (netCounters{rx: 100100, tx: 200200}) {
		t.Fatalf("interfaces %+v", ifaces)
	}
	for _, bad := range []string{"eth0: 1 2 3\n", "eth0: x 2 3 4 5 6 7 8 9\n", "eth0: 1 2 3 4 5 6 7 8 x\n"} {
		if _, err := parseNetDev([]byte(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestPhysicalInterfaces(t *testing.T) {
	fx := newFixture(t)
	dir := filepath.Join(fx.root, "sys", "class", "net")
	got, err := physicalInterfaces(dir)
	if err != nil || len(got) != 2 || !got["eth0"] || !got["wlan0"] {
		t.Fatalf("physical interfaces %v, %v", got, err)
	}
	// A VLAN interface has hardware behind it like its parent: it is left
	// out by its name so the frames are not counted twice.
	writeFiles(t, fx.root, map[string]string{"sys/class/net/eth0.10/device/uevent": ""})
	if got, err = physicalInterfaces(dir); err != nil || len(got) != 2 {
		t.Fatalf("with a VLAN interface: %v, %v", got, err)
	}
	if _, err := physicalInterfaces(filepath.Join(dir, "nowhere")); err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a missing /sys/class/net: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "eth0", "device")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "wlan0", "device")); err != nil {
		t.Fatal(err)
	}
	if got, err = physicalInterfaces(dir); err != nil || len(got) != 0 {
		t.Fatalf("only virtual interfaces left: %v, %v", got, err)
	}
}

func TestStaticNames(t *testing.T) {
	if got := cpuinfoModel([]byte(fixtureFiles["proc/cpuinfo"])); got != "Example CPU E4-2400 @ 2.40GHz" {
		t.Fatalf("cpu model %q", got)
	}
	// Many ARM boards have no model name line at all.
	if got := cpuinfoModel([]byte("Processor\t: AArch64 Processor rev 0 (aarch64)\nBogoMIPS\t: 48.00\n")); got != "" {
		t.Fatalf("cpu model %q, want none", got)
	}
	if got := osReleaseName([]byte(fixtureFiles["etc/os-release"])); got != "Ubuntu 24.04.1 LTS" {
		t.Fatalf("os %q", got)
	}
	if got := osReleaseName([]byte("NAME=\"Debian GNU/Linux\"\nVERSION_ID=\"12\"\n")); got != "Debian GNU/Linux 12" {
		t.Fatalf("os without PRETTY_NAME: %q", got)
	}
	if got := osReleaseName([]byte("NAME=Alpine\n")); got != "Alpine" {
		t.Fatalf("os with a NAME only: %q", got)
	}
	if got := osReleaseName([]byte("# a comment\n=oops\nPRETTY_NAME='Quote\"Inside\"'\n")); got != `Quote"Inside"` {
		t.Fatalf("os with odd lines: %q", got)
	}
}

// TestParsersTakeGarbage: whatever stands in the kernel's files, the parsers
// answer with a value or an error and never panic, and a frame stays writable
// as JSON — no NaN or infinity ever leaves them.
func TestParsersTakeGarbage(t *testing.T) {
	parsers := map[string]func([]byte) error{
		"cpu":       func(b []byte) error { _, err := parseCPUStat(b); return err },
		"load":      func(b []byte) error { _, err := parseLoadAvg(b); return err },
		"uptime":    func(b []byte) error { _, err := parseUptime(b); return err },
		"meminfo":   func(b []byte) error { _, err := parseMemInfo(b); return err },
		"diskstats": func(b []byte) error { _, err := parseDiskstats(b); return err },
		"netdev":    func(b []byte) error { _, err := parseNetDev(b); return err },
		"mounts":    func(b []byte) error { _, _, err := parseMounts(b); return err },
		"docker":    func(b []byte) error { _, err := parseDockerList(b); return err },
		"cgroup": func(b []byte) error {
			_, _, err := parseMemoryStat(string(b))
			return err
		},
	}
	inputs := [][]byte{
		nil, []byte(""), []byte("\n\n"), []byte(":"), []byte("\x00\xff\xfe"), []byte("a b c d e f g h i j k"),
		[]byte(strings.Repeat("cpu  1 2 3 4 5\n", 1000)), []byte("-1 -1 -1"), []byte("NaN Inf -Inf"),
		[]byte("NaN"), []byte("18446744073709551616"), []byte("0x10"), []byte("1e3"), []byte("١٢٣"), []byte("anon\n"),
		[]byte(`[{"Id":1}]`), []byte(`null`), []byte("anon 1\r\ninactive_file 2\r\n"),
	}
	for name, parse := range parsers {
		for _, in := range inputs {
			err := parse(in)
			if err != nil && strings.Contains(err.Error(), "%!") {
				t.Errorf("%s(%q): a malformed error %q", name, in, err)
			}
		}
	}
	for _, l := range []string{"NaN", "Inf", "+Inf", "-Inf", "1e400", "-0.5"} {
		if v, err := number(l); err == nil || v != 0 {
			t.Errorf("number(%q) = %v, %v", l, v, err)
		}
	}
	if v, err := number("0"); err != nil || v != 0 {
		t.Errorf("number(\"0\") = %v, %v", v, err)
	}
}
