//go:build windows

package daemon

import "os"

type localDirectoryAccessMode int

const (
	localDirectoryAccessRead localDirectoryAccessMode = iota
	localDirectoryAccessWrite
)

// localDirectoryAccessible approximates Node's fs.access on Windows, which has
// no read check beyond the path existing. A directory is writable unless its
// read-only attribute is set, which Go reports as the missing write bits.
func localDirectoryAccessible(path string, mode localDirectoryAccessMode) bool {
	if mode == localDirectoryAccessRead {
		return true
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode().Perm()&0o200 != 0
}
