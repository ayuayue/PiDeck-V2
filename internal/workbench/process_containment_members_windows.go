//go:build windows

package workbench

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const maxContainedProcessMembers = 1024

var isProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")

// prepareStop pins members before a graceful stdin close can make short-lived
// wrappers disappear from job accounting. It does not terminate any process.
func (p *containedProcess) prepareStop() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return nil
	}
	return p.captureMembers()
}

// captureMembers requires p.mu. These handles pin process incarnations, so a
// reused PID cannot be confused with a previously observed member. The bound
// limits supervisor resources; exceeding it retains uncertain ownership.
func (p *containedProcess) captureMembers() error {
	var list struct {
		assigned uint32
		listed   uint32
		pids     [maxContainedProcessMembers]uintptr
	}
	if err := windows.QueryInformationJobObject(p.job, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&list)), uint32(unsafe.Sizeof(list)), nil); err != nil {
		return fmt.Errorf("enumerate owned process job: %w", err)
	}
	if list.assigned > list.listed || list.listed > maxContainedProcessMembers {
		return errors.New("incomplete process job membership snapshot")
	}
	for _, value := range list.pids[:list.listed] {
		pid := uint32(value)
		if uintptr(pid) != value || pid == 0 {
			return errors.New("invalid process job member identity")
		}
		if _, known := p.members[pid]; known {
			continue
		}
		if len(p.members) >= maxContainedProcessMembers {
			return errors.New("process job member evidence limit exceeded")
		}
		handle, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			// A vanished PID is not an exit receipt. The lifetime count will
			// prevent completion if this member was never pinned.
			continue
		}
		if err != nil {
			return fmt.Errorf("open process job member: %w", err)
		}
		var member int32
		ok, _, callErr := isProcessInJob.Call(uintptr(handle), uintptr(p.job), uintptr(unsafe.Pointer(&member)))
		if ok == 0 {
			_ = windows.CloseHandle(handle)
			return fmt.Errorf("confirm process job member: %w", callErr)
		}
		if member == 0 {
			_ = windows.CloseHandle(handle)
			continue
		}
		p.members[pid] = handle
	}
	return nil
}

func (p *containedProcess) closeMembers() {
	for pid, handle := range p.members {
		_ = windows.CloseHandle(handle)
		delete(p.members, pid)
	}
}
