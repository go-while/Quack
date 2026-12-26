// Command quack-ext compiles, tests and runs extensions. quack starts it when
// the user first runs a command of an extension.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"slices"

	"github.com/QuackEditor/Quack/internal/readme"
	"github.com/QuackEditor/Quack/internal/registry"
)

const usage = `Usage: quack-ext <command> <folder> [--json]

  new     Start an extension in a new folder
  check   Check quack.json, build and check types
  test    Run src/*.test.ts against a fake editor
  types   Write the types of this version to .quack`

// Set by the build. The cache must not outlive a change of the compiler.
var appVersion = "dev"

func buildVersion() string {
	if appVersion == "dev" {
		if exe, err := os.Executable(); err == nil {
			if info, err := os.Stat(exe); err == nil {
				return fmt.Sprint(info.Size(), info.ModTime().UnixNano())
			}
		}
	}
	return appVersion
}

func fatal(text string) {
	fmt.Fprintln(os.Stderr, "quack-ext:", text)
	os.Exit(1)
}

func main() {
	args := os.Args[1:]
	asJSON := slices.Contains(args, "--json")
	args = slices.DeleteFunc(args, func(s string) bool { return s == "--json" })
	switch {
	case len(args) == 3 && args[0] == "readme": // Parse data only, without starting an extension host.
		src, err := io.ReadAll(io.LimitReader(os.Stdin, registry.MaxReadme+1))
		if err != nil || len(src) > registry.MaxReadme {
			fatal("invalid README")
		}
		lines := readme.Render(registry.Entry{ReadmeMarkdown: string(src), Repository: args[1], Commit: args[2]})
		if err := json.NewEncoder(os.Stdout).Encode(lines); err != nil {
			fatal(err.Error())
		}
		return
	case len(args) == 1 && args[0] == "serve":
		lowerPriority()
		runtime.GOMAXPROCS(min(2, runtime.NumCPU()))
		debug.SetMemoryLimit(memoryLimit)
		if err := newHost(os.Stdout).serve(os.Stdin); err != nil {
			fatal(err.Error())
		}
		return
	case len(args) == 4 && args[0] == "bundle": // for the host
		lowerPriority()
		b, err := compile(args[1], args[2])
		if err == nil {
			err = replaceFile(args[3], b)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	case len(args) == 2 && args[0] == "forget": // when Quack uninstalls it
		if err := forget(args[1]); err != nil {
			fatal(err.Error())
		}
		return
	case len(args) != 2:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch args[0] {
	case "new":
		err = create(args[1])
	case "types":
		if _, err = os.Stat(args[1]); err == nil {
			err = writeTypes(args[1])
		}
	case "check":
		os.Exit(check(args[1]).print(os.Stdout, asJSON))
	case "test":
		os.Exit(runTests(args[1]).print(os.Stdout, asJSON))
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fatal(err.Error())
	}
}
