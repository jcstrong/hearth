package hoststat

import (
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultStatfsTimeout is how long a frame waits for the disk capacities
// unless Collector.StatfsTimeout says otherwise. It is well below the
// interval: a hung network mount costs the capacities of one frame, not the
// next frame.
const DefaultStatfsTimeout = 2 * time.Second

var (
	errStatfsBusy = errors.New("a statfs call from an earlier frame has not returned yet")
	errStatfsSlow = errors.New("statfs did not answer in time")
)

// fsStats is the part of statfs a capacity is computed from.
type fsStats struct {
	Bsize  int64  // bytes per block
	Blocks uint64 // blocks on the filesystem
	Bfree  uint64 // free blocks, the ones reserved for root included
	Bavail uint64 // free blocks for everyone else
}

// usage turns the block counts into bytes.
func (s fsStats) usage() (*Usage, error) {
	if s.Bsize <= 0 {
		return nil, errors.New("statfs reported a block size below 1")
	}
	bs := float64(s.Bsize)
	u := &Usage{
		Total: uint64(bs * float64(s.Blocks)),
		Free:  uint64(bs * float64(s.Bavail)),
	}
	if s.Blocks >= s.Bfree {
		u.Used = uint64(bs * float64(s.Blocks-s.Bfree))
	}
	u.Percent = share(u.Used, u.Free)
	return u, nil
}

// share is used over used + free, in percent and cut to 0–100; nothing over
// nothing is 0.
func share(used, free uint64) float64 {
	total := float64(used) + float64(free)
	if total <= 0 {
		return 0
	}
	return math.Min(math.Max(100*float64(used)/total, 0), 100)
}

// mountProbe says whether a statfs call for one mount point is still running.
type mountProbe struct{ inflight atomic.Bool }

// capResult is the outcome of one statfs call.
type capResult struct {
	usage *Usage
	err   error
}

// startCapacities asks statfs for every mount without waiting, so the Docker
// query can run meanwhile. Each mount point gets one call at a time: a call
// that hangs would otherwise leave a goroutine behind on every frame. The
// slots are where the answers land, and asked says which mounts got a call.
func (r *reader) startCapacities() (slots []atomic.Pointer[capResult], asked []bool) {
	mounts := r.f.Disks.Mounts
	if len(mounts) == 0 {
		return nil, nil
	}
	slots = make([]atomic.Pointer[capResult], len(mounts))
	asked = make([]bool, len(mounts))
	if r.c.probes == nil {
		r.c.probes = map[string]*mountProbe{}
	}
	var wg sync.WaitGroup
	for i := range mounts {
		p := r.c.probes[mounts[i].Mount]
		if p == nil {
			p = &mountProbe{}
			r.c.probes[mounts[i].Mount] = p
		}
		if !p.inflight.CompareAndSwap(false, true) {
			continue
		}
		asked[i] = true
		wg.Add(1)
		go func(slot *atomic.Pointer[capResult], path string, p *mountProbe) {
			defer wg.Done()
			var usage *Usage
			st, err := r.c.statfs(path)
			if err == nil {
				usage, err = st.usage()
			}
			slot.Store(&capResult{usage: usage, err: err})
			p.inflight.Store(false)
		}(&slots[i], mounts[i].Mount, p)
	}
	r.pending = make(chan struct{})
	go func() {
		wg.Wait()
		close(r.pending)
	}()
	return slots, asked
}

// waitCapacities gives the statfs calls until the timeout, then takes what has
// answered. A mount without an answer is left without a capacity, and the
// reason tells whether its call is still running or never came back.
func (r *reader) waitCapacities(slots []atomic.Pointer[capResult], asked []bool) {
	if r.pending != nil {
		timer := time.NewTimer(r.c.statfsTimeout())
		defer timer.Stop()
		select {
		case <-r.pending:
		case <-timer.C:
		}
	}
	mounts := r.f.Disks.Mounts
	live := make(map[string]bool, len(mounts))
	for i := range mounts {
		live[mounts[i].Mount] = true
		var res *capResult
		if i < len(slots) {
			res = slots[i].Load()
		}
		item := "disks.mounts[" + mounts[i].Mount + "].usage"
		switch {
		case res != nil && res.err == nil:
			mounts[i].Usage = res.usage
		case res != nil:
			r.miss(item, res.err)
		case asked[i]:
			r.miss(item, errStatfsSlow)
		default:
			r.miss(item, errStatfsBusy)
		}
	}
	for mount, p := range r.c.probes {
		if !live[mount] && !p.inflight.Load() {
			delete(r.c.probes, mount)
		}
	}
}
