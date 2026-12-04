//go:build !windows && !linux

package rerank

import "os/exec"

// No llama.cpp build is pinned for other platforms, so no server is started there.
func beforeStart(*exec.Cmd) {}

func bindToApp(*exec.Cmd) (func(), error) { return func() {}, nil }
