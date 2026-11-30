package discover

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// P1 /proc/net/tcp（M4 批次计划 §3.5）。
const p1TCP = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:4965 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41001 1 0000000000000000 100 0 0 10 0
   1: 00000000:08EB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 41002 1 0000000000000000 100 0 0 10 0
   2: 0A01A8C0:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41003 1 0000000000000000 100 0 0 10 0
   3: 0100007F:1E14 0100007F:C350 01 00000000:00000000 00:00000000 00000000  1000        0 41004 1 0000000000000000 100 0 0 10 0
   4: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 41005 1 0000000000000000 100 0 0 10 0
   5: 0100007F:0BB8 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41006 1 0000000000000000 100 0 0 10 0
`

// P2 /proc/net/tcp6。
const p2TCP6 = `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:1FA0 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 51001 1 0000000000000000 100 0 0 10 0
   1: 00000000000000000000000001000000:4965 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 51002 1 0000000000000000 100 0 0 10 0
   2: 0000000000000000FFFF00000100007F:2382 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 51003 1 0000000000000000 100 0 0 10 0
   3: 5C117AFD0000E0A10000000005000000:1F40 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 51004 1 0000000000000000 100 0 0 10 0
   4: 00000000000000000000000000000000:0BB8 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 51005 1 0000000000000000 100 0 0 10 0
