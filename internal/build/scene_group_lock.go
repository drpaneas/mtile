package build

import (
	"fmt"
	"os"
	"path/filepath"
)

// sceneGroupLockName is the stable hidden lockfile kept inside a scene group
// root. It is never unlinked: a concurrent writer may already hold the inode
// open, and removing it would let two editors lock different inodes.
const sceneGroupLockName = ".mtile-scene-group.lock"

// lockSceneGroup takes an exclusive, non-blocking OS advisory lock on the
// scene group rooted at root, which must already be a canonical directory
// path. It returns the open lock file; closing that file releases the lock,
// so an interrupted process can never leave a stale lock behind.
//
// An error is returned when another process or handle currently holds the
// group, so callers can report the conflict instead of losing writes.
func lockSceneGroup(root string) (*os.File, error) {
	path := filepath.Join(root, sceneGroupLockName)

	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("scene group lock %s is not a regular file", path)
	}

	file, err := os.OpenFile(path, sceneGroupLockOpenFlags, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open scene group lock %s: %w", path, err)
	}

	if err := lockFileExclusive(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("scene group %s is being edited by another process: %w", root, err)
	}

	return file, nil
}
