//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// ExtraFiles starts at descriptor 3. Keep the pipe private to this launch.
func startupPipe() *os.File {
	if os.Getenv(startupEnv) != "3" {
		return nil
	}
	os.Unsetenv(startupEnv)
	syscall.CloseOnExec(3)
	return os.NewFile(3, "quack-startup")
}

// Keep the process of a foreground window so its caller continues waiting.
func replaceProcess(exe string, args []string) error {
	return syscall.Exec(exe, append([]string{exe}, args...), os.Environ())
}

func attachStartupPipe(cmd *exec.Cmd, w *os.File) {
	// Keep the editor independent of the launching terminal.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = append(os.Environ(), startupEnv+"=3")
	cmd.ExtraFiles = []*os.File{w}
}

// Linux/BSD use the desktop entry, macOS the application bundle.
func registerProtocol() error { return nil }