`

var wantP1 = []Listen{
	{Port: 18789, Bind: BindLoopback, Inodes: []uint64{41001}, Loopback: true},
	{Port: 2283, Bind: BindAll, Inodes: []uint64{41002}},
	{Port: 8080, Bind: BindIP, IP: "192.168.1.10", Inodes: []uint64{41003}},
	{Port: 22, Bind: BindAll, Inodes: []uint64{41005}},
	{Port: 3000, Bind: BindLoopback, Inodes: []uint64{41006}, Loopback: true},
}

func eqListen(a, b Listen) bool {
	if a.Port != b.Port || a.Bind != b.Bind || a.IP != b.IP || a.Loopback != b.Loopback || len(a.Inodes) != len(b.Inodes) {
		return false
	}
	for j := range a.Inodes {
		if a.Inodes[j] != b.Inodes[j] {
			return false
		}
	}
	return true
}

var wantP2 = []Listen{
	{Port: 8096, Bind: BindAll, Inodes: []uint64{51001}},
	{Port: 18789, Bind: BindLoopback, Inodes: []uint64{51002}, Loopback: true},
	{Port: 9090, Bind: BindLoopback, Inodes: []uint64{51003}, Loopback: true}, // ::ffff:127.0.0.1
	{Port: 8000, Bind: BindIP, IP: "fd7a:115c:a1e0::5", Inodes: []uint64{51004}},
	{Port: 3000, Bind: BindAll, Inodes: []uint64{51005}},
}

func TestParseProcNet(t *testing.T) {
	cases := []struct {
		name string
		in   string
		v6   bool
		want []Listen
	}{
		{"tcp", p1TCP, false, wantP1},
		{"tcp6", p2TCP6, true, wantP2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseProcNet(strings.NewReader(tc.in), tc.v6)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d rows, want %d: %+v", len(got), len(tc.want), got)
			}
			for i := range got {
				if !eqListen(got[i], tc.want[i]) {
					t.Errorf("row %d = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestMergeListens(t *testing.T) {
	v4, _ := ParseProcNet(strings.NewReader(p1TCP), false)
	v6, _ := ParseProcNet(strings.NewReader(p2TCP6), true)
	got := MergeListens(append(v4, v6...))
	wantPorts := []int{22, 2283, 3000, 8000, 8080, 8096, 9090, 18789}
	if len(got) != len(wantPorts) {
		t.Fatalf("merged %d rows, want %d: %+v", len(got), len(wantPorts), got)
	}
	for i, p := range wantPorts {
		if got[i].Port != p {
			t.Fatalf("row %d port = %d, want %d (sorted ascending)", i, got[i].Port, p)
		}
	}
	// 18789: loopback in both tables, inodes merged ascending.
	l := got[7]
	if l.Port != 18789 || l.Bind != BindLoopback || len(l.Inodes) != 2 || l.Inodes[0] != 41001 || l.Inodes[1] != 51002 {
		t.Fatalf("18789 = %+v", l)
	}
	// 3000: loopback (v4) + all (v6) → all (D13); the loopback socket is still noted.
	if got[2].Port != 3000 || got[2].Bind != BindAll || !got[2].Loopback {
		t.Fatalf("3000 = %+v, want all with Loopback kept", got[2])
	}
	// A port bound to the loopback and to one other address stays a BindIP
	// row with that address, and keeps the loopback mark: tailscale serve
	// on <tailnet-ip>:<port> must not hide the service on 127.0.0.1:<port>.
	got = MergeListens([]Listen{
		{Port: 8096, Bind: BindLoopback, Inodes: []uint64{7}},
		{Port: 8096, Bind: BindIP, IP: "100.64.0.1", Inodes: []uint64{8}},
	})
	if len(got) != 1 || got[0].Bind != BindIP || got[0].IP != "100.64.0.1" || !got[0].Loopback {
		t.Fatalf("loopback + ip merge = %+v", got)
	}
	// A port with no loopback socket does not get the mark.
	got = MergeListens([]Listen{
		{Port: 8081, Bind: BindIP, IP: "192.168.1.10", Inodes: []uint64{9}},
		{Port: 8081, Bind: BindAll, Inodes: []uint64{10}},
	})
	if len(got) != 1 || got[0].Bind != BindAll || got[0].Loopback {
		t.Fatalf("ip + all merge = %+v", got)
	}
}

func writeProc(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestSystemListeners(t *testing.T) {
	root := writeProc(t, map[string]string{
		"net/tcp":  p1TCP,
		"net/tcp6": p2TCP6,
	})
	got, err := System{ProcRoot: root}.Listeners(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := MergeListens(append(wantP1, wantP2...))
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range got {
		if !eqListen(got[i], want[i]) {
			t.Errorf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	// tcp6 missing: v4 alone still works (sorted by port).
	root4 := writeProc(t, map[string]string{"net/tcp": p1TCP})
	got4, err := System{ProcRoot: root4}.Listeners(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got4) != 5 || got4[0].Port != 22 || got4[4].Port != 18789 {
		t.Fatalf("v4-only = %+v", got4)
	}

	// no /proc at all: ErrNoProc and nothing else.
	if _, err := (System{ProcRoot: filepath.Join(t.TempDir(), "empty")}).Listeners(context.Background()); err != ErrNoProc {
		t.Fatalf("err = %v, want ErrNoProc", err)
	}
}

// TestProcesses builds the P3 fake process tree and expects the inode map.
func TestProcesses(t *testing.T) {
	root := t.TempDir()
	mk := func(pid string, fds map[string]string, comm, exe string, perm0 bool) {
		fdDir := filepath.Join(root, pid, "fd")
		if err := os.MkdirAll(fdDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for fd, target := range fds {
			if err := os.Symlink(target, filepath.Join(fdDir, fd)); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(root, pid, "comm"), []byte(comm), 0o644); err != nil {
			t.Fatal(err)
		}
		if exe != "" {
			if err := os.Symlink(exe, filepath.Join(root, pid, "exe")); err != nil {
				t.Fatal(err)
			}
		}
		if perm0 {
			// Restore readability on cleanup so the temp dir is removable.
			t.Cleanup(func() { _ = os.Chmod(fdDir, 0o755) })
			if err := os.Chmod(fdDir, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("101", map[string]string{"3": "socket:[41001]"}, "node\n", "/usr/bin/node", false)
	mk("102", map[string]string{"7": "socket:[41005]"}, "sshd\n", "/usr/sbin/sshd", false)
	// 104's binary was replaced while running: the kernel keeps " (deleted)"
	// on the exe link, which must be stripped before comparing.
	mk("104", map[string]string{"4": "socket:[41009]"}, "hearth\n", "/opt/hearth (deleted)", false)
	// 103/fd is unreadable (a root process); contributes nothing. Running as
	// root can read it, but it holds no sockets either way.
	mk("103", nil, "rootproc\n", "", true)
	if err := os.WriteFile(filepath.Join(root, "notapid"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := System{ProcRoot: root}.Processes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[uint64]Proc{
		41001: {Name: "node", Exe: "/usr/bin/node"},
		41005: {Name: "sshd", Exe: "/usr/sbin/sshd"},
		41009: {Name: "hearth", Exe: "/opt/hearth"},
	}
	if len(got) != len(want) {
		t.Fatalf("processes = %v, want %v", got, want)
	}
	for ino, p := range want {
		if got[ino] != p {
			t.Errorf("process %d = %+v, want %+v", ino, got[ino], p)
		}
	}
}

func TestSelfPorts(t *testing.T) {
	ls := []Listen{
		{Port: 5291, Bind: BindLoopback, Inodes: []uint64{11}},
		{Port: 7794, Bind: BindLoopback, Inodes: []uint64{12, 13}},
		{Port: 8080, Bind: BindAll, Inodes: []uint64{14}},
	}
	procs := map[uint64]Proc{
		11: {Name: "python"},
		12: {Name: "other", Exe: "/usr/bin/other"},
		13: {Name: "hearth", Exe: "/opt/hearth"},
		14: {Name: "hearth", Exe: "/opt/hearth-old-copy"}, // same comm, other binary
	}
	got := SelfPorts(ls, procs, "/opt/hearth")
	if len(got) != 1 || !got[7794] {
		t.Fatalf("SelfPorts = %v, want {7794}", got)
	}
	if got := SelfPorts(ls, procs, ""); len(got) != 0 {
		t.Fatalf("SelfPorts with empty exe = %v, want none", got)
	}
}
