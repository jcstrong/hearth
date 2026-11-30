package hoststat

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite testdata/frame.golden.json")

// TestFrameTwoTicks walks through both ticks. The first frame has everything
// but the rates, which need a second frame; the second has them too.
func TestFrameTwoTicks(t *testing.T) {
	fx := newFixture(t)
	first := fx.tick()
	if !first.Supported || first.Reason != "" {
		t.Fatalf("first frame: supported = %v, reason %q", first.Supported, first.Reason)
	}
	if first.At != frameStart || first.Hostname != "box" {
		t.Fatalf("first frame: at %v, hostname %q", first.At, first.Hostname)
	}
	if first.CPU.Cores != 4 || first.CPU.Model != "Example CPU E4-2400 @ 2.40GHz" || first.CPU.Percent != nil {
		t.Fatalf("first frame: cpu %+v", first.CPU)
	}
	if first.Memory == nil || first.Memory.Total != 16256384*1024 || first.Memory.Free != 8300000*1024 ||
		first.Memory.Used != (16256384-8300000)*1024 {
		t.Fatalf("first frame: memory %+v", first.Memory)
	}
	near(t, "first frame memory percent", first.Memory.Percent, 48.943, 0.001)
	if first.Load == nil || *first.Load != (Load{Load1: 0.52, Load5: 0.41, Load15: 0.33}) {
		t.Fatalf("first frame: load %+v", first.Load)
	}
	if first.Uptime == nil || *first.Uptime != 2015040 {
		t.Fatalf("first frame: uptime %v", first.Uptime)
	}
	if first.System != (System{OS: "Ubuntu 24.04.1 LTS", Kernel: "6.8.0-31-generic", Arch: unameArch(runtime.GOARCH)}) {
		t.Fatalf("first frame: system %+v", first.System)
	}
	wantMounts := []string{"/", "/boot", "/boot/efi", "/mnt/My Disk", "/mnt/backup", "/mnt/data", "/mnt/media", "/mnt/merged", "/var/lib"}
	var gotMounts []string
	for _, m := range first.Disks.Mounts {
		gotMounts = append(gotMounts, m.Mount)
		if m.Usage == nil {
			t.Fatalf("first frame: %s has no capacity", m.Mount)
		}
	}
	if strings.Join(gotMounts, ",") != strings.Join(wantMounts, ",") {
		t.Fatalf("first frame: mounts %q, want %q", gotMounts, wantMounts)
	}
	root := mountOf(first, "/")
	// Used + Free is below Total: the reserved blocks are in neither.
	if root.Device != "/dev/mapper/ubuntu--vg-ubuntu--lv" || root.Usage.Total != 520000000*1024 ||
		root.Usage.Used != 220000000*1024 || root.Usage.Free != 240000000*1024 {
		t.Fatalf("first frame: / is %+v", *root)
	}
	near(t, "first frame / percent", root.Usage.Percent, 47.826, 0.001)
	if space := mountOf(first, "/mnt/My Disk"); space.FSType != "ext4" || space.Device != "/dev/sdb1" {
		t.Fatalf("first frame: the escaped mount point came out as %+v", *space)
	}
	if first.Disks.Read != nil || first.Disks.Write != nil {
		t.Fatalf("first frame: disk rates %v, %v", first.Disks.Read, first.Disks.Write)
	}
	if strings.Join(first.Net.Interfaces, ",") != "eth0,wlan0" || first.Net.Rx != nil || first.Net.Tx != nil {
		t.Fatalf("first frame: net %+v", first.Net)
	}
	if first.History != nil {
		t.Fatalf("first frame: history %v", first.History)
	}
	for _, item := range []string{"cpu.percent", "cpu.core_percent", "disks.read_bps, disks.write_bps", "net.rx_bps, net.tx_bps", "processes.top"} {
		if reason := wantUnavailable(t, first, item); reason != errTwoFrames.Error() {
			t.Fatalf("first frame: %s is unavailable because %q", item, reason)
		}
	}
	if len(first.Unavailable) != 5 {
		t.Fatalf("first frame: unavailable %q", first.Unavailable)
	}
	if first.CPU.CorePercent != nil || first.Processes != nil || first.Net.History != nil {
		t.Fatalf("first frame: core shares %v, processes %+v, net history %v", first.CPU.CorePercent, first.Processes, first.Net.History)
	}
	if first.Docker == nil || first.Docker.State != DockerOK || first.Docker.Detail != "" {
		t.Fatalf("first frame: docker %+v", first.Docker)
	}

	firstContainers := first.Containers
	if firstContainers == nil || len(firstContainers.List) != 4 {
		t.Fatalf("first frame: containers %+v", firstContainers)
	}
	checkContainers(t, first)

	fx.second()
	second := fx.tick()
	if second.At != frameStart.Add(5*time.Second) {
		t.Fatalf("second frame: at %v", second.At)
	}
	if second.CPU.Percent == nil {
		t.Fatal("second frame: still no CPU share")
	}
	near(t, "second frame CPU percent", *second.CPU.Percent, 60, 1e-9)
	near(t, "second frame memory percent", second.Memory.Percent, 49.066, 0.001)
	near(t, "second frame disk read", *second.Disks.Read, 314572.8, 1e-6)
	near(t, "second frame disk write", *second.Disks.Write, 629145.6, 1e-6)
	near(t, "second frame network received", *second.Net.Rx, 1100000, 1e-6)
	near(t, "second frame network sent", *second.Net.Tx, 250000, 1e-6)
	// Each of the four processors was 60% busy, as the machine as a whole.
	if len(second.CPU.CorePercent) != 4 {
		t.Fatalf("second frame: core shares %v", second.CPU.CorePercent)
	}
	for i, share := range second.CPU.CorePercent {
		if share == nil {
			t.Fatalf("second frame: core %d has no share", i)
		}
		near(t, fmt.Sprintf("second frame core %d", i), *share, 60, 1e-9)
	}
	// The network history starts with the one interval there has been.
	if len(second.Net.History) != 1 || second.Net.History[0].At != second.At ||
		second.Net.History[0].RxBps != *second.Net.Rx || second.Net.History[0].TxBps != *second.Net.Tx {
		t.Fatalf("second frame: network history %+v", second.Net.History)
	}
	checkTop(t, second)
	if len(second.Unavailable) != 0 {
		t.Fatalf("second frame: unavailable %q", second.Unavailable)
	}
	if len(second.History) != 1 || second.History[0].At != second.At || second.History[0].CPU != *second.CPU.Percent ||
		second.History[0].Mem != second.Memory.Percent {
		t.Fatalf("second frame: history %+v", second.History)
	}
	checkContainers(t, second)

	// The second frame did not touch the first one, and Latest is the second.
	if first.CPU.Percent != nil || first.History != nil || len(first.Unavailable) != 5 {
		t.Fatalf("the first frame changed: %+v", first)
	}
	if fx.c.Latest() != second {
		t.Fatal("Latest is not the second frame")
	}
	// The daemon was asked for every container, stopped ones included.
	if uris := fx.asked(); len(uris) != 2 || uris[0] != "/containers/json?all=1" {
		t.Fatalf("the daemon was asked for %q", uris)
	}
}

