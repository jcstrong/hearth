package service

import (
	"context"
	"io/fs"
	"strings"
	"sync"
	"time"

	"github.com/jcstrong/hearth/internal/builtin"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/hoststat"
)

// HostMetrics is where the official apps' data comes from: the newest frame
// of the machine, kept by a collector that runs while hearth serve does.
type HostMetrics interface {
	// Latest is the newest frame, nil before the first one.
	Latest() *hoststat.Frame
	// Running reports whether Run is going.
	Running() bool
	// Run takes a frame every few seconds until ctx is done. It is meant for
	// a goroutine of its own, and the first frame is taken at once.
	Run(ctx context.Context)
}

// hostSource is the HostMetrics of a server: nothing until Run starts the
// collector, the collector's frames from then on.
type hostSource struct {
	mu        sync.Mutex
	collector *hoststat.Collector
}

func (h *hostSource) current() *hoststat.Collector {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.collector
}

func (h *hostSource) Latest() *hoststat.Frame {
	if c := h.current(); c != nil {
		return c.Latest()
	}
	return nil
}

func (h *hostSource) Running() bool { return h.current() != nil }

func (h *hostSource) Run(ctx context.Context) {
	c := hoststat.NewCollector()
	h.mu.Lock()
	h.collector = c
	h.mu.Unlock()
	c.Run(ctx)
}

// firstFrameWait is how long a data endpoint waits for the first frame after
// the server started, rather than answering that nothing was read yet. The
// first frame is usually there in well under a second; a Docker socket that
// hangs or a mount that does not answer can take three.
const firstFrameWait = 2 * time.Second

// frame is the newest frame of the machine. While the collector is running it
// waits a little for its first frame; where nothing runs (a command that
// looks once) it takes one frame of its own, without the rates that need two.
func (s *UIService) frame(ctx context.Context) *hoststat.Frame {
	if src := s.d.HostMetrics; src != nil {
		if !src.Running() {
			return hoststat.Sample(ctx)
		}
		return waitForFrame(ctx, src.Latest)
	}
	return nil
}

// waitForFrame is latest(), waited for while it is still nil.
func waitForFrame(ctx context.Context, latest func() *hoststat.Frame) *hoststat.Frame {
	if f := latest(); f != nil {
		return f
	}
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	deadline := time.After(firstFrameWait)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-deadline:
			return latest()
		case <-t.C:
			if f := latest(); f != nil {
				return f
			}
		}
	}
}

// Metrics answers with what the official app appID shows of the machine: the
// part of the newest frame that is its own. An app that is not official has
// no data endpoint; a machine that is not Linux is not an error of the
// endpoint but a state it says with its own code.
func (s *UIService) Metrics(ctx context.Context, appID string) (any, error) {
	a, ok := builtin.Lookup(appID)
	if !ok {
		return nil, herr.New("not_found", "no official app "+appID,
			"the data endpoints are /apps/"+builtin.SystemID+"/api/metrics and /apps/"+builtin.ContainersID+"/api/metrics")
	}
	f := s.frame(ctx)
	switch {
	case f == nil:
		return nil, herr.New("metrics_unavailable", "the machine has not been read yet", "ask again in a few seconds")
	case !f.Supported:
		return nil, herr.New("metrics_unsupported", "host metrics are not available: "+f.Reason,
			"host metrics need a Linux host: Hearth reads them from /proc and cgroup v2")
	}
	if a.ID == builtin.SystemID {
		return systemMetrics(f), nil
	}
	return containerMetrics(f), nil
}

// BuiltinPage is the full page of an official app, /apps/<id>/: the file
// system it ships in and its name there.
func (s *UIService) BuiltinPage(appID string) (fs.FS, string, bool) {
	return builtin.FullPage(appID)
}

// SystemMetrics is the data endpoint of the machine status: everything the
// collector read, with the containers as the summary its cards show.
type SystemMetrics struct {
	At          time.Time           `json:"at"`
	Hostname    string              `json:"hostname"`
	CPU         hoststat.CPU        `json:"cpu"`
	Memory      *hoststat.Usage     `json:"memory,omitempty"`
	Load        *hoststat.Load      `json:"load,omitempty"`
	Uptime      *uint64             `json:"uptime_sec,omitempty"`
	System      hoststat.System     `json:"system"`
	Disks       hoststat.Disks      `json:"disks"`
	Net         hoststat.Net        `json:"net"`
	Processes   *hoststat.Processes `json:"processes,omitempty"`
	Containers  *ContainerSummary   `json:"containers,omitempty"`
	Docker      *hoststat.Docker    `json:"docker,omitempty"`
	History     []hoststat.Point    `json:"history,omitempty"`
	Unavailable []string            `json:"unavailable,omitempty"`
}

// ContainerMetrics is the data endpoint of the containers app.
type ContainerMetrics struct {
	At          time.Time        `json:"at"`
	Hostname    string           `json:"hostname"`
	Containers  *ContainerList   `json:"containers,omitempty"`
	Docker      *hoststat.Docker `json:"docker,omitempty"`
	Unavailable []string         `json:"unavailable,omitempty"`
}

