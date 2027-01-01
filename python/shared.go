package python

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mind-vm/thinkit/python/internal/wire"
)

// Shared processes run many scripts at the same time, see
// PoolConfig.Processes. Every message carries the number of its run.
//
// What one script can do to the others in its process: if the interpreter
// fails fatally or holds far more memory than all of them may, the process
// ends. An operation that does not stop only keeps the process from getting
// new scripts; it ends when the others are done.

const sharedMemory = "the scripts of a shared process held too much memory"

// ---- in the process ----

// hub is the shared process's side: it hands messages to the runs.
type hub struct {
	mu  sync.Mutex // guards out
	out io.Writer

	sources sources
	sigs    sync.Map // parsed signatures by text
	maxHeap atomic.Int64

	runMu  sync.Mutex
	runs   map[uint64]*worker
	mem    int64 // sum of the memory limits
	maxMem int64 // the highest so far
}

func (h *hub) send(id uint64, kind byte, fields ...any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return wire.WriteTagged(h.out, id, kind, fields...)
}

func (h *hub) serve(in io.Reader, filtered bool) {
	var first worker // knows how to read the modules
	go h.watchMemory()
	if wire.WriteFrame(h.out, msgHello, sharedVersion, filtered) != nil {
		return
	}
	r := bufio.NewReader(in)
	for {
		kind, body, err := wire.ReadFrame(r, func() int64 { return 1 << 30 })
		if err != nil {
			return // the application closed the pipe or died
		}
		if kind == msgInit {
			first.init(body)
			continue
		}
		id, kind, body, err := wire.Untag(body)
		if err != nil {
			os.Exit(1)
		}
		h.runMu.Lock()
		w := h.runs[id]
		if kind == msgRun {
			ctx, cancel := context.WithCancel(context.Background())
			w = &worker{hub: h, id: id, cancel: cancel, modules: first.modules, sources: &h.sources, programs: map[string]*Program{}, sigs: map[string]*hostFunc{}}
			h.runs[id] = w
			go h.run(w, workerJob{ctx, body})
		} else if w != nil { // otherwise the run has just ended
			w.handle(kind, body)
		}
		h.runMu.Unlock()
	}
}

func (h *hub) run(w *worker, j workerJob) {
	if err := w.job(j); err != nil {
		fmt.Fprintln(os.Stderr, "gpy worker:", err)
		os.Exit(1)
	}
	h.runMu.Lock()
	delete(h.runs, w.id)
	idle := len(h.runs) == 0
	h.runMu.Unlock()
	if idle && heapBytes() > 32<<20 {
		debug.FreeOSMemory()
	}
}

// reserve adds the memory limit of a run, or takes it back.
func (h *hub) reserve(mem int64) {
	h.runMu.Lock()
	defer h.runMu.Unlock()
	h.mem += mem
	h.maxHeap.Store(maxHeap(h.mem))
	if h.mem > h.maxMem { // not for every run: it stops all of them for a moment
		h.maxMem = h.mem
		debug.SetMemoryLimit(2*h.mem + 64<<20)
		limitData(maxResident(h.mem) + 128<<20)
	}
}

// watchMemory is worker.watchMemory for all runs together. The limit falls when
// one ends, but its memory is still there: only what remains after a collection
// is held by the others.
func (h *hub) watchMemory() {
	for {
		time.Sleep(20 * time.Millisecond)
		if m := h.maxHeap.Load(); m > 0 && heapBytes() > m {
			if runtime.GC(); heapBytes() > h.maxHeap.Load() {
				os.Exit(exitMemory)
			}
		}
	}
}

// ---- in the application ----

// sharing is what the application knows about a shared process.
type sharing struct {
	// guarded by Pool.mu
	active  int
	retired bool // gets no new scripts and ends after the last one

	mem    atomic.Int64 // sum of the memory limits of its runs
	maxMem atomic.Int64 // the highest so far: memory is given back late
	mu     sync.Mutex
	lines  map[uint64]*line
	last   uint64
	ended  bool
}

