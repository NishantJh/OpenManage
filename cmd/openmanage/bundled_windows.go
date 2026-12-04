//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// attachKillOnClose puts this process in a job object that kills its members when the last
// handle closes, which happens when this process dies for any reason. PostgreSQL started
// later inherits the job, so a hard kill never leaves it running. Best effort.
func attachKillOnClose() {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if err = setKillOnClose(job, &info); err != nil {
		_ = windows.CloseHandle(job)
		return
	}
	if err = windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		_ = windows.CloseHandle(job)
	}
	// The job handle stays open on purpose until the process ends.
}

// hardenFile limits a file to the current user. Best effort.
func hardenFile(path string) {
	user := os.Getenv("USERNAME")
	if user == "" {
		return
	}
	_ = exec.Command("icacls", path, "/inheritance:r", "/grant:r", user+":F").Run()
}

// openBrowserOnce opens url in the default browser the first time only.
func openBrowserOnce(dataRoot, url string) {
	marker := filepath.Join(dataRoot, ".browser-opened")
	if _, err := os.Stat(marker); err == nil {
		return
	}
	_ = os.WriteFile(marker, nil, 0o600)
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// setKillOnClose applies the job limits. The only unsafe use is on the one line below.
func setKillOnClose(job windows.Handle, info *windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION) error {
	// nosemgrep: rules.go.lang.security.audit.use-of-unsafe-block -- Win32 call needs a pointer to the struct
	_, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(info)), uint32(unsafe.Sizeof(*info)))
	return err
}
