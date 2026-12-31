//go:build windows

package resources

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// memoryStatus mirrors MEMORYSTATUSEX.
type memoryStatus struct {
	Length, MemoryLoad                                 uint32
	TotalPhys, AvailPhys, TotalPageFile, AvailPageFile uint64
	TotalVirtual, AvailVirtual, AvailExtendedVirtual   uint64
}

var globalMemoryStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// AvailableMemory returns the physical memory available to new processes.
func AvailableMemory() (uint64, error) {
	status := memoryStatus{}
	status.Length = uint32(unsafe.Sizeof(status))
	if ok, _, err := globalMemoryStatus.Call(uintptr(unsafe.Pointer(&status))); ok == 0 {
		return 0, fmt.Errorf("query available memory: %w", err)
	}
	return status.AvailPhys, nil
}
