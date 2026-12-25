//go:build !windows

package clash

import (
	"errors"
	"sync"
)

var unixMu sync.Mutex

type unixGuard struct{ held bool }

func (g *unixGuard) Release() {
	if g.held {
		g.held = false
		unixMu.Unlock()
	}
}

// AcquireExclusive grabs an in-process exclusive lock on non-Windows platforms.
func AcquireExclusive() (Guard, error) {
	if !unixMu.TryLock() {
		return nil, errors.New("另一个操作正在修改共享内核，请稍后重试")
	}
	return &unixGuard{held: true}, nil
}
