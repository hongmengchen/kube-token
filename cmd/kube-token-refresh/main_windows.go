// The scheduler starts this GUI-subsystem program, never a console program.
// No user-supplied command, shell, output or credential is accepted.
package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

func main() { os.Exit(run()) }

func run() int {
	if len(os.Args) != 1 {
		return 2
	}
	self, err := os.Executable()
	if err != nil {
		return 1
	}
	dir := filepath.Dir(self)
	cmd := exec.Command(filepath.Join(dir, "kube-token.exe"), "refresh", "--if-expiring")
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW, HideWindow: true}
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		return 1
	}
	return 0
}
