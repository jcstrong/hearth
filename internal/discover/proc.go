package discover

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ParseProcNet decodes /proc/net/tcp (or tcp6 when v6) into one Listen per
// listening socket, unmerged. Only rows in state 0A (LISTEN) survive; the
// header and malformed rows are skipped.
func ParseProcNet(r io.Reader, v6 bool) ([]Listen, error) {
	out := []Listen{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 10 || f[3] != "0A" {
			continue
		}
		addr, rest, ok := strings.Cut(f[1], ":")
		if !ok {
			continue
		}
		port, err := strconv.ParseUint(rest, 16, 16)
		if err != nil {
			continue
		}
		inode, err := strconv.ParseUint(f[9], 10, 64)
		if err != nil {
			continue
		}
		ip, ok := parseProcAddr(addr, v6)
		if !ok {
			continue
		}
		bind, bindIP := classifyAddr(ip)
		out = append(out, Listen{Port: int(port), Bind: bind, IP: bindIP, Inodes: []uint64{inode}, Loopback: bind == BindLoopback})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("discover: parse /proc/net/tcp: %w", err)
	}
	return out, nil
}

// parseProcAddr decodes the hex local address. IPv4 is 8 hex digits, IPv6 is
// 32; both are stored per 32-bit word little-endian.
func parseProcAddr(s string, v6 bool) (netip.Addr, bool) {
	if !v6 {
		if len(s) != 8 {
			return netip.Addr{}, false
		}
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return netip.Addr{}, false
		}
		var b [4]byte
		b[0], b[1], b[2], b[3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
		return netip.AddrFrom4(b), true
	}
	if len(s) != 32 {
		return netip.Addr{}, false
	}
	var b [16]byte
	for w := 0; w < 4; w++ {
		v, err := strconv.ParseUint(s[w*8:(w+1)*8], 16, 32)
		if err != nil {
			return netip.Addr{}, false
		}
		b[w*4], b[w*4+1], b[w*4+2], b[w*4+3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
	}
	return netip.AddrFrom16(b), true
}

// classifyAddr maps an address to its bind class:
// unspecified → all, loopback (127/8, ::1, ::ffff:127.x) → loopback, the rest
// → ip with the address itself.
func classifyAddr(a netip.Addr) (Bind, string) {
	a = a.Unmap()
	if a.IsUnspecified() {
		return BindAll, ""
	}
	if a.IsLoopback() {
		return BindLoopback, ""
	}
	return BindIP, a.String()
}

// bindRank orders the bind classes by exposure; the widest wins a merge (D13).
func bindRank(b Bind) int {
	switch b {
	case BindAll:
		return 2
	case BindIP:
		return 1
	}
	return 0
}

// MergeListens merges entries of the same port across v4/v6: the bind class is
// the widest of them, the inodes are the sorted union, Loopback is kept when
// any of them is a loopback socket, and the result is sorted by port.
func MergeListens(ls []Listen) []Listen {
	idx := map[int]int{}
	out := []Listen{}
	for _, l := range ls {
		l.Loopback = l.OnLoopback()
		if i, ok := idx[l.Port]; ok {
			// Read the loopback mark before the bind class is widened: a
			// BindLoopback entry carries it in its Bind.
			out[i].Loopback = out[i].Loopback || l.Loopback
			if bindRank(l.Bind) > bindRank(out[i].Bind) {
				out[i].Bind = l.Bind
			}
			if out[i].Bind != BindIP {
				out[i].IP = ""
			} else if out[i].IP == "" {
				out[i].IP = l.IP
			}
			out[i].Inodes = mergeInodes(out[i].Inodes, l.Inodes)
			continue
		}
		idx[l.Port] = len(out)
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

func mergeInodes(a, b []uint64) []uint64 {
	out := append([]uint64(nil), a...)
	out = append(out, b...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	dedup := out[:0]
	for i, v := range out {
		if i == 0 || out[i-1] != v {
			dedup = append(dedup, v)
		}
	}
	return dedup
}

// Listeners reads /proc/net/tcp (required) and tcp6 (optional, ignored when
// unreadable) and returns the merged listening ports. Any failure to read the
// v4 table is ErrNoProc: the caller must not touch the candidates table.
func (s System) Listeners(ctx context.Context) ([]Listen, error) {
	root := s.procRoot()
	raw, err := os.ReadFile(filepath.Join(root, "net", "tcp"))
	if err != nil {
		return nil, ErrNoProc
	}
	v4, err := ParseProcNet(bytes.NewReader(raw), false)
	if err != nil {
		return nil, err
	}
	ls := v4
	if raw6, err := os.ReadFile(filepath.Join(root, "net", "tcp6")); err == nil {
		if v6, err := ParseProcNet(bytes.NewReader(raw6), true); err == nil {
			ls = append(ls, v6...)
		}
	}
	return MergeListens(ls), nil
}

// Processes walks /proc/<pid>/fd/* and maps listening socket inodes to the
// process holding them: Name from /proc/<pid>/comm, Exe from the
// /proc/<pid>/exe link. Unreadable pids (root processes) are skipped.
func (s System) Processes(ctx context.Context) (map[uint64]Proc, error) {
	root := s.procRoot()
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("discover: read %s: %w", root, err)
	}
	out := map[uint64]Proc{}
	for _, e := range ents {
		if !e.IsDir() || !isDigits(e.Name()) {
			continue
		}
		fdDir := filepath.Join(root, e.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		var p Proc
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			ino, ok := parseSocketInode(target)
			if !ok {
				continue
			}
			if p.Name == "" {
				if b, err := os.ReadFile(filepath.Join(root, e.Name(), "comm")); err == nil {
					p.Name = strings.TrimRight(string(b), "\n\x00")
				}
			}
			if p.Exe == "" {
				if exe, err := os.Readlink(filepath.Join(root, e.Name(), "exe")); err == nil {
					p.Exe = strings.TrimSuffix(exe, " (deleted)")
				}
			}
			if p.Name != "" {
				if _, dup := out[ino]; !dup {
					out[ino] = p
				}
			}
		}
	}
	return out, nil
}

// parseSocketInode turns a readlink target like "socket:[41001]" into the
// inode number.
func parseSocketInode(target string) (uint64, bool) {
	rest, ok := strings.CutPrefix(target, "socket:[")
	if !ok || !strings.HasSuffix(rest, "]") {
		return 0, false
	}
	n, err := strconv.ParseUint(rest[:len(rest)-1], 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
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
