package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/registry"
)

type projectInUse string

func (projectInUse) Error() string { return "this folder is already open in Quack" }

// Windows locks byte zero. The rest of the lock file is readable by
// another launcher while the editor retains exclusive session ownership.
func windowOwner(lock *os.File) projectInUse {
	var path [108]byte
	n, _ := lock.ReadAt(path[:], 1)
	return projectInUse(path[:n])
}

// Walk from the file's parent towards the volume root. Probe the actual
// session locks without creating sessions or depending on the recent list.
func forwardFile(ctx context.Context, path string) bool {
	base, err := stateHome()
	if err != nil {
		return false
	}
	dir := filepath.Dir(path)
	for {
		lock, err := os.Open(filepath.Join(sessionDir(base, dir), "lock"))
		if err == nil {
			owner := windowOwner(lock)
			lock.Close()
			name, err := filepath.Rel(dir, path)
			if err == nil && owner.raise(ctx, name) {
				return true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// A folder-only editor replies with 1 on connection. Require a distinct
// acknowledgement for files so an older window can't drop the filename.
func activationAck(file string) byte {
	if strings.HasPrefix(file, "quack://") {
		return 5
	}
	if file != "" {
		return 2
	}
	return 1
}

func (owner projectInUse) raise(ctx context.Context, file string) bool {
	if owner == "" {
		return false
	}
	path := string(owner)
	pid, err := strconv.Atoi(filepath.Base(path))
	if err != nil || pid <= 0 {
		return false
	}
	allowForeground(pid)
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return false
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Second))
	// NUL terminates the path even when a filename contains newlines.
	if _, err := io.WriteString(conn, file+"\x00"); err != nil {
		return false
	}
	var ack [1]byte
	_, err = io.ReadFull(conn, ack[:])
	return err == nil && ack[0] == activationAck(file)
}

func (s *session) handleActivation(ctx context.Context, conn net.Conn, post func(string) bool) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Second))
	request, err := bufio.NewReader(io.LimitReader(conn, 64<<10)).ReadString(0)
	if err != nil {
		return
	}
	file := request[:len(request)-1]
	if file == syncHandshake && s.peers != nil {
		s.holdWindow(ctx, conn)
		return
	}
	if strings.HasPrefix(file, "quack://") {
		if _, err := registry.ParseInstall(file); err != nil || s.remote != nil {
			return
		}
	} else if file != "" && (s.remote != nil || filepath.Clean(file) != file || !s.projectFile(file)) {
		return
	}
	if post(file) {
		conn.Write([]byte{activationAck(file)})
	}
}

func (s *session) listenForRaise(post func(string) bool) (func(), error) {
	return listenLocal("quack-window-", func(path string) error {
		if err := s.lock.Truncate(1); err != nil {
			return err
		}
		_, err := s.lock.WriteAt([]byte(path), 1)
		return err
	}, func() { s.lock.Truncate(1) }, func(ctx context.Context, conn net.Conn) {
		s.handleActivation(ctx, conn, post)
	})
}

// Publish the socket path once it accepts connections and withdraw it
// before closing. The returned stop function waits for the last handler.
func listenLocal(prefix string, publish func(string) error, withdraw func(), handle func(context.Context, net.Conn)) (func(), error) {
	// Keep the socket private and short even with a long state directory.
	base := "/tmp"
	if runtime.GOOS == "windows" {
		base = os.TempDir()
	}
	dir, err := os.MkdirTemp(base, prefix)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, strconv.Itoa(os.Getpid()))
	listener, err := net.Listen("unix", path)
	if err != nil {
		os.Remove(dir)
		return nil, err
	}
	if err = publish(path); err != nil {
		listener.Close()
		os.Remove(dir)
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			handle(ctx, conn)
		}
	}()
	return func() {
		withdraw()
		listener.Close()
		cancel()
		<-done // No SDL events may be posted after window teardown.
		os.Remove(dir)
	}, nil
}
