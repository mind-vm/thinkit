//go:build unix

package python_test

import (
	"errors"
	"syscall"
	"testing"
	"time"

	"github.com/mind-vm/thinkit/python"
)

func processExists(pid int) bool { return syscall.Kill(pid, 0) == nil }

func killProcess(pid int) { syscall.Kill(pid, syscall.SIGKILL) }

// A run whose worker had to be ended reports no steps. It must count for the
// quota all the same, or a script could avoid it.
func TestPoolQuotaOfEndedWorker(t *testing.T) {
	p := newPool(t, python.PoolConfig{MaxConcurrent: 1, TenantSteps: 1000})
	h := python.NewHost()
	if err := h.Func("def freeze()", func() {
		for _, pid := range p.PIDs() {
			syscall.Kill(pid, syscall.SIGSTOP)
		}
	}); err != nil {
		t.Fatal(err)
	}
	job := python.Job{Tenant: "a", Name: "a.py", Source: "freeze()", RunOptions: python.RunOptions{Host: h, Limits: python.Limits{Timeout: 200 * time.Millisecond}}}
	if res, err := p.Run(bg, job); !errors.As(err, new(*python.LimitError)) || res.Usage.Steps != 0 {
		t.Fatal(res.Usage, err)
	}
	if _, err := p.Run(bg, job); !errors.As(err, new(*python.QuotaError)) {
		t.Error(err)
	}
}
