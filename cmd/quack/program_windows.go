package main

import (
	"context"
	"os/exec"
	"strconv"
)

func programGroup(*exec.Cmd) {}

// A console program without a window can't be asked to stop. Don't wait for
// taskkill, which goes on if quack ends first.
func stopProgram(cmd *exec.Cmd, _ bool) {
	kill := backgroundCommand(context.Background(), "taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	if kill.Start() == nil {
		go kill.Wait()
	}
}

// Nothing connects them to a program that has ended.
func stopLeftovers(*exec.Cmd) {}
