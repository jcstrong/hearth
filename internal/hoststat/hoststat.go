// Package hoststat reads the state of the machine Hearth runs on — CPU,
// memory, load, disks, network and Docker containers — from the kernel's own
// files and the Docker socket, with nothing but the standard library.
//
// A Collector takes a frame every few seconds and keeps the latest one, so a
// request only reads memory. Nothing fails as a whole: off Linux the frame
// says so, and every item that cannot be read is left out of the frame with
// its reason in Frame.Unavailable.
package hoststat

import (
	"context"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Defaults of a Collector.
const (
	DefaultInterval = 5 * time.Second
	DefaultHistory  = 60 // frames: five minutes at DefaultInterval
)

// Frame is one sample of the machine. A frame is never changed after the
// Collector published it, so the same pointer can be read by any number of
// requests. In JSON a missing field means the item is unavailable, and
// Unavailable says why.
type Frame struct {
	At          time.Time   `json:"at"`               // when the frame was taken
	Supported   bool        `json:"supported"`        // false: this is not a Linux machine
	Reason      string      `json:"reason,omitempty"` // why it is not supported
	Hostname    string      `json:"hostname,omitempty"`
	CPU         CPU         `json:"cpu"`
	Memory      *Usage      `json:"memory,omitempty"`
	Load        *Load       `json:"load,omitempty"`
	Uptime      *uint64     `json:"uptime_sec,omitempty"`
	System      System      `json:"system"`
	Disks       Disks       `json:"disks"`
	Net         Net         `json:"net"`
	Processes   *Processes  `json:"processes,omitempty"`
	Containers  *Containers `json:"containers,omitempty"`
	Docker      *Docker     `json:"docker,omitempty"`
	History     []Point     `json:"history,omitempty"` // oldest first
	Unavailable []string    `json:"unavailable,omitempty"`
}

// CPU is how busy the processors are and what they are.
type CPU struct {
	Cores   int      `json:"cores"` // logical CPUs, 0 when unknown
	Model   string   `json:"model,omitempty"`
	Percent *float64 `json:"percent,omitempty"` // busy share since the previous frame, 0–100
	// CorePercent is the busy share of each logical CPU since the previous
	// frame, in the order /proc/stat lists them. A core that did not tick at
	// all (offline) is null. Absent whenever Percent is.
	CorePercent []*float64 `json:"core_percent,omitempty"`
}

// Usage is how full a capacity is. Percent is Used over Used + Free, the
// share df prints: a filesystem that reserves blocks for root has a Free that
// does not bring Used + Free up to Total.
type Usage struct {
	Total   uint64  `json:"total"`   // bytes
	Used    uint64  `json:"used"`    // bytes
	Free    uint64  `json:"free"`    // bytes
	Percent float64 `json:"percent"` // 0–100
}

// Load is the run queue length averaged over one, five and fifteen minutes.
type Load struct {
	Load1  float64 `json:"load1"`
	Load5  float64 `json:"load5"`
	Load15 float64 `json:"load15"`
}

// System names the software the machine runs.
type System struct {
	OS     string `json:"os,omitempty"`     // /etc/os-release, e.g. "Ubuntu 24.04.1 LTS"
	Kernel string `json:"kernel,omitempty"` // kernel release, as uname -r prints it
	Arch   string `json:"arch,omitempty"`   // as uname -m prints it: x86_64, aarch64, …
}

// Disks is every real filesystem and the throughput of all disks added up.
type Disks struct {
	Mounts []Disk   `json:"mounts"`             // by mount point
	Read   *float64 `json:"read_bps,omitempty"` // bytes per second
	Write  *float64 `json:"write_bps,omitempty"`
}

// Disk is one mounted filesystem.
type Disk struct {
	Mount  string `json:"mount"`
	Device string `json:"device"`
	FSType string `json:"fstype"`
	Usage  *Usage `json:"usage,omitempty"` // nil when statfs could not answer
}

// Net is the throughput of the physical network interfaces added up.
type Net struct {
	Interfaces []string `json:"interfaces"`       // the ones that were added up
	Rx         *float64 `json:"rx_bps,omitempty"` // bytes per second
	Tx         *float64 `json:"tx_bps,omitempty"`
	// History is the last hour in one point a minute, oldest first; each
	// point is the average of its minute. The last one is the minute in
	// progress, at the frame's own time. Absent until there is a rate.
	History []NetPoint `json:"history,omitempty"`
}

// NetPoint is one minute of the network history.
type NetPoint struct {
	At    time.Time `json:"at"`
	RxBps float64   `json:"rx_bps"` // bytes per second
	TxBps float64   `json:"tx_bps"`
}

// Processes is what the processes of the machine were doing since the
// previous frame. Absent in the first frame: a share needs two.
type Processes struct {
	Top []Process `json:"top"` // at most TopProcesses, most CPU first
}

// TopProcesses is how many processes the frame ranks.
const TopProcesses = 5

// Process is one of the busiest processes.
type Process struct {
	PID         int     `json:"pid"`
	Name        string  `json:"name"`        // the kernel's comm, 15 characters at most
	CPUPercent  float64 `json:"cpu_percent"` // 100 is one logical CPU busy; more threads can go over
	MemoryBytes uint64  `json:"memory_bytes"`
}

// Docker is how the daemon of this machine stands: ok with its container
// list in the frame, or the reason there is none.
type Docker struct {
	State  string `json:"state"`            // ok | missing | denied | down | error
	Detail string `json:"detail,omitempty"` // why, in words, when the state is not ok
}

// Missing lists what the frame could not read, each as "item: reason". Two
// kinds are not missing: the rates that only wait for the next frame, and the
// container list, which a machine without Docker simply has not (Docker's
// state says which).
func (f *Frame) Missing() []string {
	var out []string
	for _, u := range f.Unavailable {
		if strings.HasSuffix(u, ": "+errTwoFrames.Error()) || strings.HasPrefix(u, "containers: ") {
			continue
		}
		out = append(out, u)
	}
	return out
}

// The states of Docker in a frame.
const (
	DockerOK      = "ok"
	DockerMissing = "missing" // no socket: Docker is not installed here
	DockerDenied  = "denied"  // the socket is there, but this user may not use it
	DockerDown    = "down"    // the socket is there, but nothing answers on it
	DockerError   = "error"   // the daemon answered something that is not a container list
)

// Containers is every container the Docker daemon knows, stopped ones
// included, by name.
type Containers struct {
	List []Container `json:"list"`
}

// Container is one Docker container.
type Container struct {
	ID                string           `json:"id"` // the daemon's full 64-digit id
	Name              string           `json:"name"`
	Image             string           `json:"image,omitempty"`
	State             string           `json:"state"`            // created, running, paused, exited, …
	Status            string           `json:"status,omitempty"` // the daemon's wording, e.g. "Up 3 days"
	Memory            *ContainerMemory `json:"memory,omitempty"`
	MemoryUnavailable string           `json:"memory_unavailable,omitempty"`
}

// ContainerMemory is what cgroup v2 counts for one container.
type ContainerMemory struct {
	Current      uint64 `json:"current"`       // memory.current: everything charged to the container
	Anon         uint64 `json:"anon"`          // memory.stat anon: the container's own anonymous pages
	InactiveFile uint64 `json:"inactive_file"` // memory.stat inactive_file
	Limit        uint64 `json:"limit"`         // memory.max, 0 when there is none
}

// Point is one frame of the short history a curve is drawn from.
type Point struct {
	At  time.Time `json:"at"`
	CPU float64   `json:"cpu"` // percent
	Mem float64   `json:"mem"` // percent
}

// Collector takes a frame every Interval and keeps the latest one. The zero
// value works with the defaults; NewCollector is the plain way to get one.
type Collector struct {
	// Interval is the time between two frames (0 → DefaultInterval).
	Interval time.Duration
	// HistoryLen is how many frames the curve keeps (0 → DefaultHistory).
	HistoryLen int
	// StatfsTimeout is how long a frame waits for the disk capacities
	// (0 → two seconds). A hung network mount must not hold up the rest.
	StatfsTimeout time.Duration
	// Root is the directory the absolute paths are read under ("" → the real
	// filesystem). Tests point it at a copy of the kernel's files.
	Root string
	// DockerSocket is the daemon's socket ("" → HEARTH_DOCKER_SOCKET, else
	// /var/run/docker.sock).
	DockerSocket string

	now      func() time.Time
	hostname func() (string, error)
	statfs   func(string) (fsStats, error)
	// page is the memory page in bytes; 0 → the machine's own.
	page int

	mu     sync.Mutex
	latest *Frame

	// The fields below belong to the goroutine that takes the frames.
	prev    *counters
	history []Point
	netHist netHistory
	probes  map[string]*mountProbe // mount point → whether its statfs is running
	static  staticFacts
}

// NewCollector builds a collector with the defaults; the exported fields may
// be changed before Run.
func NewCollector() *Collector {
	return &Collector{now: time.Now, hostname: os.Hostname, statfs: statfsDefault}
}

// Run takes the first frame at once and another on every Interval until ctx
// is done. It is meant for a goroutine of its own.
func (c *Collector) Run(ctx context.Context) {
	c.step(ctx)
	t := time.NewTicker(c.interval())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.step(ctx)
		}
	}
}

// Sample takes one frame of the machine right now and returns it without a
// collector running on: for a command that looks once. The rates that need
// two frames (the CPU share, the disk and network throughput, the processes)
// are not in it.
func Sample(ctx context.Context) *Frame {
	c := NewCollector()
	return c.step(ctx)
}

// Latest returns the newest frame, or nil before the first one.
func (c *Collector) Latest() *Frame {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.latest
}

func (c *Collector) publish(f *Frame) {
	c.mu.Lock()
	c.latest = f
	c.mu.Unlock()
}

func (c *Collector) interval() time.Duration {
	if c.Interval > 0 {
		return c.Interval
	}
	return DefaultInterval
}

func (c *Collector) historyLen() int {
	if c.HistoryLen > 0 {
		return c.HistoryLen
	}
	return DefaultHistory
}

func (c *Collector) statfsTimeout() time.Duration {
	if c.StatfsTimeout > 0 {
		return c.StatfsTimeout
	}
	return DefaultStatfsTimeout
}

// pageSize is how many bytes a page of memory holds, the unit /proc counts
// a process's resident memory in.
func (c *Collector) pageSize() int {
	if c.page == 0 {
		return syscall.Getpagesize()
	}
	return c.page
}
