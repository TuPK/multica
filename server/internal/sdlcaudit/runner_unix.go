//go:build !windows && !linux

package sdlcaudit

import (
	"os/exec"
	"syscall"
)

// detach keeps the supervisor alive when the shell that started it goes away.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func dieWithParent(*exec.Cmd) {}
