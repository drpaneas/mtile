//go:build windows

package build

import (
	"os"

	"golang.org/x/sys/windows"
)

// sceneGroupLockOpenFlags open the lock file. Windows has no O_NOFOLLOW; the
// Lstat check in lockSceneGroup rejects a symlink at the lock path instead.
const sceneGroupLockOpenFlags = os.O_RDWR | os.O_CREATE

// lockFileExclusive takes a non-blocking exclusive LockFileEx range lock on
// the whole file. Windows releases it automatically when the handle closes.
func lockFileExclusive(file *os.File) error {
	overlapped := new(windows.Overlapped)
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)

	return windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, ^uint32(0), ^uint32(0), overlapped)
}
