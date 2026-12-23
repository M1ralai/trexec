//go:build windows

package trexec

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// windowsProcessGroup implements processGroup using Windows Job Objects
// with fallback support for restricted or nested CI environments.
//
// It assigns the child process to a Job Object configured with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE so the operating system kernel
// guarantees that all child and descendant processes are terminated when
// the job handle is closed or terminated.
type windowsProcessGroup struct {
	mu  sync.RWMutex
	job windows.Handle
	cmd *exec.Cmd

	// limits is what is set on the job. Windows replaces all limits at once,
	// so every change has to start from it.
	limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
}

// jobHandle returns the job, or 0 if there is none.
func (g *windowsProcessGroup) jobHandle() windows.Handle {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.job
}

// applyLimits sets g.limits on the job. The caller holds the lock.
func (g *windowsProcessGroup) applyLimits() error {
	_, err := windows.SetInformationJobObject(
		g.job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&g.limits)),
		uint32(unsafe.Sizeof(g.limits)),
	)
	return err
}

func newProcessGroup() (processGroup, error) {
	// Create an anonymous Job Object
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		// Fallback: continue without Job Object if restricted by environment
		return &windowsProcessGroup{job: 0}, nil
	}

	// When the last handle of the job is closed, Windows terminates all of its
	// processes. That also happens when this program crashes. Processes started
	// by the command join the job, except if they are created with
	// CREATE_BREAKAWAY_FROM_JOB.
	g := &windowsProcessGroup{job: job}
	g.limits.BasicLimitInformation.LimitFlags =
		windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	if err := g.applyLimits(); err != nil {
		// If limit setting fails, close handle and operate in fallback mode
		windows.CloseHandle(job)
		g.job = 0
	}
	return g, nil
}

func (g *windowsProcessGroup) setup(cmd *exec.Cmd) error {
	g.cmd = cmd

	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}

	// Start the process suspended so we can assign it to the Job Object
	// before it starts executing and potentially spawning grandchildren.
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED

	// Create a new console process group for console control events.
	cmd.SysProcAttr.CreationFlags |= syscall.CREATE_NEW_PROCESS_GROUP

	return nil
}

func (g *windowsProcessGroup) activate(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return fmt.Errorf("trexec: process not created")
	}

	// If a Job Object is available, attempt to assign the process to it
	if job := g.jobHandle(); job != 0 {
		processHandle, err := windows.OpenProcess(
			windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_INFORMATION,
			false,
			uint32(cmd.Process.Pid),
		)
		if err == nil {
			err = windows.AssignProcessToJobObject(job, processHandle)
			windows.CloseHandle(processHandle)
		}
		if err != nil {
			if g.limited() {
				return fmt.Errorf("trexec: assign PID %d to the job: %w", cmd.Process.Pid, err)
			}
			// An empty job cannot stop anything: use the fallback instead.
			g.close()
		}
	}

	// ALWAYS resume the suspended main thread so the process can execute
	err := resumeProcessThreads(cmd.Process.Pid)
	if err != nil {
		cmd.Process.Kill()
		return fmt.Errorf("trexec: resume threads for PID %d: %w", cmd.Process.Pid, err)
	}

	return nil
}

func (g *windowsProcessGroup) signal(sig Signal) error {
	if g.cmd == nil || g.cmd.Process == nil {
		return os.ErrProcessDone
	}

	pgid := uint32(g.cmd.Process.Pid)

	switch sig {
	case SIGINT, SIGTERM, SIGHUP:
		// Send CTRL_BREAK_EVENT to the process group.
		// Note: On Windows, CTRL_C_EVENT is only delivered to processes sharing the same
		// console, whereas CTRL_BREAK_EVENT is universally delivered across process groups.
		_ = windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, pgid)
		return nil

	case SIGKILL:
		return g.terminate()

	default:
		return fmt.Errorf("trexec: unsupported signal %s on Windows", sig)
	}
}

func (g *windowsProcessGroup) terminate() error {
	var termErr error

	// 1. Terminate Job Object if available
	job := g.jobHandle()
	if job != 0 {
		termErr = windows.TerminateJobObject(job, 1)
	}

	if g.cmd != nil && g.cmd.Process != nil {
		// 2. Fallback tree kill for non-Job Object environments. It finds the
		// children through the direct child, which must still be running.
		if job == 0 {
			fallbackTreeKill(g.cmd.Process.Pid)
		}

		// 3. Kill direct child process
		_ = g.cmd.Process.Kill()
	}

	return termErr
}

func (g *windowsProcessGroup) close() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job != 0 {
		err := windows.CloseHandle(g.job)
		g.job = 0
		return err
	}
	return nil
}

