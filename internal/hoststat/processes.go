package hoststat

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

// clockTicks is the unit /proc/<pid>/stat counts a process's processor time
// in: the kernel's USER_HZ, a hundredth of a second on every architecture.
const clockTicks = 100

// maxProcesses bounds how many processes one frame reads. Past it the top is
// left out of the frame with its reason: a top of some of the processes is
// not a top.
const maxProcesses = 4096

// procCounters is what two frames compare a process by.
type procCounters struct {
	name  string
	start uint64 // when the process started, since boot: tells a reused pid from the same process
	cpu   uint64 // user and system time, in clock ticks since the process started
	rss   uint64 // resident pages
}

// process reads the stat line of every process on the machine into this
// frame's counters. A process that ends while it is read is simply not in
// this frame.
func (r *reader) processes() {
	const item = "processes.top"
	ents, err := os.ReadDir(r.c.file("/proc"))
	if err != nil {
		r.miss(item, fmt.Errorf("read /proc: %w", err))
		return
	}
	procs := map[int]procCounters{}
	for _, e := range ents {
		pid, ok := pidOf(e)
		if !ok {
			continue
		}
		c, err := readProcStat(r.c.file("/proc/" + e.Name() + "/stat"))
		if err != nil {
			continue
		}
		procs[pid] = c
	}
	if len(procs) > maxProcesses {
		r.miss(item, fmt.Errorf("the machine runs %d processes, more than the %d one frame reads", len(procs), maxProcesses))
		return
	}
	r.cur.procs, r.cur.procsOK = procs, true
}

// pidOf is the process id a /proc entry names; false for everything else
// (the files, self, thread-self).
func pidOf(e os.DirEntry) (int, bool) {
	if !e.IsDir() || !isDigits(e.Name()) {
		return 0, false
	}
	pid, err := strconv.Atoi(e.Name())
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

// readProcStat reads /proc/<pid>/stat.
func readProcStat(path string) (procCounters, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return procCounters{}, err
	}
	return parseProcStat(b)
}

// parseProcStat keeps what a frame shows of a process. The name sits in
// parentheses and may hold spaces and parentheses of its own, so the columns
// are counted from the last closing one: state is the first, user time the
// twelfth, system time the thirteenth, the start time the twentieth and the
// resident set size the twenty-second.
// (The columns follow the kernel's documentation; they have not been checked
// on a real Linux.)
func parseProcStat(b []byte) (procCounters, error) {
	line := strings.TrimSpace(string(b))
	lparen, rparen := strings.IndexByte(line, '('), strings.LastIndexByte(line, ')')
	if lparen < 0 || rparen < lparen {
		return procCounters{}, errors.New("no name in parentheses")
	}
	if _, err := strconv.Atoi(strings.TrimSpace(line[:lparen])); err != nil {
		return procCounters{}, fmt.Errorf("the pid: %w", err)
	}
	f := strings.Fields(line[rparen+1:])
	if len(f) < 22 {
		return procCounters{}, fmt.Errorf("%d columns after the name, fewer than 22", len(f))
	}
	const user, system, start, rss = 11, 12, 19, 21
	var c procCounters
	vals := make([]uint64, 4)
	for i, col := range []int{user, system, start, rss} {
		n, err := strconv.ParseUint(f[col], 10, 64)
		if err != nil {
			return procCounters{}, fmt.Errorf("column %d after the name: %w", col+1, err)
		}
		vals[i] = n
	}
	c.name, c.cpu, c.start, c.rss = line[lparen+1:rparen], vals[0]+vals[1], vals[2], vals[3]
	return c, nil
}

// topProcesses ranks the processes by the processor time they took since the
// previous frame and keeps the busiest ones. A pid that was reused in between
// is left out of this frame: its counters belong to another process.
func (r *reader) topProcesses(sec float64) {
	const item = "processes.top"
	cur, prev := r.cur, r.prev
	switch {
	case prev == nil || !prev.procsOK:
		r.miss(item, errTwoFrames)
		return
	case sec <= 0:
		r.miss(item, errNoTime)
		return
	}
	page := uint64(r.c.pageSize())
	top := make([]Process, 0, len(cur.procs))
	for pid, c := range cur.procs {
		before, ok := prev.procs[pid]
		if !ok || before.start != c.start || c.cpu < before.cpu {
			continue
		}
		top = append(top, Process{
			PID: pid, Name: c.name,
			CPUPercent:  float64(c.cpu-before.cpu) / clockTicks * 100 / sec,
			MemoryBytes: c.rss * page,
		})
	}
	if len(top) == 0 {
		r.miss(item, errors.New("no process was on the machine in both frames"))
		return
	}
	// Most processor time first; where that is equal, the larger one, then
	// the lower pid, so the order does not depend on how the table was read.
	slices.SortFunc(top, func(a, b Process) int {
		switch {
		case a.CPUPercent != b.CPUPercent:
			return cmp.Compare(b.CPUPercent, a.CPUPercent)
		case a.MemoryBytes != b.MemoryBytes:
			return cmp.Compare(b.MemoryBytes, a.MemoryBytes)
		}
		return cmp.Compare(a.PID, b.PID)
	})
	r.f.Processes = &Processes{Top: top[:min(len(top), TopProcesses)]}
}
