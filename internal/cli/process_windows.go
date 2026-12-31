package cli

import (
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// processJobs holds one kill-on-close job for each owned Windows invocation.
var processJobs sync.Map

// prepareProcess creates a job whose handle closes on every start or exit path.
func prepareProcess(command *exec.Cmd) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("create process job: %w", err)
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("configure process job: %w", err)
	}
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED}
	processJobs.Store(command, job)
	return nil
}

// startedProcess assigns the child and descendants to the invocation's job.
func startedProcess(command *exec.Cmd) error {
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(command.Process.Pid))
	if err != nil {
		return fmt.Errorf("open process for ownership: %w", err)
	}
	defer windows.CloseHandle(handle) //nolint:errcheck // owned kernel handle release.
	job, _ := processJobs.Load(command)
	if err := windows.AssignProcessToJobObject(job.(windows.Handle), handle); err != nil {
		return fmt.Errorf("assign process job: %w", err)
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return fmt.Errorf("locate suspended process thread: %w", err)
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err := windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != uint32(command.Process.Pid) {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return fmt.Errorf("open suspended process thread: %w", err)
		}
		_, resumeErr := windows.ResumeThread(thread)
		_ = windows.CloseHandle(thread)
		if resumeErr != nil {
			return fmt.Errorf("resume owned process: %w", resumeErr)
		}
		return nil
	}
	return fmt.Errorf("suspended process thread unavailable")
}

// releaseProcess closes the job, terminating any descendants left behind.
func releaseProcess(command *exec.Cmd) {
	if job, ok := processJobs.LoadAndDelete(command); ok {
		_ = windows.CloseHandle(job.(windows.Handle))
	}
}

// interruptProcess terminates the job because os.Interrupt delivery is unavailable.
func interruptProcess(command *exec.Cmd) { killProcess(command) }

// killProcess terminates the owned job, including descendants after the root exits.
func killProcess(command *exec.Cmd) {
	if job, ok := processJobs.Load(command); ok {
		_ = windows.TerminateJobObject(job.(windows.Handle), 1)
	} else if command.Process != nil {
		_ = command.Process.Kill()
	}
}
