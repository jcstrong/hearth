package hoststat

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Errors that keep an item out of a frame.
var (
	errTwoFrames = errors.New("needs two frames")
	errNoTime    = errors.New("no time has passed since the previous frame")
)

// counters is what two frames are compared by to get a rate.
type counters struct {
	at       time.Time
	cpuOK    bool
	cpuTotal uint64 // since boot, in the kernel's clock ticks
	cpuIdle  uint64 // idle + iowait, the same unit
	perCore  []coreTimes
	disksOK  bool
	disks    map[string]sectors // whole disks only
	netsOK   bool
	nets     map[string]netCounters // physical interfaces only
	procsOK  bool
	procs    map[int]procCounters // by pid
}

type sectors struct{ read, written uint64 } // 512-byte units

type netCounters struct{ rx, tx uint64 }

// staticFacts are read again on every frame until each has been found once:
// none of them changes while the machine runs.
type staticFacts struct {
	hostname, os, kernel, model string
}

// reader takes one frame and is dropped with it.
type reader struct {
	c    *Collector
	f    *Frame
	cur  *counters
	prev *counters // nil for the first frame

	pending  chan struct{} // closed once every statfs call of this frame has answered
	cgroup2  string        // where cgroup v2 is mounted, "" when it is not
	mountsOK bool          // whether the mount table could be read
}

// step takes one frame and publishes it; Run calls it on every tick.
func (c *Collector) step(ctx context.Context) *Frame {
	if c.now == nil { // a zero Collector: the real clock, name and statfs
		c.now, c.hostname, c.statfs = time.Now, os.Hostname, statfsDefault
	}
	now := c.now()
	// The lists start out empty rather than absent: whoever reads a frame
	// can walk them without looking first.
	f := &Frame{At: now, Supported: true, Disks: Disks{Mounts: []Disk{}}, Net: Net{Interfaces: []string{}}}
	if c.Root == "" && runtime.GOOS != "linux" {
		f.Supported = false
		f.Reason = fmt.Sprintf("needs Linux: host metrics are read from /proc and cgroup v2 (this machine runs %s)", runtime.GOOS)
		c.publish(f)
		return f
	}
	cur := &counters{at: now, disks: map[string]sectors{}, nets: map[string]netCounters{}}
	r := &reader{c: c, f: f, cur: cur, prev: c.prev}
	r.staticFacts()
	r.host()
	r.processes()
	slots, asked := r.startCapacities()
	r.containers(ctx)
	r.waitCapacities(slots, asked)
	sec := r.rates()
	c.keepHistory(f)
	c.keepNetHistory(f, r.prev, sec)
	c.prev = cur
	c.publish(f)
	return f
}

// miss records why an item is not in the frame.
func (r *reader) miss(item string, err error) {
	r.f.Unavailable = append(r.f.Unavailable, item+": "+err.Error())
}

// read parses the file at path with parse. When that fails the item is left
// out of the frame and the reason recorded; the answer says whether it was
// read.
func (r *reader) read(item, path string, parse func([]byte) error) bool {
	if err := r.c.readFile(path, parse); err != nil {
		r.miss(item, err)
		return false
	}
	return true
}

