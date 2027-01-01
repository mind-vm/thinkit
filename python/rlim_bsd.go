//go:build freebsd || dragonfly

package python

import "syscall"

func setRlimit(l *syscall.Rlimit, n uint64) { l.Cur, l.Max = int64(n), int64(n) }
