//go:build windows && !js && !android && !ios

package workbench

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func lockContinuationFile(file *os.File) error {
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return errContinuationLeaseBusy
	}
	return err
}