// readFile reads path under Root and hands it to parse. An unreadable file
// and one that does not parse are told apart in the error.
func (c *Collector) readFile(path string, parse func([]byte) error) error {
	b, err := os.ReadFile(c.file(path))
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := parse(b); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

// file is where an absolute path of the machine is read: under Root when one
// is set, as is otherwise.
func (c *Collector) file(path string) string {
	if c.Root == "" {
		return path
	}
	return filepath.Join(c.Root, path)
}

// staticFacts fills in what does not change while the machine runs.
func (r *reader) staticFacts() {
	s := &r.c.static
	if s.hostname == "" {
		s.hostname, _ = r.c.hostname()
	}
	if s.os == "" {
		r.read("system.os", "/etc/os-release", func(b []byte) error {
			s.os = osReleaseName(b)
			return nil
		})
	}
	if s.kernel == "" {
		r.read("system.kernel", "/proc/sys/kernel/osrelease", func(b []byte) error {
			s.kernel = strings.TrimSpace(string(b))
			return nil
		})
	}
	if s.model == "" {
		r.read("cpu.model", "/proc/cpuinfo", func(b []byte) error {
			s.model = cpuinfoModel(b)
			return nil
		})
	}
	if s.model == "" {
		// Boards without a model name in cpuinfo — many ARM ones — say what
		// they are in the device tree instead.
		r.read("cpu.model", "/proc/device-tree/model", func(b []byte) error {
			s.model = strings.TrimRight(string(b), "\x00\n ")
			return nil
		})
	}
	r.f.Hostname = s.hostname
	r.f.System = System{OS: s.os, Kernel: s.kernel, Arch: unameArch(runtime.GOARCH)}
	r.f.CPU.Model = s.model
}

// host reads the /proc tables and /sys.
func (r *reader) host() {
	f, cur := r.f, r.cur
	r.read("uptime_sec", "/proc/uptime", func(b []byte) error {
		up, err := parseUptime(b)
		if err == nil {
			f.Uptime = &up
		}
		return err
	})
	cores := 0
	statRead := r.read("cpu.percent", "/proc/stat", func(b []byte) error {
		t, err := parseCPUStat(b)
		if err == nil {
			cur.cpuOK, cur.cpuTotal, cur.cpuIdle, cur.perCore, cores = true, t.total, t.idle, t.perCore, t.cores
		}
		return err
	})
	if statRead && cores > 0 {
		f.CPU.Cores = cores
	} else {
		f.CPU.Cores = runtime.NumCPU()
	}
	r.read("memory", "/proc/meminfo", func(b []byte) error {
		m, err := parseMemInfo(b)
		if err == nil {
			f.Memory = &m
		}
		return err
	})
	r.read("load", "/proc/loadavg", func(b []byte) error {
		l, err := parseLoadAvg(b)
		if err == nil {
			f.Load = &l
		}
		return err
	})
	r.readMounts()
	r.read("disks.read_bps, disks.write_bps", "/proc/diskstats", func(b []byte) error {
		d, err := parseDiskstats(b)
		if err == nil {
			cur.disksOK, cur.disks = true, d
		}
		return err
	})
	r.readNet()
}

// readMounts lists the real filesystems and finds where cgroup v2 is mounted.
func (r *reader) readMounts() {
	r.read("disks.mounts", "/proc/self/mounts", func(b []byte) error {
		mounts, cgroup2, err := parseMounts(b)
		if err == nil {
			r.f.Disks.Mounts, r.cgroup2, r.mountsOK = mounts, cgroup2, true
		}
		return err
	})
}

// readNet keeps the counters of the interfaces that have hardware behind
// them; the others count the same bytes once more (a veth carries what the
// container sent and the card delivered).
func (r *reader) readNet() {
	const item = "net.rx_bps, net.tx_bps"
	physical, err := physicalInterfaces(r.c.file("/sys/class/net"))
	if err != nil {
		r.miss(item, fmt.Errorf("read /sys/class/net: %w", err))
		return
	}
	if len(physical) == 0 {
		// No card found is not the same as no traffic: say so instead of
		// reporting a steady zero.
		r.miss(item, errors.New("/sys/class/net lists no interface with hardware behind it"))
		return
	}
	r.read(item, "/proc/net/dev", func(b []byte) error {
		all, err := parseNetDev(b)
		if err != nil {
			return err
		}
		for name, cnt := range all {
			if physical[name] {
				r.cur.nets[name] = cnt
			}
		}
		r.cur.netsOK = true
		r.f.Net.Interfaces = slices.Sorted(maps.Keys(r.cur.nets))
		return nil
	})
}

// physicalInterfaces names the interfaces that have hardware behind them.
// /sys/class/net/<name>/device exists for a network card and for none of the
// virtual interfaces (loopback, bridge, veth, tailscale). A VLAN interface is
// left out as well: its parent card already counts the frames it carries.
// (The sysfs layout is taken from its documentation and has not been checked
// on a real Linux.)
func physicalInterfaces(dir string) (map[string]bool, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, e := range ents {
		if strings.Contains(e.Name(), ".") {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "device")); err == nil {
			out[e.Name()] = true
		}
	}
	return out, nil
}