// line is the application's end of the connection to one run.
type line struct {
	w      *proc
	id     uint64 // 0 if the process runs one script at a time
	frames chan frame

	// A shared process has one reader for all runs. It must not wait for a run
	// that is busy with a host function or its output, so it queues.
	mu        sync.Mutex
	queue     []frame
	size      int64 // of the queue
	limit     int64 // of a message
	closed    bool
	more      chan struct{}
	done      chan struct{}
	mem       int64
	abandoned bool
}

func (l *line) shared() bool { return l.id != 0 }

// open registers a run.
func (w *proc) open(mem int64) *line {
	s := w.shared
	l := &line{w: w, frames: make(chan frame), more: make(chan struct{}, 1), done: make(chan struct{}), mem: mem}
	s.mu.Lock()
	s.last++
	l.id = s.last
	l.closed = s.ended
	s.lines[l.id] = l
	sum := s.mem.Add(mem)
	s.maxMem.Store(max(s.maxMem.Load(), sum))
	s.mu.Unlock()
	go l.pump()
	return l
}

// close forgets a run. What still arrives for it is dropped.
func (l *line) close() {
	s := l.w.shared
	s.mu.Lock()
	delete(s.lines, l.id)
	if !l.abandoned {
		s.mem.Add(-l.mem)
	}
	s.mu.Unlock()
	close(l.done)
}

// abandon gives up a run that does not stop.
func (l *line) abandon() {
	if l.shared() {
		l.abandoned = true
	} else {
		l.w.kill()
	}
}

// allow sets the size of the largest message the worker may send.
func (l *line) allow(n int64) {
	if !l.shared() {
		l.w.limit.Store(n)
		return
	}
	l.mu.Lock()
	l.limit = n
	l.mu.Unlock()
	s := l.w.shared
	s.mu.Lock()
	l.w.limit.Store(max(l.w.limit.Load(), n+16))
	s.mu.Unlock()
}

// memory is what the scripts of the process may hold together.
func (l *line) memory(own int64) int64 {
	if l.shared() {
		return l.w.shared.maxMem.Load()
	}
	return own
}

func (l *line) send(kind byte, fields ...any) error {
	if !l.shared() {
		return l.w.send(kind, fields...)
	}
	w := l.w
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	w.in.SetWriteDeadline(time.Now().Add(sendTimeout))
	err := wire.WriteTagged(w.in, l.id, kind, fields...)
	if errors.As(err, new(*os.PathError)) {
		w.kill() // a part may have been sent, the others cannot go on
	}
	return err
}

// deliver hands a message to its run.
func (s *sharing) deliver(body []byte) error {
	id, kind, body, err := wire.Untag(body)
	if err != nil {
		return err
	}
	s.mu.Lock()
	l, last := s.lines[id], s.last
	s.mu.Unlock()
	if l == nil {
		if id == 0 || id > last {
			return errors.New("invalid message: run")
		}
		return nil // it was closed
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	// A run that keeps to its limits stays far below this, even if nobody
	// takes its output for a while. Small messages count by their number.
	if l.size += int64(len(body)); int64(len(body)) > l.limit || l.size > 4*l.limit || int64(len(l.queue)) > l.limit/8 {
		return wire.ErrSize
	}
	l.queue = append(l.queue, frame{kind, body})
	l.wake()
	return nil
}

func (l *line) wake() {
	select {
	case l.more <- struct{}{}:
	default:
	}
}

// end tells all runs that the process has ended.
func (s *sharing) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
	for _, l := range s.lines {
		l.mu.Lock()
		l.closed = true
		l.wake()
		l.mu.Unlock()
	}
}

// pump moves the queue to frames and closes it at the end of the process.
func (l *line) pump() {
	defer close(l.frames)
	for {
		l.mu.Lock()
		q, closed := l.queue, l.closed
		l.queue, l.size = nil, 0
		l.mu.Unlock()
		for _, f := range q {
			select {
			case l.frames <- f:
			case <-l.done:
				return
			}
		}
		if len(q) > 0 {
			continue
		}
		if closed {
			return
		}
		select {
		case <-l.more:
		case <-l.done:
			return
		}
	}
}

