package python_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mind-vm/thinkit/python"
	"github.com/mind-vm/thinkit/python/internal/wire"
)

func sharedPool(t testing.TB, processes, concurrent int) *python.Pool {
	return newPool(t, python.PoolConfig{Isolation: python.InProcess, Processes: processes, MaxConcurrent: concurrent, Queue: 1000, TenantQueue: 1000})
}

func TestSharedRunsTogether(t *testing.T) {
	const n = 40
	p := sharedPool(t, 2, n)
	pids := p.PIDs()
	if len(pids) != 2 {
		t.Fatalf("processes: %v", pids)
	}
	var in sync.WaitGroup
	in.Add(n)
	h := python.NewHost()
	must(t, h.Func("def meet(x: str) -> str", func(x string) string { in.Done(); in.Wait(); return x + "!" }))
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := fmt.Sprint("run", i)
			var out strings.Builder
			res, err := p.Run(bg, python.Job{Source: "assert 'seen' not in globals()\nseen = me\nfor i in range(100): print(me)\nmeet(me)",
				RunOptions: python.RunOptions{Host: h, Inputs: map[string]any{"me": id}, Stdout: func(s string) { out.WriteString(s) }}})
			if err != nil || res.Value != id+"!" || out.String() != strings.Repeat(id+"\n", 100) || len(res.HostCalls) != 1 {
				t.Errorf("%s: %v %v %d bytes", id, res.Value, err, out.Len())
			}
		}()
	}
	wg.Wait()
	if now := p.PIDs(); len(now) != 2 || p.Stats().WorkersStarted != 2 {
		t.Errorf("processes %v, before %v, %+v", now, pids, p.Stats())
	}
}

// The end of a process ends the scripts in it and nothing else.
func TestSharedCrash(t *testing.T) {
	p := sharedPool(t, 1, 8)
	first := p.PIDs()
	h := python.NewHost()
	var called atomic.Int32
	here, crash := make(chan bool, 8), make(chan bool)
	must(t, h.Func("def book()", func() { called.Add(1) }))
	must(t, h.Func("def wait()", func() { here <- true; <-crash }))
	job := func(i int) python.Job {
		return python.Job{Source: fmt.Sprintf("book()\nwait()\n%d", i), RunOptions: python.RunOptions{Host: h}}
	}
	errs := make(chan error, 4)
	for i := range 4 {
		go func() {
			res, err := p.Run(bg, job(i))
			if len(res.HostCalls) != 2 || res.HostCalls[0].Name != "book" {
				t.Errorf("the calls before the end are lost: %v", res.HostCalls)
			}
			errs <- err
		}()
	}
	for range 4 {
		<-here
	}
	killProcess(first[0])
	gone(t, first)
	close(crash)
	for range 4 {
		var we *python.WorkerError
		if err := <-errs; !errors.As(err, &we) {
			t.Errorf("got %v", err)
		}
	}
	if called.Load() != 4 {
		t.Errorf("scripts were repeated: %d calls", called.Load())
	}
	// Another script gets a new shared process.
	if res, err := p.Run(bg, python.Job{Source: "1 + 1"}); err != nil || res.Value != int64(2) {
		t.Fatal(res.Value, err)
	}
	if n := len(p.PIDs()); n != 1 {
		t.Fatalf("%d processes", n)
	}
	// One of those that were there now runs alone.
	if _, err := p.Run(bg, job(2)); err != nil {
		t.Fatal(err)
	}
	if n := len(p.PIDs()); n != 2 {
		t.Errorf("%d processes, want one more for the script alone", n)
	}
}

// Limits that a script reaches concern only itself.
func TestSharedLimitsConcernOne(t *testing.T) {
	p := sharedPool(t, 1, 6)
	pids := p.PIDs()
	ctx, stop := context.WithCancel(bg)
	var wg sync.WaitGroup
	for _, src := range []string{
		"while True: pass", "x = []\nwhile True: x.append('a' * 1000 + str(len(x)))", "x = 'a' * 10**12", "def f(): f()\nf()", "import re\nre.match(r'(a+)+$', 'a' * 50 + 'b')",
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				_, err := p.Run(bg, python.Job{Source: src, RunOptions: python.RunOptions{Limits: python.Limits{Memory: 32 << 20, ExecTime: 100 * time.Millisecond, Steps: python.Unlimited}}})
				if err == nil || errors.As(err, new(*python.WorkerError)) || errors.As(err, new(*python.InternalError)) {
					t.Errorf("%.20q: %v", src, err)
					return
				}
			}
		}()
	}
	for i := range 100 {
		if res, err := p.Run(bg, python.Job{Source: "sum(range(1000)) + n", RunOptions: python.RunOptions{Inputs: map[string]any{"n": i}}}); err != nil || res.Value != int64(499500+i) {
			t.Fatal(res.Value, err)
		}
	}
	stop()
	wg.Wait()
	if now := p.PIDs(); len(now) != 1 || now[0] != pids[0] {
		t.Errorf("the process was replaced: %v, before %v", now, pids)
	}
}

