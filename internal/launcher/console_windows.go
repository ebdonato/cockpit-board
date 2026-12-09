//go:build windows

package launcher

import (
	"syscall"
	"unsafe"
)

var (
	kernel32DLL         = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleProcs = kernel32DLL.NewProc("GetConsoleProcessList")
)

// DefaultPauseOnFatal detects when Cockpit Digital was launched into a standalone Windows console
// (e.g., double-click from Explorer) so fatal startup errors pause before the window closes.
func DefaultPauseOnFatal() bool {
	if err := procGetConsoleProcs.Find(); err != nil {
		return false
	}
	var pids [4]uint32
	n, _, _ := procGetConsoleProcs.Call(
		uintptr(unsafe.Pointer(&pids[0])),
		uintptr(len(pids)),
	)
	return n == 1
}
