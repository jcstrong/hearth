package hoststat

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// diskSector is the unit /proc/diskstats counts in, whatever the disk's own
// sector size is.
const diskSector = 512

// cpuTimes is the cpu line of /proc/stat for the whole machine.
type cpuTimes struct {
	total uint64 // busy and idle together, in clock ticks since boot
	idle  uint64 // idle + iowait, the same unit
	cores int    // per-CPU lines
	// perCore is one entry per per-CPU line, in the order the file lists
	// them; a line that does not parse is a zero entry, which never has a share.
	perCore []coreTimes
}

// coreTimes is one per-CPU line of /proc/stat, in the units of cpuTimes.
type coreTimes struct{ total, idle uint64 }

// cpuLine is one cpu or cpuN line: busy and idle together, and idle.
func cpuLine(f []string) (coreTimes, error) {
	if len(f) < 5 {
		return coreTimes{}, errors.New("the cpu line has fewer than 5 columns")
	}
	v := make([]uint64, len(f)-1)
	for i, s := range f[1:] {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return coreTimes{}, fmt.Errorf("the cpu line, column %d: %w", i+1, err)
		}
		v[i] = n
	}
	col := func(i int) uint64 {
		if i < len(v) {
			return v[i]
		}
		return 0
	}
	user, nice := col(0), col(1)
	user -= min(user, col(8))
	nice -= min(nice, col(9))
	idle := col(3) + col(4)
	return coreTimes{total: user + nice + col(2) + idle + col(5) + col(6) + col(7), idle: idle}, nil
}

// parseCPUStat reads the cpu line and the per-CPU lines. The kernel already
// adds guest time to user and to nice, so it is taken back out here to keep
// it from counting twice; the steal, guest and guest_nice columns are missing
// on old kernels and count as zero then.
// (The columns and the guest accounting follow the kernel's documentation;
// they have not been checked on a real Linux.)
func parseCPUStat(b []byte) (cpuTimes, error) {
	var t cpuTimes
	found := false
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if f[0] != "cpu" {
			if strings.HasPrefix(f[0], "cpu") && isDigits(f[0][3:]) {
				t.cores++
				c, err := cpuLine(f)
				if err != nil {
					c = coreTimes{}
				}
				t.perCore = append(t.perCore, c)
			}
			continue
		}
		c, err := cpuLine(f)
		if err != nil {
			return cpuTimes{}, err
		}
		t.total, t.idle = c.total, c.idle
		found = true
	}
	if !found {
		return cpuTimes{}, errors.New("no cpu line")
	}
	return t, nil
}

// parseLoadAvg reads the three averages; the running-process counts and the
// last pid after them are not kept.
func parseLoadAvg(b []byte) (Load, error) {
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return Load{}, errors.New("fewer than 3 columns")
	}
	var l Load
	for i, dst := range []*float64{&l.Load1, &l.Load5, &l.Load15} {
		v, err := number(f[i])
		if err != nil {
			return Load{}, fmt.Errorf("column %d: %w", i+1, err)
		}
		*dst = v
	}
	return l, nil
}

// parseUptime reads the first number of /proc/uptime, the seconds since
// boot; the second one, the seconds the processors spent idle, is not kept.
func parseUptime(b []byte) (uint64, error) {
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0, errors.New("empty")
	}
	v, err := number(f[0])
	if err != nil {
		return 0, fmt.Errorf("column 1: %w", err)
	}
	return uint64(v), nil
}

// parseMemInfo gives the memory as used = MemTotal − MemAvailable. The
// available figure is what free and htop go by and already allows for the
// page cache the kernel can drop; kernels before 3.14 do not have it, and
// then free memory, buffers, cached files and reclaimable slab stand in for
// it. The table counts in kB, which here means 1024 bytes.
func parseMemInfo(b []byte) (Usage, error) {
	kb := map[string]uint64{}
	for _, line := range strings.Split(string(b), "\n") {
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		if len(f) > 1 && f[1] != "kB" {
			return Usage{}, fmt.Errorf("%s: the unit is %s, not kB", name, f[1])
		}
		v, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			return Usage{}, fmt.Errorf("%s: %w", name, err)
		}
		kb[name] = v
	}
	total, ok := kb["MemTotal"]
	if !ok || total == 0 {
		return Usage{}, errors.New("no MemTotal")
	}
	free, ok := kb["MemAvailable"]
	if !ok {
		free = kb["MemFree"] + kb["Buffers"] + kb["Cached"] + kb["SReclaimable"]
	}
	free = min(free, total)
	used, free := (total-free)*1024, free*1024
	return Usage{Total: total * 1024, Used: used, Free: free, Percent: share(used, free)}, nil
}

