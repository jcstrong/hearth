package hoststat

import (
	"fmt"
	"time"
)

// The kernel's files, written by hand in their real layout and format with
// made-up values: the hostname is box, the processor is an example, the
// containers are called what they do. fixtureFiles is the first frame and
// fixtureTick2 the files that changed five seconds later, so that the rates
// have something to compare.
//
// None of this has been checked against a real Linux: the formats come from
// the kernel's documentation. A run on a real machine is where they get
// compared (see the Linux-only test in real_linux_test.go).

var fixtureDirs = []string{
	"sys/class/net/lo",
	"sys/class/net/eth0/device",
	"sys/class/net/wlan0/device",
	"sys/class/net/docker0",
	"sys/class/net/veth1a2b3c4",
	"sys/class/net/tailscale0",
}

// procStat is one line of /proc/<pid>/stat with the columns this package
// reads in their places and what a real line has around them. A hundred
// clock ticks are a second of one processor.
func procStat(pid int, name string, utime, stime, start, rss uint64) string {
	return fmt.Sprintf("%d (%s) S 0 %d %d 0 -1 4194560 1234 0 0 0 %d %d 0 0 20 0 4 0 %d 123456789 %d 18446744073709551615 0 0 0 0 0 0 0 0 0 0 0 0 17 0 0 0 0 0 0\n",
		pid, name, pid, pid, utime, stime, start, rss)
}

// fixtureProcs is the process table of the first frame, and procTick2 the
// lines that changed five seconds later: node (worker) took seven and a half
// seconds of processor time on several threads, hearth 0.15 s, database
// 0.06 s, the rest none. The process 999 ended, 1000 started, and 777 is the
// pid of another process in the second frame.
var fixtureProcs = map[string]string{
	"proc/1/stat":   procStat(1, "systemd", 1200, 800, 5, 2000),
	"proc/300/stat": procStat(300, "database", 500, 300, 60, 204800),
	"proc/421/stat": procStat(421, "hearth", 1200, 800, 90, 40960),
	"proc/512/stat": procStat(512, "node (worker)", 9000, 1000, 100, 102400),
	"proc/600/stat": procStat(600, "cron", 700, 200, 110, 1500),
	"proc/700/stat": procStat(700, "sshd", 300, 100, 120, 1500),
	"proc/777/stat": procStat(777, "old one", 10, 5, 130, 300),
	"proc/999/stat": procStat(999, "short-lived", 1, 1, 140, 100),
}

var procTick2 = map[string]string{
	"proc/300/stat": procStat(300, "database", 505, 301, 60, 204800),
	"proc/421/stat": procStat(421, "hearth", 1210, 805, 90, 40960),
	"proc/512/stat": procStat(512, "node (worker)", 9750, 1000, 100, 102400),
	"proc/777/stat": procStat(777, "new one", 0, 0, 9999, 50),
	// 999 is gone.
	"proc/1000/stat": procStat(1000, "late", 0, 0, 150, 100),
}

