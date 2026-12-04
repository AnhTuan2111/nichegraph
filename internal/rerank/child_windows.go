//go:build windows

package rerank

import (
	"fmt"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// bindToApp puts the started server in a job object that kills it when the app's process ends, even when the app is
// killed and cannot stop it: Windows closes the job's handle with the process (JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE).
// It returns the function that closes the job's handle once the server is stopped, so replaced servers leave no
// handle behind (CodeRabbit on #59).
func bindToApp(cmd *exec.Cmd) (func(), error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("creating a job for llama-server: %w", err)
	}

	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}

	//nolint:gosec // The Windows API takes the limits by pointer and size.
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)

		return nil, fmt.Errorf("setting the job of llama-server: %w", err)
	}

	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false,
		uint32(cmd.Process.Pid)) //nolint:gosec // A process id fits in 32 bits on Windows.
	if err != nil {
		_ = windows.CloseHandle(job)

		return nil, fmt.Errorf("opening llama-server: %w", err)
	}

	defer func() { _ = windows.CloseHandle(process) }()

	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		_ = windows.CloseHandle(job)

		return nil, fmt.Errorf("binding llama-server to the app: %w", err)
	}

	return func() { _ = windows.CloseHandle(job) }, nil
}

// beforeStart has nothing to set on Windows; the job is made once the process exists.
func beforeStart(*exec.Cmd) {}
