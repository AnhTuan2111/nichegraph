//go:build linux

package rerank

import (
	"os/exec"
	"syscall"
)

// beforeStart asks Linux to kill the server when the thread that started it ends, so it never outlives the app. Go
// parks its threads rather than ending them, so the server does not die while the app runs (golang/go#27505).
func beforeStart(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}

	cmd.SysProcAttr.Pdeathsig = syscall.SIGKILL
}

// bindToApp has nothing left to do on Linux.
func bindToApp(*exec.Cmd) (func(), error) { return func() {}, nil }
