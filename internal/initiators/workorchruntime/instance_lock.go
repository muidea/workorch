package workorchruntime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

var (
	initiatorLocksMu sync.Mutex
	initiatorLocks   = map[*RepositoryInitiator]*os.File{}
)

// acquireInitiatorInstanceLock holds a non-blocking exclusive flock on
// <dataRoot>/.instance.lock for the active RepositoryInitiator so concurrent
// processes cannot mutate the same file-backed repository root.
func acquireInitiatorInstanceLock(owner *RepositoryInitiator, dataRoot string) error {
	if owner == nil || strings.TrimSpace(dataRoot) == "" {
		return fmt.Errorf("file repository data root is empty")
	}
	if err := os.MkdirAll(dataRoot, 0o700); err != nil {
		return fmt.Errorf("create data directory %q: %w", dataRoot, err)
	}
	lockPath := filepath.Join(dataRoot, ".instance.lock")
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open instance lock %q: %w", lockPath, err)
	}
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lockFile.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return fmt.Errorf("workorch data directory %q is already locked by another running instance: %w", dataRoot, err)
		}
		return fmt.Errorf("acquire instance lock %q: %w", lockPath, err)
	}
	initiatorLocksMu.Lock()
	if previous := initiatorLocks[owner]; previous != nil && previous != lockFile {
		_ = syscall.Flock(int(previous.Fd()), syscall.LOCK_UN)
		_ = previous.Close()
	}
	initiatorLocks[owner] = lockFile
	initiatorLocksMu.Unlock()
	return nil
}

func releaseInitiatorInstanceLock(owner *RepositoryInitiator) {
	if owner == nil {
		return
	}
	initiatorLocksMu.Lock()
	lockFile := initiatorLocks[owner]
	delete(initiatorLocks, owner)
	initiatorLocksMu.Unlock()
	if lockFile == nil {
		return
	}
	_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
	_ = lockFile.Close()
}

// cleanupTrashDirectory removes any previously fenced entries left inside <dataRoot>/.trash
// after an incomplete asynchronous purge or unexpected shutdown.
func cleanupTrashDirectory(dataRoot string) error {
	if strings.TrimSpace(dataRoot) == "" {
		return nil
	}
	trashRoot := filepath.Join(dataRoot, ".trash")
	entries, err := os.ReadDir(trashRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read trash directory %q: %w", trashRoot, err)
	}
	for _, entry := range entries {
		if removeErr := os.RemoveAll(filepath.Join(trashRoot, entry.Name())); removeErr != nil && !os.IsNotExist(removeErr) {
			return fmt.Errorf("cleanup stale trash entry %q: %w", entry.Name(), removeErr)
		}
	}
	return nil
}