// rates turns this frame's counters and the previous frame's into the numbers
// that need two frames: the CPU's busy share, per processor and as a whole,
// the disk and network throughput and the busiest processes. It answers the
// seconds between the frames, 0 when there is nothing to compare.
func (r *reader) rates() float64 {
	f, cur, prev := r.f, r.cur, r.prev
	var prevCPU, prevDisks, prevNets bool
	sec := 0.0
	if prev != nil {
		prevCPU, prevDisks, prevNets = prev.cpuOK, prev.disksOK, prev.netsOK
		sec = cur.at.Sub(prev.at).Seconds()
	}
	// two says whether item has what a rate needs: its file was read in both
	// frames and time has passed. An unreadable file is already recorded.
	two := func(item string, have, had bool) bool {
		if !have {
			return false
		}
		switch {
		case !had:
			r.miss(item, errTwoFrames)
		case sec <= 0:
			r.miss(item, errNoTime)
		default:
			return true
		}
		return false
	}
	if two("cpu.percent", cur.cpuOK, prevCPU) {
		if cur.cpuTotal > prev.cpuTotal && cur.cpuIdle >= prev.cpuIdle {
			moved := cur.cpuTotal - prev.cpuTotal
			idle := min(cur.cpuIdle-prev.cpuIdle, moved)
			pct := 100 * float64(moved-idle) / float64(moved)
			f.CPU.Percent = &pct
		} else {
			r.miss("cpu.percent", errors.New("the counters did not move, or went backwards"))
		}
	}
	if two("disks.read_bps, disks.write_bps", cur.disksOK, prevDisks) {
		var read, written uint64
		for _, name := range slices.Sorted(maps.Keys(cur.disks)) {
			before, ok := prev.disks[name]
			if !ok {
				continue // the disk appeared since the previous frame
			}
			after := cur.disks[name]
			read += delta(before.read, after.read)
			written += delta(before.written, after.written)
		}
		readBps, writeBps := float64(read)*diskSector/sec, float64(written)*diskSector/sec
		f.Disks.Read, f.Disks.Write = &readBps, &writeBps
	}
	if two("net.rx_bps, net.tx_bps", cur.netsOK, prevNets) {
		var rx, tx uint64
		for _, name := range slices.Sorted(maps.Keys(cur.nets)) {
			before, ok := prev.nets[name]
			if !ok {
				continue // the interface appeared since the previous frame
			}
			after := cur.nets[name]
			rx += delta(before.rx, after.rx)
			tx += delta(before.tx, after.tx)
		}
		rxBps, txBps := float64(rx)/sec, float64(tx)/sec
		f.Net.Rx, f.Net.Tx = &rxBps, &txBps
	}
	r.coreShares()
	r.topProcesses(sec)
	return sec
}

// coreShares is the busy share of each processor. It stands and falls with
// the share of the machine as a whole, and says so with the same reason. A
// processor that went offline and back changes the number of lines: the
// shares are then left out of this one frame rather than matched up by
// guesswork.
func (r *reader) coreShares() {
	cur, prev := r.cur, r.prev
	if r.f.CPU.Percent == nil {
		for _, u := range r.f.Unavailable {
			if reason, ok := strings.CutPrefix(u, "cpu.percent: "); ok {
				r.miss("cpu.core_percent", errors.New(reason))
				return
			}
		}
		return
	}
	if prev == nil || len(cur.perCore) != len(prev.perCore) {
		r.miss("cpu.core_percent", errors.New("the number of processors changed since the previous frame"))
		return
	}
	shares := make([]*float64, len(cur.perCore))
	for i, c := range cur.perCore {
		shares[i] = coreShare(prev.perCore[i], c)
	}
	r.f.CPU.CorePercent = shares
}

