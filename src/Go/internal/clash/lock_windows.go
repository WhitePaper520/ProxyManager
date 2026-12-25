//go:build windows

package clash

import (
	"errors"

	"golang.org/x/sys/windows"
)

type winGuard struct{ h windows.Handle }

func (g *winGuard) Release() {
	if g.h != 0 {
		windows.ReleaseMutex(g.h)
		windows.CloseHandle(g.h)
		g.h = 0
	}
}

// AcquireExclusive grabs the shared cross-process lock with the legacy .NET manager.
func AcquireExclusive() (Guard, error) {
	name, err := windows.UTF16PtrFromString(`Local\ProxyManager.Shared`)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		return nil, errors.New("无法创建共享互斥锁")
	}
	res, err := windows.WaitForSingleObject(h, 0)
	if res != windows.WAIT_OBJECT_0 && res != windows.WAIT_ABANDONED {
		windows.CloseHandle(h)
		return nil, errors.New("另一个管理实例正在修改共享内核，请稍后重试")
	}
	return &winGuard{h: h}, nil
}
