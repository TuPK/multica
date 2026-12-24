//go:build windows

package sdlcaudit

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// detach keeps the supervisor alive when the shell that started it goes away.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
}

// dieWithParent has nothing to do: closing the job object of the supervisor ends the tool.
func dieWithParent(*exec.Cmd) {}
