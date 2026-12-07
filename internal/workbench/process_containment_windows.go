//go:build windows

package workbench

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// containedProcess owns a non-inheritable, non-breakaway Job Object. A root
// exit is not a stop receipt: the job remains owned until all its members exit.
// This contains ordinary descendant processes, not work delegated to external
// services, and does not sandbox files, network access or other host resources.
type containedProcess struct {
	mu          sync.Mutex
	job         windows.Handle
	members     map[uint32]windows.Handle
	stopped     bool
	interrupted bool // sticky: a stop receipt cannot turn interrupted work into success
}

// Windows does not expose this accounting record in x/sys/windows.
type jobAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

var processIDOfThread = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessIdOfThread")

func startDelegatedProcess(cmd *exec.Cmd) (processContainment, error) {
	process, err := startContainedProcess(cmd)
	if err != nil {
		return nil, err
	}
	return process, nil
}

// startContainedProcess assigns a suspended root before any application code
// can spawn descendants. Assigning an already-running root leaves a startup
// escape window. Failure never resumes an uncontained process.
func startContainedProcess(cmd *exec.Cmd) (*containedProcess, error) {
	if cmd == nil {
		return nil, errors.New("missing contained process command")
	}
	if cmd.Process != nil {
		return nil, errors.New("contained process already started")
	}
	if cmd.SysProcAttr != nil && (cmd.SysProcAttr.ParentProcess != 0 || cmd.SysProcAttr.CreationFlags&(windows.CREATE_SUSPENDED|windows.CREATE_BREAKAWAY_FROM_JOB) != 0) {
		return nil, errors.New("contained process requires host-owned launch and suspension")
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("create process job: %w", err)
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		_ = windows.CloseHandle(job)
		return nil, fmt.Errorf("configure process job: %w", err)
	}
	hideWindow(cmd)
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
	err = cmd.Start()
	cmd.SysProcAttr.CreationFlags &^= windows.CREATE_SUSPENDED
	if err != nil {
		_ = windows.CloseHandle(job)
		return nil, err
	}
	// WithHandle pins the actual process incarnation; reopening a numeric PID
	// would not carry the same ownership guarantee.
	process := &containedProcess{job: job, members: make(map[uint32]windows.Handle)}
	var launchErr error
	err = cmd.Process.WithHandle(func(handle uintptr) {
		launchErr = windows.AssignProcessToJobObject(job, windows.Handle(handle))
		if launchErr == nil {
			var owned windows.Handle
			launchErr = windows.DuplicateHandle(windows.CurrentProcess(), windows.Handle(handle), windows.CurrentProcess(), &owned, windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, 0)
			if launchErr == nil {
				process.members[uint32(cmd.Process.Pid)] = owned
				launchErr = resumeContainedRoot(uint32(cmd.Process.Pid))
			}
		}
	})
	if err == nil {
		err = launchErr
	}
	if err != nil {
		_ = cmd.Process.Kill()
		_ = windows.CloseHandle(job)
		process.closeMembers()
		_ = cmd.Wait()
		return nil, fmt.Errorf("admit contained process: %w", err)
	}
	return process, nil
}

func resumeContainedRoot(pid uint32) error {
	// exec.Cmd closes the primary thread handle returned by CreateProcess.
	// The root is still suspended, so it has not created any application threads.
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	var threadID uint32
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID == pid {
			if threadID != 0 {
				return errors.New("suspended root has multiple threads")
			}
			threadID = entry.ThreadID
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return err
	}
	if threadID == 0 {
		return errors.New("suspended root thread not found")
	}
	thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME|windows.THREAD_QUERY_LIMITED_INFORMATION, false, threadID)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(thread)
	// The snapshot's thread ID could be reused after an external termination.
	// Verify the opened handle still belongs to the pinned root before resuming.
	owner, _, callErr := processIDOfThread.Call(uintptr(thread))
	if owner == 0 {
		return fmt.Errorf("identify suspended root thread: %w", callErr)
	}
	if uint32(owner) != pid {
		return errors.New("suspended root thread ownership changed")
	}
	previous, err := windows.ResumeThread(thread)
	if err != nil {
		return err
	}
	if previous != 1 {
		return errors.New("unexpected suspended root thread count")
	}
	return nil
}

// wait observes natural quiescence without terminating active work. A timeout
// retains the job handle and ownership so a later cancellation can still stop it.
func (p *containedProcess) wait(ctx context.Context) error {
	return p.finish(ctx, false)
}

// completed requires natural member exit as well as the full stop receipt.
// Cancellation may unblock a waiter, but must not make it authorize a candidate.
func (p *containedProcess) completed(ctx context.Context) error {
	if err := p.wait(ctx); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.interrupted {
		return errContainedExecutionInterrupted
	}
	return nil
}

// stop pins current members before requesting termination, then waits on their
// handles. Missing lifetime members prevent a positive stop receipt.
func (p *containedProcess) stop(ctx context.Context) error {
	return p.finish(ctx, true)
}

func (p *containedProcess) finish(ctx context.Context, terminate bool) error {
	if p == nil {
		return errors.New("missing process containment")
	}
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return nil
	}
	if err := ctx.Err(); err != nil {
		p.mu.Unlock()
		return err
	}
	captureErr := p.captureMembers()
	if terminate {
		var accounting jobAccounting
		queryErr := windows.QueryInformationJobObject(p.job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil)
		if queryErr != nil || accounting.ActiveProcesses != 0 {
			// Record intent before the syscall: an error is not proof that no
			// work was interrupted. Natural teardown needs only handle waits.
			p.interrupted = true
			if err := windows.TerminateJobObject(p.job, 1); err != nil {
				p.mu.Unlock()
				return fmt.Errorf("terminate process job: %w", err)
			}
		}
		if queryErr != nil {
			p.mu.Unlock()
			return fmt.Errorf("observe process job before termination: %w", queryErr)
		}
	}
	p.mu.Unlock()
	if captureErr != nil {
		return captureErr
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		empty, err := p.observeEmpty()
		if err != nil || empty {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (p *containedProcess) observeEmpty() (bool, error) {
	// Do not hold the ownership lock while waiting: cancellation must be able
	// to terminate a job that another goroutine is passively observing.
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return true, nil
	}
	if err := p.captureMembers(); err != nil {
		return false, err
	}
	var accounting jobAccounting
	if err := windows.QueryInformationJobObject(p.job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil); err != nil {
		return false, fmt.Errorf("observe process job: %w", err)
	}
	if accounting.ActiveProcesses != 0 {
		return false, nil
	}
	// Job accounting can reach zero before process handles are signaled. A
	// lifetime count also fences members that disappeared before we could pin
	// them: absence from a PID list must never manufacture their exit receipt.
	if uint64(accounting.TotalProcesses) != uint64(len(p.members)) {
		return false, fmt.Errorf("process job stopped without complete member exit evidence (observed %d of %d lifetime members)", len(p.members), accounting.TotalProcesses)
	}
	for _, handle := range p.members {
		state, err := windows.WaitForSingleObject(handle, 0)
		if err != nil {
			return false, fmt.Errorf("observe owned process exit: %w", err)
		}
		if state != windows.WAIT_OBJECT_0 {
			if state == uint32(windows.WAIT_TIMEOUT) {
				return false, nil
			}
			return false, fmt.Errorf("unexpected owned process wait state: %d", state)
		}
	}
	if err := windows.CloseHandle(p.job); err != nil {
		return false, fmt.Errorf("close empty process job: %w", err)
	}
	p.closeMembers()
	p.job, p.stopped = 0, true
	return true, nil
}