// checkContainers goes through the container list of a complete frame.
func checkContainers(t *testing.T, f *Frame) {
	t.Helper()
	names := []string{}
	for _, c := range f.Containers.List {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "cache,db,web,worker" {
		t.Fatalf("containers %q, want them by name", names)
	}
	web := containerOf(f, "web")
	if web.ID != idWeb || web.Image != "nginx:1.27" || web.State != "running" || web.Status != "Up 3 days" {
		t.Fatalf("web is %+v", *web)
	}
	if web.Memory == nil || *web.Memory != (ContainerMemory{Current: 52428800, Anon: 31457280, InactiveFile: 8388608, Limit: 268435456}) {
		t.Fatalf("web memory %+v, unavailable %q", web.Memory, web.MemoryUnavailable)
	}
	db := containerOf(f, "db")
	if db.Memory == nil || db.Memory.Anon != 734003200 || db.Memory.Limit != 0 {
		t.Fatalf("db memory %+v (no limit means 0)", db.Memory)
	}
	cache := containerOf(f, "cache")
	if cache.Memory != nil || !strings.Contains(cache.MemoryUnavailable, "not running") {
		t.Fatalf("cache memory %+v, unavailable %q", cache.Memory, cache.MemoryUnavailable)
	}
	// A paused container has a cgroup the fixture does not have: the same
	// answer as a rootless daemon gets.
	worker := containerOf(f, "worker")
	if worker.Memory != nil || !strings.Contains(worker.MemoryUnavailable, "rootless Docker and cgroup v1 are not supported") {
		t.Fatalf("worker memory %+v, unavailable %q", worker.Memory, worker.MemoryUnavailable)
	}
}

// checkTop goes through the process top of the second frame of the fixture:
// most processor time first, five at most, none that was not there in both
// frames under the same name of its pid.
func checkTop(t *testing.T, f *Frame) {
	t.Helper()
	if f.Processes == nil {
		t.Fatalf("processes: %q", f.Unavailable)
	}
	want := []Process{
		{PID: 512, Name: "node (worker)", CPUPercent: 150, MemoryBytes: 102400 * 4096},
		{PID: 421, Name: "hearth", CPUPercent: 3, MemoryBytes: 40960 * 4096},
		{PID: 300, Name: "database", CPUPercent: 1.2, MemoryBytes: 204800 * 4096},
		{PID: 1, Name: "systemd", CPUPercent: 0, MemoryBytes: 2000 * 4096},
		{PID: 600, Name: "cron", CPUPercent: 0, MemoryBytes: 1500 * 4096},
	}
	if len(f.Processes.Top) != len(want) {
		t.Fatalf("top %+v, want %+v", f.Processes.Top, want)
	}
	for i, w := range want {
		g := f.Processes.Top[i]
		if g.PID != w.PID || g.Name != w.Name || g.MemoryBytes != w.MemoryBytes {
			t.Fatalf("top[%d] = %+v, want %+v", i, g, w)
		}
		near(t, fmt.Sprintf("top[%d] cpu", i), g.CPUPercent, w.CPUPercent, 1e-9)
	}
}

// TestProcessesWithoutProc: a /proc nobody may list says why in the frame
// and nothing throws. (Root reads every directory, so the test needs another
// user.)
func TestProcessesWithoutProc(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lists every directory")
	}
	fx := newFixture(t)
	fx.tick()
	proc := filepath.Join(fx.root, "proc")
	if err := os.Chmod(proc, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(proc, 0o755) })
	f := fx.tick()
	if !f.Supported || f.Processes != nil || !strings.Contains(wantUnavailable(t, f, "processes.top"), "read /proc") {
		t.Fatalf("supported %v, processes %+v, unavailable %q", f.Supported, f.Processes, f.Unavailable)
	}
}

