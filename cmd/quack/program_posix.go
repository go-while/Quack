//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// A program and everything it starts are one group, unless a child leaves it
// on purpose, as daemons do.
func programGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func stopProgram(cmd *exec.Cmd, force bool) {
	signal := syscall.SIGTERM
	if force {
		signal = syscall.SIGKILL
	}
	syscall.Kill(-cmd.Process.Pid, signal)
}

// What the program left running when it ended.
func stopLeftovers(cmd *exec.Cmd) { stopProgram(cmd, true) }
