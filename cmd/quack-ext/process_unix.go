//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

func configure(cmd *exec.Cmd) {}

// Leave the processor to the editor. On Linux the priority belongs to a
// thread, and later threads inherit it from the one that starts them.
func lowerPriority() {
	tasks, err := os.ReadDir("/proc/self/task")
	if err != nil {
		syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10)
		return
	}
	for _, t := range tasks {
		if id, err := strconv.Atoi(t.Name()); err == nil {
			syscall.Setpriority(syscall.PRIO_PROCESS, id, 10)
		}
	}
}
