package ext

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
)

// run executes the command and returns the JS-facing result.
//
// A command that completes is a RESULT, whatever its exit status: a
// failing build is the information the agent asked for, and turning it
// into a thrown error would push scripts into try/catch around the one
// call whose failure they most need to read. Only a command that could
// not be started at all throws.
func (x *execer) run(argv []string, dir string, timeout time.Duration, input string, extraEnv map[string]string) map[string]any {
	// Derived from the run's own context, so cancelling the run — a
	// Ctrl-C, or the loop's overall timeout — takes the child with it
	// rather than leaving it holding the pipes.
	ctx, cancel := context.WithTimeout(x.ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = x.buildEnv(extraEnv)

	// Kill the whole process group, not just the child. A build tool
	// that spawned a compiler would otherwise survive the timeout and
	// keep the pipes open, so the run appears to hang after the thing
	// that hung was already killed.
	isolateProcess(cmd)
	cmd.Cancel = func() error { return terminateProcess(cmd) }
	// And bound the wait for I/O to drain afterwards, so a grandchild
	// still holding stdout cannot stall the turn indefinitely.
	cmd.WaitDelay = 2 * time.Second

	stdout := &cappedBuffer{limit: x.opts.maxOutput()}
	stderr := &cappedBuffer{limit: x.opts.maxOutput()}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}

	err := cmd.Run()
	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)

	// ProcessState is nil when the command never started, so the exit
	// code has to be read defensively rather than off the happy path.
	code := -1
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	if err != nil {
		// Nothing ran: a missing binary, an unexecutable file, a cwd
		// that vanished. That is a mistake to fix, not an outcome to
		// report, so it throws. A non-zero exit and a timeout both DID
		// run, and are returned.
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) && !timedOut {
			x.throw("exec: %v", err)
		}
	}

	return map[string]any{
		"stdout":   stdout.String(),
		"stderr":   stderr.String(),
		"code":     code,
		"timedOut": timedOut,
	}
}

// cappedBuffer keeps the first and the last half of limit bytes and counts
// what falls out between them. Both ends, because a build names its first
// error at the top and a test run its verdict at the bottom.
//
// It never returns a short write or an error. A command whose output
// pipe stops being drained blocks forever on its next write, so the
// choice is not between reading and not reading — it is between reading
// and hanging. What is over the cap is read and thrown away.
type cappedBuffer struct {
	limit   int
	head    []byte
	tail    []byte // up to twice its share between writes, see Write
	dropped int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if room := c.limit/2 - len(c.head); room > 0 {
		room = min(room, len(p))
		c.head = append(c.head, p[:room]...)
		p = p[room:]
	}
	c.tail = append(c.tail, p...)
	// Not on every write: a command that prints byte by byte would move the
	// whole tail each time.
	if len(c.tail) > 2*c.tailLimit() {
		c.trim()
	}
	return n, nil
}

func (c *cappedBuffer) tailLimit() int { return c.limit - c.limit/2 }

func (c *cappedBuffer) trim() {
	if extra := len(c.tail) - c.tailLimit(); extra > 0 {
		c.dropped += extra
		c.tail = c.tail[:copy(c.tail, c.tail[extra:])]
	}
}

// String returns what was kept, with a marker where anything was not.
// The marker matters more than the bytes: an agent reading truncated
// output as complete will draw a confident wrong conclusion from it.
func (c *cappedBuffer) String() string {
	c.trim()
	if c.dropped == 0 {
		return string(c.head) + string(c.tail)
	}
	// Cut on rune boundaries, as the log cap does: half a character is
	// invalid UTF-8 to whoever reads it.
	head, tail := c.head, c.tail
	for i := len(head) - 1; i >= 0 && i >= len(head)-utf8.UTFMax; i-- {
		if utf8.RuneStart(head[i]) {
			if !utf8.FullRune(head[i:]) {
				head = head[:i]
			}
			break
		}
	}
	for i := 0; i < utf8.UTFMax && i < len(tail); i++ {
		if utf8.RuneStart(tail[i]) {
			tail = tail[i:]
			break
		}
	}
	missing := c.dropped + len(c.head) - len(head) + len(c.tail) - len(tail)
	return fmt.Sprintf("%s\n[truncated: %d bytes in the middle not shown]\n%s", head, missing, tail)
}

var _ io.Writer = (*cappedBuffer)(nil)