// diskPrefixes name devices whose I/O a disk in the table already counts, or
// that have none worth showing: device mapper (LVM, LUKS), md and bcache sit
// on top of the disks, loop, ram and zram have no hardware behind them, sr
// and fd are removable drives.
var diskPrefixes = []string{"dm-", "md", "bcache", "loop", "ram", "zram", "sr", "fd"}

// parseDiskstats keeps the sectors read and written by the whole disks. A
// partition is left out because its disk counts the same I/O; it is told by
// its name ending in a number that, cut off, names a device of the table too
// (sda1 → sda, nvme0n1p2 → nvme0n1).
// (The names the kernel gives its block devices are taken from its
// documentation; the list has not been checked on a real Linux.)
func parseDiskstats(b []byte) (map[string]sectors, error) {
	var rows [][]string
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) < 10 {
			return nil, fmt.Errorf("%s: fewer than 10 columns", f[0])
		}
		rows = append(rows, f)
	}
	names := make(map[string]bool, len(rows))
	for _, f := range rows {
		names[f[2]] = true
	}
	out := map[string]sectors{}
	for _, f := range rows {
		name := f[2]
		if slices.ContainsFunc(diskPrefixes, func(p string) bool { return strings.HasPrefix(name, p) }) || isPartition(names, name) {
			continue
		}
		read, err := strconv.ParseUint(f[5], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s, column 6: %w", name, err)
		}
		written, err := strconv.ParseUint(f[9], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s, column 10: %w", name, err)
		}
		out[name] = sectors{read: read, written: written}
	}
	return out, nil
}

// isPartition says whether dropping the number at the end of name — and what
// the driver puts in front of it, a p or, for the boot partitions of an eMMC
// chip, boot — gives the name of another device in the table.
func isPartition(names map[string]bool, name string) bool {
	base := strings.TrimRight(name, "0123456789")
	if base == name {
		return false
	}
	if names[base] {
		return true
	}
	for _, infix := range []string{"p", "boot"} {
		if part, ok := strings.CutSuffix(base, infix); ok && names[part] {
			return true
		}
	}
	return false
}

// parseNetDev keeps the bytes received and sent by every interface. A line is
// the name, a colon, then the receive counters followed by the transmit
// ones; the bytes are the first of each half.
func parseNetDev(b []byte) (map[string]netCounters, error) {
	out := map[string]netCounters{}
	for _, line := range strings.Split(string(b), "\n") {
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue // the two header lines
		}
		name = strings.TrimSpace(name)
		f := strings.Fields(rest)
		if len(f) < 9 {
			return nil, fmt.Errorf("%s: fewer than 9 counters after the name", name)
		}
		rx, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s, column 1: %w", name, err)
		}
		tx, err := strconv.ParseUint(f[8], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s, column 9: %w", name, err)
		}
		out[name] = netCounters{rx: rx, tx: tx}
	}
	return out, nil
}

// cpuinfoModel returns the model name of the first processor, "" when the
// table has none.
func cpuinfoModel(b []byte) string {
	for _, line := range strings.Split(string(b), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(key), "model name") {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// osReleaseName returns the name a distribution gives itself in
// /etc/os-release: PRETTY_NAME, or NAME and VERSION_ID when there is none.
func osReleaseName(b []byte) string {
	vars := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		vars[strings.TrimSpace(k)] = unquote(strings.TrimSpace(v))
	}
	if p := vars["PRETTY_NAME"]; p != "" {
		return p
	}
	name := vars["NAME"]
	if id := vars["VERSION_ID"]; id != "" {
		if name != "" {
			name += " "
		}
		name += id
	}
	return name
}

// unquote takes one pair of quotes off; what is inside is taken as is.
func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// number parses a non-negative finite number out of a kernel table. NaN and
// infinity would end up in a frame, where no reader can use them and JSON
// cannot even write them.
func number(s string) (float64, error) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > math.MaxInt64 {
		return 0, fmt.Errorf("%q is not a non-negative finite number", s)
	}
	return v, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
