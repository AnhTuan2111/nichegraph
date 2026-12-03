//go:build !windows

package runtime

import "os/exec"

// HideConsole does nothing outside Windows, where a program started by the app opens no window.
func HideConsole(*exec.Cmd) {}
