//go:build windows

package clash

import (
	"encoding/binary"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iphlpapi                = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = iphlpapi.NewProc("GetExtendedTcpTable")
)

// Listeners returns IPv4 loopback listening ports mapped to owning PID.
// A PID of -1 indicates a non-loopback or ambiguous listener on that port.
func Listeners() (map[int]int, error) {
	var size uint32
	for retry := 0; retry < 4; retry++ {
		var buf []byte
		var ptr uintptr
		if size > 0 {
			buf = make([]byte, size)
			ptr = uintptr(unsafe.Pointer(&buf[0]))
		}
		// AF_INET = 2, TCP_TABLE_OWNER_PID_LISTENER = 3
		ret, _, _ := procGetExtendedTcpTable.Call(ptr, uintptr(unsafe.Pointer(&size)), 0, 2, 3, 0)
		if ret == 122 { // ERROR_INSUFFICIENT_BUFFER
			continue
		}
		if ret != 0 || size < 4 {
			return nil, errors.New("无法检查本机端口")
		}
		count := int(binary.LittleEndian.Uint32(buf[:4]))
		if count < 0 || count > (int(size)-4)/24 {
			return nil, errors.New("端口信息无效")
		}
		m := make(map[int]int, count)
		for i := 0; i < count; i++ {
			off := 4 + i*24
			localAddr := binary.LittleEndian.Uint32(buf[off+4 : off+8])
			port := int(buf[off+8])*256 + int(buf[off+9])
			pid := int(binary.LittleEndian.Uint32(buf[off+20 : off+24]))
			if _, exists := m[port]; !exists && localAddr == 0x0100007F {
				m[port] = pid
			} else {
				m[port] = -1
			}
		}
		return m, nil
	}
	return nil, errors.New("本机端口正在变化，请稍后重试")
}
