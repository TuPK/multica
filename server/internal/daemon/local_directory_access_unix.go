//go:build !windows

package daemon

import "syscall"

type localDirectoryAccessMode int

const (
	localDirectoryAccessRead localDirectoryAccessMode = iota
	localDirectoryAccessWrite
)

// POSIX access(2) mode bits. syscall defines them on some platforms only.
const (
	posixAccessRead  uint32 = 4 // R_OK
	posixAccessWrite uint32 = 2 // W_OK
)

// localDirectoryAccessible asks the kernel with access(2), the same call Node's
// fs.access makes for the desktop check. It follows the process's real user, so
// a root daemon passes the write check exactly as the desktop app would.
func localDirectoryAccessible(path string, mode localDirectoryAccessMode) bool {
	flag := posixAccessRead
	if mode == localDirectoryAccessWrite {
		flag = posixAccessWrite
	}
	return syscall.Access(path, flag) == nil
}