// fixtureFiles is the first frame. Every file ends in a newline, as the kernel
// writes them.
var fixtureFiles = map[string]string{
	// Aggregate line, one line per processor (the name is the line's count of
	// them), then the counters this package does not read: user nice system
	// idle iowait irq softirq steal guest guest_nice.
	"proc/stat": `cpu  74224 2148 29650 4838051 3120 0 1988 0 0 0
cpu0 18321 520 7420 1209510 812 0 520 0 0 0
cpu1 18410 540 7405 1209515 760 0 492 0 0 0
cpu2 18800 548 7412 1209513 782 0 488 0 0 0
cpu3 18693 540 7413 1209513 766 0 488 0 0 0
intr 48395820 0 0 0 0 0 0 0 0 1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0
ctxt 91230045
btime 1763280000
processes 154321
procs_running 2
procs_blocked 0
softirq 13001120 0 2210 310 0 0 0 0 0 0 12998400
`,
	// Key, a tab, a colon, a tab, the value. Only the model name is read.
	"proc/cpuinfo": `processor	: 0
vendor_id	: GenuineIntel
cpu family	: 6
model		: 158
model name	: Example CPU E4-2400 @ 2.40GHz
stepping	: 10
microcode	: 0xea
cpu MHz		: 2400.000
cache size	: 8192 KB
physical id	: 0
siblings	: 4
core id		: 0
cpu cores	: 4
apicid		: 0
initial apicid	: 0
fpu		: yes
fpu_exception	: yes
cpuid level	: 22
wp		: yes
flags		: fpu vme de pse tsc msr pae mce cx8
bugs		:
bogomips	: 4800.00
clflush size	: 64
cache_alignment	: 64
address sizes	: 39 bits physical
power management:

processor	: 1
vendor_id	: GenuineIntel
cpu family	: 6
model		: 158
model name	: Example CPU E4-2400 @ 2.40GHz
`,
	// load1 load5 load15, running/total tasks, the last pid.
	"proc/loadavg": "0.52 0.41 0.33 1/312 15432\n",
	// Every line is a name, a colon and a number in kB (1024 bytes).
	"proc/meminfo": `MemTotal:       16256384 kB
MemFree:         1924000 kB
MemAvailable:    8300000 kB
Buffers:          210000 kB
Cached:          5400000 kB
SwapCached:            0 kB
Active:          4200000 kB
Inactive:        3100000 kB
Active(anon):    2345678 kB
Inactive(anon):        0 kB
Active(file):    1854322 kB
Inactive(file):  1245678 kB
Unevictable:           0 kB
Mlocked:               0 kB
SwapTotal:       1953124 kB
SwapFree:        1953124 kB
Dirty:               128 kB
Writeback:             0 kB
AnonPages:       2345678 kB
Mapped:           345678 kB
Shmem:            345678 kB
KReclaimable:     390000 kB
Slab:             789012 kB
SReclaimable:     390000 kB
SUnreclaim:       399012 kB
KernelStack:       16384 kB
PageTables:        24576 kB
`,
	// Seconds since boot, then the seconds the processors spent idle.
	"proc/uptime": "2015040.72 4021180.55\n",
	// major minor name reads read-merges sectors-read ms-reading writes
	// write-merges sectors-written ms-writing, then the rest.
	"proc/diskstats": `   7       0 loop0 12 0 48 0 0 0 0 0 0 24 0 0 0 0 0 0
   8       0 sda 91230 10345 4821930 45120 120345 5012 30105870 198230 0 81120 243450 0 0 0 0 0 0
   8       1 sda1 310 210 10240 12 5 0 8 0 0 20 12 0 0 0 0 0 0
   8      16 sdb 120 0 10368000 40 12345 2340 10368000 98760 0 10120 98900 0 0 0 0 0 0
   8      17 sdb1 100 0 10360000 30 12300 2300 10360000 98500 0 10000 98600 0 0 0 0 0 0
  11       0 sr0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0
 252       0 dm-0 1021 180 6794 38 9823 1910 296384 5230 0 2860 5280 0 0 0 0 0 0
 253       0 nvme0n1 512340 43210 8192000 98765 890123 1234 35604928 198765 0 120345 297510 0 0 0 0 0 0
 253       1 nvme0n1p1 1024 0 16384 120 512 0 4096 30 0 80 150 0 0 0 0 0 0
 253       2 nvme0n1p2 511316 43210 8175616 98645 889611 1234 35600832 198735 0 120265 297360 0 0 0 0 0 0
 254       0 zram0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0
 259       0 md0 500 0 8000 20 480 0 7680 16 0 18 36 0 0 0 0 0 0
`,
	// Two header lines, then per interface: the name, a colon, eight receive
	// counters, eight transmit counters. The bytes are the first of each half.
	"proc/net/dev": `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 4123456789 2198765    0    0    0     0          0         0 4123456789 2198765    0    0    0     0       0          0
  eth0: 987654321098 654321987    0    0    0     0          0         0 543210987654 498765432    0    0    0     0       0          0
 wlan0: 12345678901 98765432    0    0    0     0          0         0 9876543210 87654321    0    0    0     0       0          0
docker0: 123456789 1234567    0    0    0     0          0         0 987654321 9876543    0    0    0     0       0          0
veth1a2b3c4: 100100 1001    0    0    0     0          0         0 200200 2002    0    0    0     0       0          0
tailscale0: 555555 5555    0    0    0     0          0         0 444444 4444    0    0    0     0       0          0
`,
	// device mountpoint fstype options dump pass; \040 and the other escapes
	// stand in for whitespace in the first two.
	"proc/self/mounts": `sysfs /sys sysfs rw,nosuid,nodev,noexec,relatime 0 0
proc /proc proc rw,nosuid,nodev,noexec,relatime 0 0
udev /dev devtmpfs rw,nosuid,relatime,size=8123456k,nr_inodes=2030864,mode=755 0 0
devpts /dev/pts devpts rw,nosuid,noexec,relatime,gid=5,mode=620,ptmxmode=000 0 0
tmpfs /run tmpfs rw,nosuid,nodev,noexec,relatime,size=1629440k,mode=755 0 0
/dev/mapper/ubuntu--vg-ubuntu--lv / ext4 rw,relatime,discard 0 0
securityfs /sys/kernel/security securityfs rw,nosuid,nodev,noexec,relatime 0 0
/dev/mapper/ubuntu--vg-ubuntu--lv /tmp ext4 rw,relatime,discard 0 0
/dev/mapper/ubuntu--vg-ubuntu--lv /var/tmp ext4 rw,relatime,discard 0 0
/dev/nvme0n1p2 /boot ext4 rw,relatime 0 0
/dev/nvme0n1p1 /boot/efi vfat rw,relatime,fmask=0077,dmask=0077,shortname=mixed,utf8,errors=remount-ro 0 0
/dev/sda1 /mnt/data ext4 rw,relatime 0 0
/dev/sdb1 /mnt/My\040Disk ext4 rw,relatime 0 0
/dev/sdc1 /mnt/backup zfs rw,xattr,posixacl 0 0
rpool/ROOT/ubuntu_1234 /var/lib zfs rw,xattr,posixacl 0 0
nas.example:/exports/media /mnt/media nfs4 rw,relatime,vers=4.2 0 0
/dev/fuse /mnt/merged fuse.mergerfs rw,nosuid,nodev,relatime,user_id=0,group_id=0 0 0
cgroup2 /sys/fs/cgroup cgroup2 rw,nosuid,nodev,noexec,relatime,nsdelegate,memory_recursiveprot 0 0
mqueue /dev/mqueue mqueue rw,nosuid,nodev,noexec,relatime 0 0
/dev/loop0 /snap/core20/1974 squashfs ro,nodev,relatime,errors=continue 0 0
overlay /var/lib/docker/overlay2/7f1a/merged overlay rw,relatime 0 0
portal /run/user/1000/doc fuse.portal rw,nosuid,nodev,relatime,user_id=1000,group_id=1000 0 0
`,
	"proc/sys/kernel/osrelease": "6.8.0-31-generic\n",
	// KEY=value; quotes are optional.
	"etc/os-release": `NAME="Ubuntu"
VERSION="24.04.1 LTS (Noble Numbat)"
ID=ubuntu
ID_LIKE=debian
PRETTY_NAME="Ubuntu 24.04.1 LTS"
VERSION_ID="24.04"
VERSION_CODENAME=noble
UBUNTU_CODENAME=noble
HOME_URL="https://www.ubuntu.com/"
SUPPORT_URL="https://help.ubuntu.com/"
BUG_REPORT_URL="https://bugs.launchpad.net/ubuntu/"
`,
	"sys/fs/cgroup/cgroup.controllers": "cpuset cpu io memory hugetlb pids rdma misc\n",
	// Rootful Docker, with a memory limit.
	"sys/fs/cgroup/system.slice/docker-0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef.scope/memory.current": "52428800\n",
	"sys/fs/cgroup/system.slice/docker-0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef.scope/memory.max":     "268435456\n",
	"sys/fs/cgroup/system.slice/docker-0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef.scope/memory.stat": `anon 31457280
file 20971520
kernel 1048576
sock 0
shmem 0
file_mapped 0
file_dirty 0
file_writeback 0
swapcached 0
anon_thp 0
file_thp 0
shmem_thp 0
inactive_anon 0
active_anon 31457280
inactive_file 8388608
active_file 12582912
unevictable 0
slab_reclaimable 524288
slab_unreclaimable 524288
slab 1048576
`,
	// Rootful Docker, without one: memory.max says max.
	"sys/fs/cgroup/system.slice/docker-fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210.scope/memory.current": "734003200\n",
	"sys/fs/cgroup/system.slice/docker-fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210.scope/memory.max":     "max\n",
	"sys/fs/cgroup/system.slice/docker-fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210.scope/memory.stat": `anon 734003200
file 0
kernel 4096
inactive_anon 0
active_anon 734003200
inactive_file 0
active_file 0
slab 4096
`,
}

