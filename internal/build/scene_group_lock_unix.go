//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package build

import (
	"os"

	"golang.org/x/sys/unix"
)

// sceneGroupLockOpenFlags refuse to follow a symlink planted at the lock path.
const sceneGroupLockOpenFlags = os.O_RDWR | os.O_CREATE | unix.O_NOFOLLOW

// lockFileExclusive takes a non-blocking exclusive flock on file.
func lockFileExclusive(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}
