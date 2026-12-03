//go:build windows

package runtime

import (
	"os/exec"
	"syscall"
)

// createNoWindow is CREATE_NO_WINDOW of the Windows process creation flags.
const createNoWindow = 0x08000000

// HideConsole keeps a CLI from opening a console window. The app is a windowed program, so Windows gives each console
// program it starts a window of its own: a terminal would open for every call to claude or codex.
func HideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