// evilShared is a shared process that does what the script says.
func evilShared() {
	wire.WriteFrame(os.Stdout, 'H', 102, false)
	r := bufio.NewReader(os.Stdin)
	for {
		kind, body, err := wire.ReadFrame(r, func() int64 { return 1 << 30 })
		if err != nil {
			os.Exit(0)
		}
		if kind != wire.Tagged {
			continue
		}
		id, kind, body, _ := wire.Untag(body)
		if kind != 'R' {
			continue
		}
		f, _ := wire.Fields(body, 16, true)
		done := func(id uint64) {
			wire.WriteTagged(os.Stdout, id, 'D', "done", nil, []any{1, time.Second, time.Second, time.Second, 1, 1, 1, 1, 1, time.Second}, "", false, []any{}, []any{}, []byte{}, []byte{})
		}
		switch f[3] {
		case "ok":
			done(id)
		case "slow":
			go func() { time.Sleep(700 * time.Millisecond); done(id) }()
		case "stuck":
			wire.WriteTagged(os.Stdout, id, 'X')
		case "hang":
		case "panic":
			panic("interpreter bug")
		case "wrong run":
			done(id + 1000)
		case "short":
			wire.WriteFrame(os.Stdout, wire.Tagged)
		case "flood":
			for {
				wire.WriteTagged(os.Stdout, id, 'O', strings.Repeat("x", 100_000))
			}
		}
	}
}

func TestSharedEvilProcess(t *testing.T) {
	setup := func(t *testing.T) (p *python.Pool, run func(src string) error) {
		p = newPool(t, python.PoolConfig{Isolation: python.InProcess, Processes: 1, MaxConcurrent: 4, Command: []string{os.Args[0], "evil-worker", "hang"}})
		return p, func(src string) error {
			_, err := p.Run(bg, python.Job{Source: src, RunOptions: python.RunOptions{Limits: python.Limits{Timeout: 3 * time.Second}}})
			return err
		}
	}
	for src, want := range map[string]string{"panic": "exit status 2", "wrong run": "invalid message", "short": "", "flood": ""} {
		t.Run(src, func(t *testing.T) {
			t.Parallel()
			_, run := setup(t)
			var we *python.WorkerError
			if err := run(src); !errors.As(err, &we) || !strings.Contains(err.Error(), want) {
				t.Errorf("got %v", err)
			} else if src == "panic" && !strings.Contains(we.Stderr, "interpreter bug") {
				t.Errorf("stderr %q", we.Stderr)
			}
			if err := run("ok"); err != nil {
				t.Errorf("afterwards: %v", err)
			}
		})
	}
	// A script that does not stop gives its own error. The others in the
	// process finish, new ones go to another, and then it ends.
	for src, kind := range map[string]string{"stuck": "time", "hang": "canceled"} {
		t.Run(src, func(t *testing.T) {
			t.Parallel()
			p, run := setup(t)
			old := p.PIDs()
			if src == "hang" { // it ends 4 seconds after the start
				old := run
				run = func(s string) error {
					if s == "slow" {
						time.Sleep(3700 * time.Millisecond)
					}
					return old(s)
				}
			}
			slow := make(chan error, 1)
			go func() { slow <- run("slow") }()
			if src == "stuck" {
				time.Sleep(100 * time.Millisecond)
			}
			var le *python.LimitError
			if err := run(src); !errors.As(err, &le) || string(le.Kind) != kind {
				t.Errorf("got %v", err)
			}
			if err := run("ok"); err != nil {
				t.Error(err)
			}
			if n := len(p.PIDs()); n != 2 {
				t.Errorf("%d processes, want the old and a new one", n)
			}
			if err := <-slow; err != nil {
				t.Errorf("the other script: %v", err)
			}
			gone(t, old)
		})
	}
}

// A slow reader of the output holds up only its own script.
func TestSharedSlowOutput(t *testing.T) {
	p := sharedPool(t, 1, 2)
	started, release := make(chan bool), make(chan bool)
	slow := make(chan error, 1)
	var got int
	go func() {
		first := true
		_, err := p.Run(bg, python.Job{Source: "for i in range(60000): print('x')", RunOptions: python.RunOptions{Stdout: func(s string) {
			got += len(s)
			if first {
				first = false
				close(started)
				<-release
			}
		}}})
		slow <- err
	}()
	<-started
	for range 20 {
		if _, err := p.Run(bg, python.Job{Source: "1"}); err != nil {
			t.Fatal(err)
		}
	}
	close(release)
	if err := <-slow; err != nil || got != 120000 {
		t.Errorf("%d bytes, %v", got, err)
	}
}

func TestSharedReplacesOldProcesses(t *testing.T) {
	p := newPool(t, python.PoolConfig{Isolation: python.InProcess, Processes: 1, MaxConcurrent: 4, MaxRuns: 10, Queue: 100, TenantQueue: 100})
	var wg sync.WaitGroup
	for range 60 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := p.Run(bg, python.Job{Source: "1"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if s := p.Stats(); s.WorkersStarted < 6 || s.WorkersStarted > 8 {
		t.Errorf("%d processes for 60 runs of 10 each", s.WorkersStarted)
	}
	waitFor(t, "end of old processes", func() bool { return len(p.PIDs()) <= 1 })
}

func TestSharedConfig(t *testing.T) {
	for _, cfg := range []python.PoolConfig{{Processes: 2}, {Isolation: python.InProcess, Processes: -1}} {
		if p, err := python.NewPool(cfg); err == nil {
			p.Close(bg)
			t.Errorf("%+v was accepted", cfg)
		}
	}
	if p := newPool(t, python.PoolConfig{Isolation: python.InProcess}); os.Getenv("GPY_TEST_PROCESSES") == "" && len(p.PIDs()) != 0 {
		t.Error("processes without being asked for")
	}
}