// ContainerCounts is how many containers there are, by what they do.
type ContainerCounts struct {
	Total      int `json:"total"`
	Running    int `json:"running"`
	Stopped    int `json:"stopped"`    // paused, exited, created and dead
	Restarting int `json:"restarting"` // neither running nor stopped
}

// ContainerSummary is what the machine status cards show of the containers:
// how many, and of each its name, its state and its memory.
type ContainerSummary struct {
	ContainerCounts
	List []ContainerBrief `json:"list"` // by name
}

// ContainerBrief is one container as the machine status cards show it.
type ContainerBrief struct {
	Name        string  `json:"name"`
	State       string  `json:"state"`
	MemoryBytes *uint64 `json:"memory_bytes,omitempty"`
}

// ContainerList is every container the daemon knows, stopped ones included.
type ContainerList struct {
	ContainerCounts
	List []ContainerInfo `json:"list"` // by name
}

// ContainerInfo is one container as the containers app shows it.
type ContainerInfo struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	Image             string  `json:"image,omitempty"`
	State             string  `json:"state"`            // the daemon's word: created, running, paused, restarting, exited, dead, removing
	Status            string  `json:"status,omitempty"` // the daemon's own wording, e.g. "Up 3 days"
	MemoryBytes       *uint64 `json:"memory_bytes,omitempty"`
	MemoryLimitBytes  *uint64 `json:"memory_limit_bytes,omitempty"` // only when the container has a limit
	MemoryUnavailable string  `json:"memory_unavailable,omitempty"`
}

// systemMetrics is the machine status's part of a frame. The lists the
// collector always fills are arrays here too, whatever the frame's source.
func systemMetrics(f *hoststat.Frame) *SystemMetrics {
	disks, net := f.Disks, f.Net
	if disks.Mounts == nil {
		disks.Mounts = []hoststat.Disk{}
	}
	if net.Interfaces == nil {
		net.Interfaces = []string{}
	}
	return &SystemMetrics{
		At: f.At, Hostname: f.Hostname, CPU: f.CPU, Memory: f.Memory, Load: f.Load, Uptime: f.Uptime,
		System: f.System, Disks: disks, Net: net, Processes: f.Processes, Docker: f.Docker,
		History: f.History, Containers: containerSummary(f), Unavailable: unavailableBut(f, false),
	}
}

// containerMetrics is the containers app's part of a frame.
func containerMetrics(f *hoststat.Frame) *ContainerMetrics {
	return &ContainerMetrics{
		At: f.At, Hostname: f.Hostname, Docker: f.Docker, Containers: containerList(f), Unavailable: unavailableBut(f, true),
	}
}

// unavailableBut is the frame's list of what could not be read, with the
// container list's own entry kept or left out.
func unavailableBut(f *hoststat.Frame, containers bool) []string {
	var out []string
	for _, u := range f.Unavailable {
		if strings.HasPrefix(u, containersItem) == containers {
			out = append(out, u)
		}
	}
	return out
}

// containersItem is how the container list's entry in Unavailable begins.
const containersItem = "containers: "

// countContainers counts the containers by what they do. Stopped is
// paused, exited, created and dead together; restarting stands on its own.
func countContainers(list []hoststat.Container) ContainerCounts {
	c := ContainerCounts{Total: len(list)}
	for _, ct := range list {
		switch ct.State {
		case "running":
			c.Running++
		case "paused", "exited", "created", "dead":
			c.Stopped++
		default:
			c.Restarting++
		}
	}
	return c
}

// containerMemory is what a container's memory shows as: the figure docker
// stats prints, everything charged to it minus the file pages it has not
// touched in a while. nil when the memory could not be read.
func containerMemory(m *hoststat.ContainerMemory) *uint64 {
	if m == nil {
		return nil
	}
	used := m.Current - min(m.Current, m.InactiveFile)
	return &used
}

func containerSummary(f *hoststat.Frame) *ContainerSummary {
	if f.Containers == nil {
		return nil
	}
	s := &ContainerSummary{ContainerCounts: countContainers(f.Containers.List), List: []ContainerBrief{}}
	for _, ct := range f.Containers.List {
		s.List = append(s.List, ContainerBrief{Name: ct.Name, State: ct.State, MemoryBytes: containerMemory(ct.Memory)})
	}
	return s
}

func containerList(f *hoststat.Frame) *ContainerList {
	if f.Containers == nil {
		return nil
	}
	l := &ContainerList{ContainerCounts: countContainers(f.Containers.List), List: []ContainerInfo{}}
	for _, ct := range f.Containers.List {
		info := ContainerInfo{
			ID: ct.ID, Name: ct.Name, Image: ct.Image, State: ct.State, Status: ct.Status,
			MemoryBytes: containerMemory(ct.Memory), MemoryUnavailable: ct.MemoryUnavailable,
		}
		if ct.Memory != nil && ct.Memory.Limit > 0 {
			limit := ct.Memory.Limit
			info.MemoryLimitBytes = &limit
		}
		l.List = append(l.List, info)
	}
	return l
}