// fixtureTick2 is the machine five seconds on: the processors were 60% busy
// (1000 ticks, 400 of them idle), 3072 sectors were read and 6144 written,
// eth0 moved 5 MB in and 1 MB out and wlan0 500 kB in and 250 kB out, and
// 20 MB of memory got taken. The virtual interfaces moved bytes too, which
// must not show.
var fixtureTick2 = map[string]string{
	"proc/stat": `cpu  74624 2148 29850 4838451 3120 0 1988 0 0 0
cpu0 18421 520 7470 1209610 812 0 520 0 0 0
cpu1 18510 540 7455 1209615 760 0 492 0 0 0
cpu2 18900 548 7462 1209613 782 0 488 0 0 0
cpu3 18793 540 7463 1209613 766 0 488 0 0 0
intr 48405820 0 0 0 0 0 0 0 0 1 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0
ctxt 91245045
btime 1763280000
processes 154421
procs_running 2
procs_blocked 0
softirq 13012120 0 2210 310 0 0 0 0 0 0 12999400
`,
	"proc/meminfo": `MemTotal:       16256384 kB
MemFree:         1904000 kB
MemAvailable:    8280000 kB
Buffers:          210000 kB
Cached:          5420000 kB
SwapCached:            0 kB
Active:          4220000 kB
Inactive:        3100000 kB
Active(anon):    2365678 kB
Inactive(anon):        0 kB
Active(file):    1854322 kB
Inactive(file):  1255678 kB
Unevictable:           0 kB
Mlocked:               0 kB
SwapTotal:       1953124 kB
SwapFree:        1953124 kB
Dirty:               128 kB
Writeback:             0 kB
AnonPages:       2365678 kB
Mapped:           345678 kB
Shmem:            345678 kB
KReclaimable:     390000 kB
Slab:             789012 kB
SReclaimable:     390000 kB
SUnreclaim:       399012 kB
KernelStack:       16384 kB
PageTables:        24576 kB
`,
	"proc/diskstats": `   7       0 loop0 12 0 48 0 0 0 0 0 0 24 0 0 0 0 0 0
   8       0 sda 91430 10345 4823978 45140 120845 5012 30109966 198430 0 81520 243850 0 0 0 0 0 0
   8       1 sda1 310 210 10240 12 5 0 8 0 0 20 12 0 0 0 0 0 0
   8      16 sdb 121 0 10369024 40 12345 2340 10368000 98760 0 10124 98900 0 0 0 0 0 0
   8      17 sdb1 100 0 10360000 30 12300 2300 10360000 98500 0 10000 98600 0 0 0 0 0 0
  11       0 sr0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0
 252       0 dm-0 1121 180 8834 48 9923 1910 298432 5330 0 4860 6280 0 0 0 0 0 0
 253       0 nvme0n1 512340 43210 8192000 98765 890227 1234 35606976 198865 0 120449 297610 0 0 0 0 0 0
 253       1 nvme0n1p1 1024 0 16384 120 512 0 4096 30 0 80 150 0 0 0 0 0 0
 253       2 nvme0n1p2 511316 43210 8175616 98645 889715 1234 35602928 198835 0 120369 297460 0 0 0 0 0 0
 254       0 zram0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0
 259       0 md0 500 0 8000 20 480 0 7680 16 0 18 36 0 0 0 0 0 0
`,
	"proc/net/dev": `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 4223456789 2208765    0    0    0     0          0         0 4223456789 2208765    0    0    0     0       0          0
  eth0: 987659321098 654621987    0    0    0     0          0         0 543211987654 498865432    0    0    0     0       0          0
 wlan0: 12346178901 98865432    0    0    0     0          0         0 9876793210 87754321    0    0    0     0       0          0
docker0: 987654321 87654321    0    0    0     0          0         0 9876543210 87654321    0    0    0     0       0          0
veth1a2b3c4: 880100 9001    0    0    0     0          0         0 8800200 9002    0    0    0     0       0          0
tailscale0: 7755555 77555    0    0    0     0          0         0 444444 4444    0    0    0     0       0          0
`,
	"proc/uptime": "2015045.73 4021190.55\n",
}