// coreShare is how busy one processor was between two frames. One whose
// counters did not move was idle the whole time as far as the kernel counted
// it; one that has no counters at all, or whose started over, has no share.
func coreShare(prev, cur coreTimes) *float64 {
	switch {
	case cur.total > prev.total:
		moved := cur.total - prev.total
		p := 100 * float64(moved-min(cur.idle-prev.idle, moved)) / float64(moved)
		return &p
	case cur.total == prev.total && cur.total > 0:
		p := 0.0
		return &p
	}
	return nil
}

// delta is how far a kernel counter moved between two frames. One that went
// backwards started over — a recreated interface, a 32-bit counter that
// wrapped — and counts as nothing.
func delta(before, after uint64) uint64 {
	if after < before {
		return 0
	}
	return after - before
}

// keepHistory adds the frame to the curve and gives the frame its own copy of
// it. A frame without both a CPU share and a memory share leaves a gap that
// the timestamps of its neighbours show.
func (c *Collector) keepHistory(f *Frame) {
	n := c.historyLen()
	if n <= 0 || f.CPU.Percent == nil || f.Memory == nil {
		return
	}
	p := Point{At: f.At, CPU: *f.CPU.Percent, Mem: f.Memory.Percent}
	if len(c.history) == n {
		copy(c.history, c.history[1:])
		c.history[n-1] = p
	} else {
		c.history = append(c.history, p)
	}
	f.History = append([]Point(nil), c.history...)
}

// netHistoryLen is how many minutes of network throughput a frame keeps: an
// hour, one point a minute. Like the curve it is only in memory.
const netHistoryLen = 60

// netHistory is the network throughput of the last hour, counted up minute
// by minute. It belongs to the goroutine that takes the frames.
type netHistory struct {
	minutes map[int64]*netMinute // the start of a minute, in unix seconds
	order   []int64              // the same minutes, oldest first
}

// netMinute is what was counted in one minute so far.
type netMinute struct {
	rx, tx, sec float64   // byte-seconds received and sent, and the seconds they took
	until       time.Time // where what was counted in it ends
}

// keepNetHistory gives the frame its copy of the network history, after
// adding the interval that ends at the frame to it. An interval without a
// rate (the two frames before it, a table that could not be read) adds
// nothing: its minute is then the average of the frames that did have one.
// Every point is the average of its minute, dated where what was counted in
// it ends: the minute's end, or the frame while the minute is still going or
// stopped being counted before it was over.
func (c *Collector) keepNetHistory(f *Frame, prev *counters, sec float64) {
	if f.Net.Rx != nil && prev != nil && sec > 0 {
		// The interval is cut at the minute boundaries it spans: its rate
		// holds for each part, weighed by how long the part is.
		start := prev.at
		for start.Before(f.At) {
			minute := start.Truncate(time.Minute)
			stop := minute.Add(time.Minute)
			if stop.After(f.At) {
				stop = f.At
			}
			d := stop.Sub(start).Seconds()
			m := c.netMinute(minute)
			m.rx += *f.Net.Rx * d
			m.tx += *f.Net.Tx * d
			m.sec += d
			m.until = stop
			start = stop
		}
	}
	for _, at := range c.netHist.order {
		m := c.netHist.minutes[at]
		f.Net.History = append(f.Net.History, NetPoint{At: m.until, RxBps: m.rx / m.sec, TxBps: m.tx / m.sec})
	}
}

// netMinute is the counter of the minute that starts at t, added to the
// history when it is new; the oldest minute goes once there are too many.
func (c *Collector) netMinute(t time.Time) *netMinute {
	h := &c.netHist
	at := t.Unix()
	if h.minutes == nil {
		h.minutes = map[int64]*netMinute{}
	}
	m, ok := h.minutes[at]
	if !ok {
		m = &netMinute{}
		h.minutes[at] = m
		h.order = append(h.order, at)
		if len(h.order) > netHistoryLen {
			delete(h.minutes, h.order[0])
			h.order = h.order[1:]
		}
	}
	return m
}

// unameArch names the architecture the way uname -m does.
func unameArch(goarch string) string {
	switch goarch {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	case "386":
		return "i686"
	}
	return goarch
}
