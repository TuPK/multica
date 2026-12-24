package sdlcaudit

import (
	"os/exec"
	"syscall"
)

// detach keeps the supervisor alive when the shell that started it goes away.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// dieWithParent stops a tool when the supervisor is killed. The caller must stay on the
// thread that starts cmd.
func dieWithParent(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL} }
