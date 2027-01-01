//go:build unix && !freebsd && !dragonfly

package python

import "syscall"

func setRlimit(l *syscall.Rlimit, n uint64) { l.Cur, l.Max = n, n }