// TestParseProcStat: the columns as the kernel writes them, and what is
// refused.
func TestParseProcStat(t *testing.T) {
	c, err := parseProcStat([]byte(procStat(421, "hearth", 1210, 805, 90, 40960)))
	if err != nil || c != (procCounters{name: "hearth", start: 90, cpu: 2015, rss: 40960}) {
		t.Fatalf("%+v, %v", c, err)
	}
	// A name with spaces and parentheses of its own: the columns are counted
	// from the last closing one.
	c, err = parseProcStat([]byte("512 (node (worker)) R 1 512 512 0 -1 4194560 100 0 0 0 9750 1000 0 0 20 0 12 0 100 1 102400 0\n"))
	if err != nil || c.name != "node (worker)" || c.cpu != 10750 || c.start != 100 || c.rss != 102400 {
		t.Fatalf("%+v, %v", c, err)
	}
	for _, bad := range []string{"", "421 hearth S 0", "x (hearth) S 0", "(hearth) S 0", "421 (hearth) S 0 0"} {
		if _, err := parseProcStat([]byte(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// TestProcessTopIsCut: only the busiest TopProcesses are kept, in a fixed
// order where the processor time is equal (the larger process, then the
// lower pid).
func TestProcessTopIsCut(t *testing.T) {
	fx := newFixture(t)
	fx.tick()
	fx.c.page = 100
	// Ten processes that all took exactly as much (10 ticks in 5 s: 2% of a
	// processor): the top is five, by size and pid.
	files := map[string]string{}
	for i := 1; i <= 10; i++ {
		files[fmt.Sprintf("proc/%d/stat", i)] = procStat(i, fmt.Sprintf("same%d", i), 100, 100, 5, 300)
	}
	writeFiles(t, fx.root, files)
	fx.tick()
	for i := 1; i <= 10; i++ {
		files[fmt.Sprintf("proc/%d/stat", i)] = procStat(i, fmt.Sprintf("same%d", i), 110, 100, 5, uint64(300+i%3))
	}
	writeFiles(t, fx.root, files)
	f := fx.tick()
	want := []int{2, 5, 8, 1, 4} // rss 302: 2,5,8; 301: 1,4,7,10; 300: 3,6,9
	if len(f.Processes.Top) != TopProcesses {
		t.Fatalf("top %+v", f.Processes.Top)
	}
	for i, p := range f.Processes.Top {
		if p.PID != want[i] || p.CPUPercent != 2 || p.MemoryBytes != uint64(300+p.PID%3)*100 {
			t.Fatalf("top[%d] = %+v, want pid %d", i, p, want[i])
		}
	}
}

// TestCoreShares: a processor that was idle the whole interval is 0, one
// whose counters went backwards has no share, and a changed number of
// processors leaves the shares out of one frame.
func TestCoreShares(t *testing.T) {
	fx := newFixture(t)
	// A /proc/stat of the given processor lines, each without its cpuN name,
	// with the machine's line as their sum.
	stat := func(cores ...string) string {
		var sum [10]uint64
		var lines string
		for i, l := range cores {
			for j, s := range strings.Fields(l) {
				n, _ := strconv.ParseUint(s, 10, 64)
				sum[j] += n
			}
			lines += fmt.Sprintf("cpu%d %s\n", i, l)
		}
		return fmt.Sprintf("cpu  %d %d %d %d %d %d %d %d %d %d\n%s", sum[0], sum[1], sum[2], sum[3], sum[4], sum[5], sum[6], sum[7], sum[8], sum[9], lines)
	}
	idle := "100 0 0 100 0 0 0 0 0 0"
	writeFiles(t, fx.root, map[string]string{"proc/stat": stat(idle, idle, idle, idle)})
	fx.tick()
	writeFiles(t, fx.root, map[string]string{"proc/stat": stat(
		"300 0 150 100 0 0 0 0 0 0", // all of the 350 new ticks busy
		idle,                        // did not move: idle
		"10 0 0 10 0 0 0 0 0 0",     // started over
		"100 0 0 300 0 0 0 0 0 0")}) // idle only
	f := fx.tick()
	wantAvailable(t, f, "cpu.core_percent")
	if len(f.CPU.CorePercent) != 4 || f.CPU.CorePercent[0] == nil || f.CPU.CorePercent[1] == nil || f.CPU.CorePercent[2] != nil || f.CPU.CorePercent[3] == nil {
		t.Fatalf("core shares %v", f.CPU.CorePercent)
	}
	near(t, "busy core", *f.CPU.CorePercent[0], 100, 1e-9)
	near(t, "idle core", *f.CPU.CorePercent[1], 0, 1e-9)
	near(t, "idle-only core", *f.CPU.CorePercent[3], 0, 1e-9)

	// A processor went away between the frames.
	writeFiles(t, fx.root, map[string]string{"proc/stat": stat("900 0 150 100 0 0 0 0 0 0", "100 0 0 600 0 0 0 0 0 0", "10 0 0 10 0 0 0 0 0 0")})
	f = fx.tick()
	if f.CPU.CorePercent != nil || !strings.Contains(wantUnavailable(t, f, "cpu.core_percent"), "number of processors") {
		t.Fatalf("core shares %v, unavailable %q", f.CPU.CorePercent, f.Unavailable)
	}
	if f.CPU.Percent == nil {
		t.Fatal("the machine as a whole lost its share over one processor")
	}
}

// TestNetHistory: one point a minute, the average of the frames of that
// minute; the last point is the minute in progress; an hour is kept.
func TestNetHistory(t *testing.T) {
	fx := newFixture(t)
	// The clock jumps as the test wants; the fixture's tables moved 5 s worth.
	at := frameStart.Add(50 * time.Second) // 12:00:50
	fx.c.now = func() time.Time { return at }
	if f := fx.tick(); f.Net.History != nil {
		t.Fatalf("history without a rate: %+v", f.Net.History)
	}
	fx.second()
	at = frameStart.Add(55 * time.Second) // 12:00:55: 1.1 MB/s in, 250 kB/s out, for 5 s
	f := fx.tick()
	// From here the interfaces do not move: 0 B/s.
	at = frameStart.Add(60 * time.Second) // 12:01:00: the first minute is complete
	f = fx.tick()
	if len(f.Net.History) != 1 || f.Net.History[0].At != at || f.Net.History[0].RxBps != 550000 || f.Net.History[0].TxBps != 125000 {
		t.Fatalf("history at the minute's end: %+v", f.Net.History)
	}
	at = frameStart.Add(65 * time.Second) // 12:01:05: a second minute begins
	f = fx.tick()
	if len(f.Net.History) != 2 || f.Net.History[0].At != frameStart.Add(60*time.Second) || f.Net.History[0].RxBps != 550000 ||
		f.Net.History[1].At != at || f.Net.History[1].RxBps != 0 || f.Net.History[1].TxBps != 0 {
		t.Fatalf("history with the minute in progress: %+v", f.Net.History)
	}
	// An older frame keeps the history it had.
	older := f
	at = frameStart.Add(125 * time.Second)
	fx.tick()
	if len(older.Net.History) != 2 {
		t.Fatal("an older frame's history changed")
	}
	// An hour of frames a minute apart: the last 60 minutes stay.
	for i := 0; i < 70; i++ {
		at = at.Add(time.Minute)
		f = fx.tick()
	}
	if len(f.Net.History) != 60 {
		t.Fatalf("history holds %d points, want 60", len(f.Net.History))
	}
	// Every point but the last is dated at the end of its minute, a minute
	// apart; the last is dated at the frame, five seconds into its minute.
	for i, p := range f.Net.History[:58] {
		if p.At != f.Net.History[i+1].At.Add(-time.Minute) {
			t.Fatalf("point %d is at %v, point %d at %v", i, p.At, i+1, f.Net.History[i+1].At)
		}
	}
	if f.Net.History[58].At != at.Add(-5*time.Second) {
		t.Fatalf("the point before the last is at %v, want %v", f.Net.History[58].At, at.Add(-5*time.Second))
	}
	if last := f.Net.History[59]; last.At != at || last.RxBps != 0 || last.TxBps != 0 {
		t.Fatalf("the last point: %+v, want it at %v", last, at)
	}
	// A frame without a rate adds nothing: its interval is nobody's minute.
	if err := os.Remove(filepath.Join(fx.root, "proc", "net", "dev")); err != nil {
		t.Fatal(err)
	}
	at = at.Add(time.Minute)
	f = fx.tick()
	if f.Net.Rx != nil || len(f.Net.History) != 60 || f.Net.History[59].At != at.Add(-time.Minute) {
		t.Fatalf("a frame without a rate changed the history: %v, %+v", f.Net.Rx, f.Net.History[59])
	}
}

// TestDockerState: the frame says with a code why there is no container list.
func TestDockerState(t *testing.T) {
	cases := []struct {
		name  string
		sock  func(t *testing.T) string
		state string
	}{
		{"missing", func(t *testing.T) string { return filepath.Join(t.TempDir(), "nowhere.sock") }, DockerMissing},
		{"down", func(t *testing.T) string { return staleSocket(t, filepath.Join(t.TempDir(), "stale.sock")) }, DockerDown},
		{"denied", func(t *testing.T) string { return serveDocker(t, 403, `{"message":"permission denied"}`).sock }, DockerDenied},
		{"error", func(t *testing.T) string { return serveDocker(t, 500, "").sock }, DockerError},
		{"ok", func(t *testing.T) string { return serveDocker(t, 200, "[]").sock }, DockerOK},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fx := newFixture(t)
			fx.c.DockerSocket = c.sock(t)
			f := fx.tick()
			if f.Docker == nil || f.Docker.State != c.state {
				t.Fatalf("docker %+v, want state %s", f.Docker, c.state)
			}
			if c.state == DockerOK {
				if f.Containers == nil || f.Docker.Detail != "" {
					t.Fatalf("containers %+v, docker %+v", f.Containers, f.Docker)
				}
				return
			}
			if f.Containers != nil || f.Docker.Detail == "" || !strings.Contains(f.Docker.Detail, wantUnavailable(t, f, "containers")) {
				t.Fatalf("containers %+v, docker %+v, unavailable %q", f.Containers, f.Docker, f.Unavailable)
			}
		})
	}
}

// TestSampleIsOneFrame: Sample answers with a frame of the real machine,
// without a collector left running.
func TestSampleIsOneFrame(t *testing.T) {
	f := Sample(context.Background())
	if runtime.GOOS == "linux" {
		if !f.Supported || f.Memory == nil {
			t.Fatalf("a Linux machine: %+v", f)
		}
	} else if f.Supported || f.Docker != nil || f.Processes != nil {
		t.Fatalf("anywhere else: %+v", f)
	}
}

// TestFrameGoldenJSON pins the JSON of a complete frame: the pages and the
// endpoint are written against these names. After a change to the frame's
// fields run with -update and read the diff.
func TestFrameGoldenJSON(t *testing.T) {
	fx := newFixture(t)
	fx.tick()
	fx.second()
	f := fx.tick()
	same := *f // the architecture differs between machines; it has its own test
	same.System.Arch = ""
	got, err := json.MarshalIndent(&same, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "frame.golden.json")
	if *update {
		if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, bytes.TrimRight(want, "\n")) {
		t.Fatalf("the frame's JSON changed; got:\n%s", got)
	}
}

// TestFrameDegraded takes frames from a machine where most tables are
// missing: every item that can be read is there, and every other one has a
// reason. Nothing throws.
func TestFrameDegraded(t *testing.T) {
	fx := newFixture(t)
	remove := func(names ...string) {
		t.Helper()
		for _, n := range names {
			if err := os.RemoveAll(filepath.Join(fx.root, filepath.FromSlash(n))); err != nil {
				t.Fatal(err)
			}
		}
	}
	remove("proc/stat", "proc/loadavg", "proc/uptime", "proc/net/dev", "etc/os-release",
		"proc/cpuinfo", "proc/device-tree", "sys/class/net",
		"sys/fs/cgroup/system.slice/docker-"+idWeb+".scope")
	fx.tick()
	// One mount's statfs is refused on the second frame.
	inner := fx.c.statfs
	fx.c.statfs = func(path string) (fsStats, error) {
		if path == "/mnt/media" {
			return fsStats{}, os.ErrPermission
		}
		return inner(path)
	}
	// Five seconds on, only the tables that are still there have moved.
	writeFiles(t, fx.root, map[string]string{"proc/meminfo": fixtureTick2["proc/meminfo"], "proc/diskstats": fixtureTick2["proc/diskstats"]})
	f := fx.tick()
	if !f.Supported {
		t.Fatalf("a machine with missing tables is still supported: %+v", f)
	}
	if f.CPU.Cores != runtime.NumCPU() || f.CPU.Model != "" || f.CPU.Percent != nil {
		t.Fatalf("cpu %+v", f.CPU)
	}
	if f.Memory == nil || f.Uptime != nil || f.Load != nil || f.Hostname != "box" || f.System.OS != "" ||
		f.System.Kernel != "6.8.0-31-generic" {
		t.Fatalf("memory %v, uptime %v, load %v, hostname %q, system %+v", f.Memory, f.Uptime, f.Load, f.Hostname, f.System)
	}
	if len(f.Disks.Mounts) != 9 || mountOf(f, "/").Usage == nil {
		t.Fatalf("mounts: the table is still listed with capacities: %+v", f.Disks.Mounts)
	}
	if mountOf(f, "/mnt/media").Usage != nil || !strings.Contains(wantUnavailable(t, f, "disks.mounts[/mnt/media].usage"), "permission denied") {
		t.Fatal("a mount statfs refuses still got a capacity")
	}
	if f.Disks.Read == nil || f.Disks.Write == nil {
		t.Fatalf("disk rates %v", f.Disks.Read)
	}
	near(t, "degraded frame disk read", *f.Disks.Read, 314572.8, 1e-6)
	near(t, "degraded frame disk write", *f.Disks.Write, 629145.6, 1e-6)
	if f.Net.Rx != nil || f.Net.Tx != nil || len(f.Net.Interfaces) != 0 {
		t.Fatalf("network rates without /sys/class/net: %+v", f.Net)
	}
	for _, item := range []string{"cpu.percent", "cpu.model", "load", "uptime_sec", "system.os", "net.rx_bps, net.tx_bps"} {
		wantUnavailable(t, f, item)
	}
	wantAvailable(t, f, "disks.read_bps, disks.write_bps")
	wantAvailable(t, f, "memory")
	if f.History != nil {
		t.Fatalf("history without a CPU share: %v", f.History)
	}
	if f.Containers == nil {
		t.Fatalf("containers: %q", f.Unavailable)
	}
	if web := containerOf(f, "web"); web.Memory != nil || !strings.Contains(web.MemoryUnavailable, "rootless Docker") {
		t.Fatalf("web memory %+v, unavailable %q", web.Memory, web.MemoryUnavailable)
	}
	if db := containerOf(f, "db"); db.Memory == nil {
		t.Fatalf("db lost its memory although its cgroup is there: %q", db.MemoryUnavailable)
	}
	if uris := fx.asked(); len(uris) != 2 {
		t.Fatalf("the daemon was asked %d times", len(uris))
	}
	// The frame is still a frame others can be written as JSON.
	if _, err := json.Marshal(f); err != nil {
		t.Fatalf("the degraded frame cannot be written as JSON: %v", err)
	}
}

// TestFrameWithoutDocker keeps the containers out of the frame and says why,
// on a machine whose daemon has no socket.
func TestFrameWithoutDocker(t *testing.T) {
	fx := newFixture(t)
	fx.c.DockerSocket = filepath.Join(fx.root, "nope.sock")
	f := fx.tick()
	if f.Containers != nil || !strings.Contains(wantUnavailable(t, f, "containers"), errNoDocker.Error()) {
		t.Fatalf("containers %+v, unavailable %q", f.Containers, f.Unavailable)
	}
}

// TestRatesNeedTimeBetweenFrames: two frames on the same instant have no
// rates.
func TestRatesNeedTimeBetweenFrames(t *testing.T) {
	fx := newFixture(t)
	fx.c.now = func() time.Time { return frameStart }
	fx.tick()
	fx.second()
	f := fx.tick()
	for _, item := range []string{"cpu.percent", "disks.read_bps, disks.write_bps", "net.rx_bps, net.tx_bps"} {
		if reason := wantUnavailable(t, f, item); reason != errNoTime.Error() {
			t.Fatalf("%s is unavailable because %q", item, reason)
		}
	}
	if f.CPU.Percent != nil || f.Disks.Read != nil || f.Net.Rx != nil || f.History != nil {
		t.Fatalf("rates without time: cpu %v, disks %v, net %v, history %v", f.CPU.Percent, f.Disks.Read, f.Net.Rx, f.History)
	}
}

// TestCountersGoingBackwards: a counter that started over counts as nothing,
// and a CPU line that went backwards is not a share.
func TestCountersGoingBackwards(t *testing.T) {
	fx := newFixture(t)
	fx.tick()
	back := map[string]string{
		"proc/stat":      "cpu  100 0 100 1000 0 0 0 0 0 0\ncpu0 50 0 50 500 0 0 0 0 0 0\n",
		"proc/diskstats": "   8       0 sda 1 0 10 0 1 0 10 0 0 0 0 0 0 0 0 0\n",
		"proc/net/dev":   "  eth0: 5 1 0 0 0 0 0 0 7 1 0 0 0 0 0 0\n",
	}
	writeFiles(t, fx.root, back)
	f := fx.tick()
	wantUnavailable(t, f, "cpu.percent")
	if f.CPU.Percent != nil {
		t.Fatalf("CPU share from counters that went backwards: %v", *f.CPU.Percent)
	}
	if f.Disks.Read == nil || *f.Disks.Read != 0 || *f.Disks.Write != 0 || *f.Net.Rx != 0 || *f.Net.Tx != 0 {
		t.Fatalf("rates from counters that started over: disks %v/%v, net %v/%v", f.Disks.Read, f.Disks.Write, f.Net.Rx, f.Net.Tx)
	}
}

// TestHistoryKeepsTheLastFrames: the curve holds HistoryLen frames, oldest
// first, and an older frame keeps the curve it had.
func TestHistoryKeepsTheLastFrames(t *testing.T) {
	fx := newFixture(t)
	fx.c.HistoryLen = 3
	if first := fx.tick(); first.History != nil {
		t.Fatalf("the first frame already has a curve: %v", first.History)
	}
	var frames []*Frame
	for i := 0; i < 5; i++ {
		fx.advance()
		frames = append(frames, fx.tick())
	}
	last := frames[len(frames)-1]
	if len(last.History) != 3 {
		t.Fatalf("the curve holds %d frames, want 3: %+v", len(last.History), last.History)
	}
	for i, p := range last.History {
		want := frameStart.Add(time.Duration(15+i*5) * time.Second)
		if p.At != want || p.CPU != 60 {
			t.Fatalf("curve point %d is %+v, want %v at 60%%", i, p, want)
		}
	}
	if len(frames[0].History) != 1 || frames[0].History[0].At != frameStart.Add(5*time.Second) {
		t.Fatalf("an older frame's curve changed: %+v", frames[0].History)
	}
}

// TestRunTakesFramesUntilCancelled drives the real loop with a tiny interval.
func TestRunTakesFramesUntilCancelled(t *testing.T) {
	fx := newFixture(t)
	fx.c.Interval = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fx.c.Run(ctx)
	}()
	waitFor(t, 5*time.Second, func() bool { return fx.c.Latest() != nil })
	first := fx.c.Latest()
	if !first.Supported || first.CPU.Percent != nil {
		t.Fatalf("the first frame is not taken at once: %+v", first)
	}
	// The next frame has rates (the machine did not move, so they are 0):
	// the loop keeps taking frames.
	waitFor(t, 5*time.Second, func() bool {
		f := fx.c.Latest()
		return f != nil && f != first && f.Disks.Read != nil
	})
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return once ctx was done")
	}
	frozen := fx.c.Latest()
	time.Sleep(40 * time.Millisecond)
	if fx.c.Latest() != frozen {
		t.Fatal("frames were still taken after ctx was done")
	}
}

