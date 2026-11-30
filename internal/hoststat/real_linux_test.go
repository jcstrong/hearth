//go:build linux

package hoststat

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestRealHost samples the machine the test runs on. It is opt-in because it
// reads the real /proc, /sys and Docker socket:
//
//	HEARTH_HOSTSTAT_REAL=1 go test ./internal/hoststat -run TestRealHost -v
//
// It only checks what has to hold on any Linux. The point is the frame it
// prints, which is to be compared with what the machine itself says — free,
// df, nproc, /proc/loadavg, docker ps, /sys/fs/cgroup.
func TestRealHost(t *testing.T) {
	if os.Getenv("HEARTH_HOSTSTAT_REAL") == "" {
		t.Skip("reads the real machine: set HEARTH_HOSTSTAT_REAL=1")
	}
	c := NewCollector()
	if first := c.step(context.Background()); first.CPU.Percent != nil {
		t.Fatalf("the first frame already has a CPU share: %+v", first)
	}
	time.Sleep(DefaultInterval)
	f := c.step(context.Background())
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("frame:\n%s", b)

	if !f.Supported {
		t.Fatalf("a Linux machine is not supported: %s", f.Reason)
	}
	if f.CPU.Percent == nil || *f.CPU.Percent < 0 || *f.CPU.Percent > 100 {
		t.Fatalf("CPU: %+v", f.CPU)
	}
	if f.CPU.Cores < 1 || f.CPU.CorePercent == nil || len(f.CPU.CorePercent) != f.CPU.Cores {
		t.Fatalf("processors: %+v", f.CPU)
	}
	for i, s := range f.CPU.CorePercent {
		if s != nil && (*s < 0 || *s > 100) {
			t.Fatalf("processor %d: %v", i, *s)
		}
	}
	if f.Memory == nil || f.Memory.Total == 0 || f.Memory.Used+f.Memory.Free != f.Memory.Total ||
		f.Memory.Percent < 0 || f.Memory.Percent > 100 {
		t.Fatalf("memory: %+v", f.Memory)
	}
	if f.Uptime == nil || *f.Uptime == 0 || f.Load == nil {
		t.Fatalf("uptime %v, load %v", f.Uptime, f.Load)
	}
	if f.System.OS == "" || f.System.Kernel == "" || f.Hostname == "" {
		t.Fatalf("system %+v, hostname %q", f.System, f.Hostname)
	}
	for i := range f.Disks.Mounts {
		if u := f.Disks.Mounts[i].Usage; u != nil && (u.Used > u.Total || u.Free > u.Total || u.Percent < 0 || u.Percent > 100) {
			t.Fatalf("%s: %+v", f.Disks.Mounts[i].Mount, u)
		}
	}
	for rate, v := range map[string]*float64{"disk read": f.Disks.Read, "disk write": f.Disks.Write, "network in": f.Net.Rx, "network out": f.Net.Tx} {
		if v != nil && *v < 0 {
			t.Fatalf("%s rate is negative: %v", rate, *v)
		}
	}
	if f.Containers != nil {
		for _, c := range f.Containers.List {
			if c.Memory != nil && c.Memory.Current < c.Memory.Anon {
				t.Fatalf("%s: memory.current is below anon: %+v", c.Name, c.Memory)
			}
		}
	}
	if f.Docker == nil || (f.Containers == nil) != (f.Docker.State != DockerOK) {
		t.Fatalf("docker %+v, containers %+v", f.Docker, f.Containers)
	}
	// Any machine has a process in both frames, and the top never holds a
	// process with no memory at all before one with some.
	if f.Processes == nil || len(f.Processes.Top) == 0 || len(f.Processes.Top) > TopProcesses {
		t.Fatalf("processes: %+v, unavailable %q", f.Processes, f.Unavailable)
	}
	for i, p := range f.Processes.Top {
		if p.PID <= 0 || p.Name == "" || p.CPUPercent < 0 {
			t.Fatalf("process %d: %+v", i, p)
		}
	}
	if f.Net.Rx != nil && len(f.Net.History) != 1 {
		t.Fatalf("network history: %+v", f.Net.History)
	}
	if len(f.History) != 1 {
		t.Fatalf("history: %+v", f.History)
	}
}