// ---- in the pool ----

// place finds the shared process with the fewest scripts and opens a run
// there. Missing processes are started first.
func (p *Pool) place(ctx context.Context, mem int64) (*line, error) {
	for {
		p.mu.Lock()
		w := p.leastBusy()
		if w != nil && (len(p.shared) == p.cfg.Processes || w.shared.active == 0) {
			defer p.mu.Unlock()
			w.shared.active++
			if w.runs++; w.runs >= p.cfg.MaxRuns {
				p.retire(w)
			}
			return w.open(mem), nil
		}
		p.mu.Unlock()
		if err := p.startShared(ctx); err != nil {
			return nil, err
		}
	}
}

func (p *Pool) leastBusy() (best *proc) {
	for _, w := range p.shared {
		if w.alive() && (best == nil || w.shared.active < best.shared.active) {
			best = w
		}
	}
	return best
}

// startShared starts one process if one is missing.
func (p *Pool) startShared(ctx context.Context) error {
	select {
	case p.starting <- struct{}{}:
	case <-ctx.Done():
		return &LimitError{Kind: "canceled", Cause: ctx.Err()}
	}
	defer func() { <-p.starting }()
	p.mu.Lock()
	p.shared = slices.DeleteFunc(p.shared, func(w *proc) bool { return !w.alive() })
	missing := len(p.shared) < p.cfg.Processes
	p.mu.Unlock()
	if !missing {
		return nil
	}
	w, err := p.start(ctx, (p.cfg.MaxConcurrent+p.cfg.Processes-1)/p.cfg.Processes)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if w.alive() { // otherwise unshare was already called
		p.shared = append(p.shared, w)
	}
	return nil
}

// fillShared starts all processes that are missing.
func (p *Pool) fillShared() error {
	for range p.cfg.Processes { // it does nothing if none is missing
		if err := p.startShared(p.base); err != nil {
			return err
		}
	}
	return nil
}

// unshare takes a process out of those that get new scripts.
func (p *Pool) unshare(w *proc) {
	p.shared = slices.DeleteFunc(p.shared, func(x *proc) bool { return x == w })
}

// retire replaces a process without disturbing the scripts in it.
func (p *Pool) retire(w *proc) {
	w.shared.retired = true
	p.unshare(w)
}

// useShared runs f with a run in a shared process.
func (p *Pool) useShared(l *line, script [32]byte, f func() (healthy bool, err error)) error {
	healthy := false
	defer func() { // also after a panic in a callback
		l.close()
		p.mu.Lock()
		defer p.mu.Unlock()
		w := l.w
		w.shared.active--
		if !healthy {
			p.retire(w)
		}
		if w.shared.retired && w.shared.active == 0 {
			w.kill()
		}
	}()
	var err error
	healthy, err = f()
	if errors.As(err, new(*WorkerError)) && p.base.Err() == nil || l.abandoned {
		p.suspect(script)
	}
	return err
}

// ---- suspects ----

const (
	suspectFor  = time.Hour
	maxSuspects = 10_000
)

// fingerprint identifies a script, whatever its inputs are.
func fingerprint(m *runMsg) [32]byte {
	if m.hash != "" {
		return sha256.Sum256([]byte(m.hash))
	}
	return sha256.Sum256([]byte(m.src))
}

// suspect notes a script that was running when its process ended, or that did
// not stop. Any of them may be the reason, so each runs alone from now on.
func (p *Pool) suspect(script [32]byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.suspects) >= maxSuspects {
		for k, t := range p.suspects {
			if time.Since(t) > suspectFor || len(p.suspects) >= maxSuspects {
				delete(p.suspects, k)
			}
		}
	}
	p.suspects[script] = time.Now()
}

func (p *Pool) suspected(script [32]byte) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	t, ok := p.suspects[script]
	if ok && time.Since(t) > suspectFor {
		delete(p.suspects, script)
		ok = false
	}
	return ok
}