// dockerListJSON is GET /containers/json?all=1 as the daemon sends it: every
// container it knows, newest first, with the fields this package keeps among
// the rest.
const dockerListJSON = `[
 {"Id":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","Names":["/worker"],"Image":"example/worker:latest","State":"paused","Status":"Up 5 hours (Paused)","Ports":[],"Labels":{}},
 {"Id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Names":["/cache"],"Image":"redis:7","State":"exited","Status":"Exited (0) 2 hours ago","Ports":[],"Labels":{}},
 {"Id":"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210","Names":["/db"],"Image":"postgres:16","State":"running","Status":"Up 3 days","Ports":[{"PrivatePort":5432,"Type":"tcp"}],"Labels":{}},
 {"Id":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","Names":["/web","/site"],"Image":"nginx:1.27","State":"running","Status":"Up 3 days","Ports":[{"IP":"0.0.0.0","PrivatePort":80,"PublicPort":8080,"Type":"tcp"}],"Labels":{}}
]`

// statfsTable is what statfs answers per mount point: 1 KiB blocks. The root
// filesystem keeps 60,000,000 blocks in reserve (Bfree is above Bavail).
var statfsTable = map[string]fsStats{
	"/":            {Bsize: 1024, Blocks: 520000000, Bfree: 300000000, Bavail: 240000000},
	"/boot":        {Bsize: 1024, Blocks: 1000000, Bfree: 700000, Bavail: 650000},
	"/boot/efi":    {Bsize: 1024, Blocks: 500000, Bfree: 350000, Bavail: 350000},
	"/mnt/My Disk": {Bsize: 1024, Blocks: 2000000000, Bfree: 1000000000, Bavail: 1000000000},
	"/mnt/backup":  {Bsize: 1024, Blocks: 4000000000, Bfree: 1500000000, Bavail: 1500000000},
	"/mnt/data":    {Bsize: 1024, Blocks: 1953125000, Bfree: 976562500, Bavail: 976562500},
	"/mnt/media":   {Bsize: 4096, Blocks: 2250000000, Bfree: 1250000000, Bavail: 1250000000},
	"/mnt/merged":  {Bsize: 1024, Blocks: 4000000000, Bfree: 2500000000, Bavail: 2500000000},
	"/var/lib":     {Bsize: 1024, Blocks: 4000000000, Bfree: 3000000000, Bavail: 3000000000},
}

// The four containers of dockerListJSON, by name, with their ids.
const (
	idWeb    = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	idDB     = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	idCache  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	idWorker = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// frameStart is the clock's first answer; a frame is five seconds after the
// one before.
var frameStart = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
