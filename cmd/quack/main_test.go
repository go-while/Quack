package main

import (
	"fmt"
	"os"
	"testing"
)

// Any test can save preferences, such as by opening the branch panel. Keep
// them all away from the settings of whoever runs the tests.
func TestMain(m *testing.M) {
	if root := os.Getenv("QUACK_GIT_EDIT"); root != "" {
		os.Exit(gitEditorMain(root)) // started by Git from a test
	}
	if mode := os.Getenv("QUACK_FAKE_EXT"); mode != "" {
		fakeExtensionHost(mode) // started by extensions_test.go
		os.Exit(0)
	}
	if jobs := os.Getenv(testJobs); jobs != "" {
		os.Exit(runShards(jobs))
	}
	// The race detector sleeps for a second at exit. This process has already
	// read its options, so this only spares helpers that tests start from it.
	os.Setenv("GORACE", os.Getenv("GORACE")+" atexit_sleep_ms=0")
	dir, err := os.MkdirTemp("", "quack-test-config-")
	if err == nil {
		err = os.Setenv("XDG_CONFIG_HOME", dir)
	}
	if err == nil && os.Getenv("QUACK_TEST_KILL_SAVE") == "" {
		err = os.Setenv("XDG_STATE_HOME", dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
