package build

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLockSceneGroupRejectsSecondHandle(t *testing.T) {
	root := t.TempDir()

	held, err := lockSceneGroup(root)
	if err != nil {
		t.Fatalf("lockSceneGroup: %v", err)
	}

	if second, err := lockSceneGroup(root); err == nil {
		_ = second.Close()
		_ = held.Close()
		t.Fatal("expected second lock on the same scene group to be refused")
	}

	if err := held.Close(); err != nil {
		t.Fatalf("close lock: %v", err)
	}

	reacquired, err := lockSceneGroup(root)
	if err != nil {
		t.Fatalf("reacquire after Close: %v", err)
	}
	if err := reacquired.Close(); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(filepath.Join(root, sceneGroupLockName))
	if err != nil {
		t.Fatalf("lockfile must survive unlocking: %v", err)
	}
	if info.Size() != 0 {
		t.Fatalf("lockfile should stay empty, got %d bytes", info.Size())
	}
}

func TestLockSceneGroupIndependentRoots(t *testing.T) {
	first, err := lockSceneGroup(t.TempDir())
	if err != nil {
		t.Fatalf("lock first group: %v", err)
	}
	defer func() { _ = first.Close() }()

	second, err := lockSceneGroup(t.TempDir())
	if err != nil {
		t.Fatalf("different scene groups must lock independently: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLockSceneGroupRefusesSymlinkLockPath(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(t.TempDir(), "elsewhere.lock")

	if err := os.Symlink(target, filepath.Join(root, sceneGroupLockName)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	file, err := lockSceneGroup(root)
	if err == nil {
		_ = file.Close()
		t.Fatal("expected symlinked lock path to be refused")
	}
}