type jobObjectBasicProcessIdList struct {
	NumberOfAssignedProcesses uint32
	NumberOfProcessIdsInList  uint32
	ProcessIdList             [1]uintptr
}

func (g *windowsProcessGroup) pids() ([]int, error) {
	g.mu.RLock()
	job := g.job
	g.mu.RUnlock()

	if job == 0 {
		if g.cmd != nil && g.cmd.Process != nil {
			return []int{g.cmd.Process.Pid}, nil
		}
		return nil, nil
	}

	const maxProcs = 512
	bufSize := uint32(unsafe.Sizeof(jobObjectBasicProcessIdList{}) +
		(maxProcs-1)*unsafe.Sizeof(uintptr(0)))
	buf := make([]byte, bufSize)

	var returnLen uint32
	err := windows.QueryInformationJobObject(
		job,
		windows.JobObjectBasicProcessIdList,
		uintptr(unsafe.Pointer(&buf[0])),
		bufSize,
		&returnLen,
	)
	if err != nil {
		if g.cmd != nil && g.cmd.Process != nil {
			return []int{g.cmd.Process.Pid}, nil
		}
		return nil, err
	}

	info := (*jobObjectBasicProcessIdList)(unsafe.Pointer(&buf[0]))
	count := int(info.NumberOfProcessIdsInList)
	if count == 0 {
		if g.cmd != nil && g.cmd.Process != nil {
			return []int{g.cmd.Process.Pid}, nil
		}
		return nil, nil
	}

	pids := make([]int, 0, count)
	pidSlice := unsafe.Slice(&info.ProcessIdList[0], count)
	for _, pid := range pidSlice {
		pids = append(pids, int(pid))
	}
	return pids, nil
}

func (g *windowsProcessGroup) setLimits(limits *ResourceLimits) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job == 0 {
		return ErrLimitsNotSupported
	}
	if limits.MaxMemoryBytes > 0 {
		g.limits.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_JOB_MEMORY
		g.limits.JobMemoryLimit = uintptr(limits.MaxMemoryBytes)
	}
	if limits.MaxProcesses > 0 {
		g.limits.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS
		g.limits.BasicLimitInformation.ActiveProcessLimit = uint32(limits.MaxProcesses)
	}
	return g.applyLimits()
}

// limited reports whether the user asked for resource limits.
func (g *windowsProcessGroup) limited() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.limits.BasicLimitInformation.LimitFlags&
		(windows.JOB_OBJECT_LIMIT_JOB_MEMORY|windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS) != 0
}

func (g *windowsProcessGroup) detach() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job == 0 {
		return nil
	}
	g.limits.BasicLimitInformation.LimitFlags &^= windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	return g.applyLimits()
}

// jobObjectBasicAccountingInformation is JOBOBJECT_BASIC_ACCOUNTING_INFORMATION.
type jobObjectBasicAccountingInformation struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

func (g *windowsProcessGroup) alive() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.job == 0 {
		return false // without a job the children are not known
	}
	var info jobObjectBasicAccountingInformation
	err := windows.QueryInformationJobObject(
		g.job,
		windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
		nil,
	)
	return err == nil && info.ActiveProcesses > 0
}

// resumeProcessThreads finds and resumes all threads belonging to the given PID.
// It retries with backoff in case Windows thread table registration is delayed.
func resumeProcessThreads(pid int) error {
	var lastErr error

	for attempt := 0; attempt < 10; attempt++ {
		snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
		if err != nil {
			lastErr = err
			time.Sleep(2 * time.Millisecond)
			continue
		}

		var te windows.ThreadEntry32
		te.Size = uint32(unsafe.Sizeof(te))

		resumedAny := false
		err = windows.Thread32First(snapshot, &te)
		for err == nil {
			if te.OwnerProcessID == uint32(pid) {
				thread, openErr := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, te.ThreadID)
				if openErr == nil {
					// Unwind suspend count to 0
					for {
						count, resumeErr := windows.ResumeThread(thread)
						if count == 0xFFFFFFFF || count <= 1 || resumeErr != nil {
							break
						}
					}
					windows.CloseHandle(thread)
					resumedAny = true
				}
			}
			err = windows.Thread32Next(snapshot, &te)
		}
		windows.CloseHandle(snapshot)

		if resumedAny {
			return nil
		}

		time.Sleep(2 * time.Millisecond)
	}

	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("no thread found for PID %d after retry", pid)
}

// fallbackTreeKill attempts to terminate a process tree using taskkill on Windows
// when Job Objects are disabled or restricted.
func fallbackTreeKill(pid int) {
	if pid <= 0 {
		return
	}
	killCmd := exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid))
	_ = killCmd.Run()
}