// TestUnsupportedOffLinux: anywhere but Linux the real machine answers with
// a frame that says so and holds nothing else — also from a zero Collector.
func TestUnsupportedOffLinux(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("the real machine is supported on Linux; real_linux_test.go reads it")
	}
	c := &Collector{}
	f := c.step(context.Background())
	if f.Supported || !strings.Contains(f.Reason, runtime.GOOS) {
		t.Fatalf("frame: supported %v, reason %q", f.Supported, f.Reason)
	}
	if f.CPU.Cores != 0 || f.CPU.Model != "" || f.CPU.Percent != nil || f.CPU.CorePercent != nil ||
		f.Memory != nil || f.Load != nil || f.Uptime != nil || f.Hostname != "" ||
		f.System != (System{}) || f.Disks.Mounts == nil || len(f.Disks.Mounts) != 0 || f.Net.History != nil ||
		f.Net.Interfaces == nil || len(f.Net.Interfaces) != 0 || f.Processes != nil || f.Containers != nil || f.Docker != nil ||
		f.History != nil || len(f.Unavailable) != 0 {
		t.Fatalf("an unsupported frame holds more than the reason: %+v", f)
	}
	if c.Latest() != f {
		t.Fatal("Latest is not the frame")
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"supported":false`) {
		t.Fatalf("JSON: %s", b)
	}
}

// near fails when got is further than tol from want.
func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

// waitFor polls cond until it holds, and fails the test when it does not in
// time.
func waitFor(t *testing.T, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("the condition did not hold in time")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// TestStatfsHungOnOneMount: a statfs call that never returns costs that one
// mount its capacity for as long as it hangs, and nothing else.
func TestStatfsHungOnOneMount(t *testing.T) {
	fx := newFixture(t)
	release := make(chan struct{})
	var calls atomic.Int32
	inner := fx.c.statfs
	fx.c.statfs = func(path string) (fsStats, error) {
		if path == "/mnt/media" {
			calls.Add(1)
			<-release
		}
		return inner(path)
	}
	fx.c.StatfsTimeout = 20 * time.Millisecond

	began := time.Now()
	first := fx.tick()
	if time.Since(began) > 2*time.Second {
		t.Fatalf("the frame waited %v on one mount", time.Since(began))
	}
	if mountOf(first, "/mnt/media").Usage != nil {
		t.Fatal("the hung mount got a capacity")
	}
	if reason := wantUnavailable(t, first, "disks.mounts[/mnt/media].usage"); reason != errStatfsSlow.Error() {
		t.Fatalf("first frame: the hung mount is unavailable because %q", reason)
	}
	if mountOf(first, "/").Usage == nil {
		t.Fatal("the hung mount cost another mount its capacity")
	}

	// The call is still hanging: the next frame does not start a second one
	// and still reads the other mounts.
	fx.later()
	second := fx.tick()
	if calls.Load() != 1 {
		t.Fatalf("statfs was called %d times for the hung mount while the first call was still running", calls.Load())
	}
	if reason := wantUnavailable(t, second, "disks.mounts[/mnt/media].usage"); reason != errStatfsBusy.Error() {
		t.Fatalf("second frame: the hung mount is unavailable because %q", reason)
	}
	if mountOf(second, "/").Usage == nil {
		t.Fatal("the second frame lost the other mounts' capacities")
	}

	// Once it returns the mount is asked again.
	close(release)
	waitFor(t, 5*time.Second, func() bool { return !fx.c.probes["/mnt/media"].inflight.Load() })
	third := fx.tick()
	if mountOf(third, "/mnt/media").Usage == nil || calls.Load() != 2 {
		t.Fatalf("the mount was not asked again after the call returned: %+v, %d calls", mountOf(third, "/mnt/media"), calls.Load())
	}
}

// TestUnameArch: the architecture goes out under the name uname -m prints.
func TestUnameArch(t *testing.T) {
	for goarch, want := range map[string]string{"amd64": "x86_64", "arm64": "aarch64", "386": "i686", "riscv64": "riscv64"} {
		if got := unameArch(goarch); got != want {
			t.Errorf("unameArch(%s) = %q, want %q", goarch, got, want)
		}
	}
}
