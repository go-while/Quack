package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

type responseError struct {
	Code    int
	Message string
}

func (e *responseError) Error() string { return e.Message }

type message struct {
	ID             json.RawMessage
	Method         string
	Params, Result json.RawMessage
	Error          *responseError
}

func readMessage(r *bufio.Reader) (message, error) {
	var msg message
	size := 0
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return msg, err
		}
		if line == "\r\n" {
			break
		}
		key, value, _ := strings.Cut(line, ":")
		if strings.EqualFold(key, "Content-Length") {
			size, err = strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return msg, err
			}
		}
	}
	if size <= 0 || size > 32<<20 {
		return msg, errors.New("invalid language server message size")
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return msg, err
	}
	err := json.Unmarshal(body, &msg)
	return msg, err
}

// Foreground requests and a background token request can overlap.
// The reader also drains notifications and answers server requests.
type server struct {
	cmd            *exec.Cmd
	stderr         startupLog
	in             io.WriteCloser
	write          sync.Mutex
	pendingMu      sync.Mutex
	pending        map[int]chan message
	disconnected   chan struct{}
	done           chan struct{}
	next           int
	folder         map[string]string
	config         *lspbridge.Server // from an extension, or nil
	drafts         map[string]openDraft
	clean          map[string]diskStamp // drafts read from disk
	stopPull       context.CancelFunc
	version        int
	incremental    bool
	save, saveText bool
	provider       *struct{ Identifier string }
	diagnosticURI  string
	diagnostics    diagnosticInbox
	tokens         tokenSession
	disk           diskFiles
}

// Keep a bounded excerpt for startup errors while always draining the pipe.
type startupLog []byte

func (log *startupLog) Write(data []byte) (int, error) {
	*log = append(*log, data[:min(len(data), 1024-len(*log))]...)
	return len(data), nil
}

func startServer(name string, args []string, folder map[string]string) (*server, error) {
	cmd := serverCommand(name, args)
	configure(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	s := &server{cmd: cmd, in: in, folder: folder, pending: make(map[int]chan message), disconnected: make(chan struct{}), done: make(chan struct{})}
	cmd.Stderr = &s.stderr
	cmd.WaitDelay = time.Second
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	s.tokens.refresh = make(chan struct{}, 1)
	s.diagnostics.changed = make(chan struct{}, 1)
	s.diagnostics.refresh = make(chan struct{}, 1)
	s.diagnostics.project = make(chan struct{}, 1)
	go s.receive(bufio.NewReader(out))
	return s, nil
}

func (s *server) receive(r *bufio.Reader) {
	defer close(s.done)
	defer s.cmd.Wait()
	defer close(s.disconnected)
	for {
		msg, err := readMessage(r)
		if err != nil {
			return
		}
		if len(msg.ID) == 0 {
			if msg.Method == "textDocument/publishDiagnostics" {
				var p struct {
					URI         string
					Version     *int
					Diagnostics []serverDiagnostic
				}
				if json.Unmarshal(msg.Params, &p) == nil {
					s.diagnostics.publish(canonicalURI(p.URI), p.Version, p.Diagnostics)
				}
			}
			continue
		}
		if msg.Method == "" {
			id, err := strconv.Atoi(string(msg.ID))
			if err == nil {
				s.pendingMu.Lock()
				ch := s.pending[id]
				delete(s.pending, id)
				s.pendingMu.Unlock()
				if ch != nil {
					ch <- msg
				}
			}
			continue
		}
		reply := map[string]any{"id": msg.ID}
		switch msg.Method {
		case "workspace/configuration":
			var params struct{ Items []struct{ Section string } }
			json.Unmarshal(msg.Params, &params)
			result := make([]json.RawMessage, len(params.Items))
			for i, item := range params.Items {
				result[i] = s.setting(item.Section)
			}
			reply["result"] = result
		case "workspace/workspaceFolders":
			reply["result"] = []any{s.folder}
		case "workspace/diagnostic/refresh":
			signal(s.diagnostics.refresh)
			reply["result"] = nil
		case "workspace/semanticTokens/refresh":
			signal(s.tokens.refresh)
			reply["result"] = nil
		case "client/registerCapability", "client/unregisterCapability", "window/workDoneProgress/create", "window/showMessageRequest":
			reply["result"] = nil
		default:
			reply["error"] = map[string]any{"code": -32601, "message": "Unsupported client request"}
		}
		// A write can wait until the server reads again, and the server may
		// first wait for us to read its output.
		go s.send(reply)
	}
}

// setting finds a section such as "yaml.format", or null without one.
func (s *server) setting(section string) json.RawMessage {
	if s.config == nil {
		return nil
	}
	v := s.config.Settings
	for section != "" && v != nil {
		var object map[string]json.RawMessage
		json.Unmarshal(v, &object)
		if exact, ok := object[section]; ok {
			return exact
		}
		var key string
		key, section, _ = strings.Cut(section, ".")
		v = object[key]
	}
	return v
}

func (s *server) send(msg map[string]any) error {
	msg["jsonrpc"] = "2.0"
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	s.write.Lock()
	defer s.write.Unlock()
	if _, err := fmt.Fprintf(s.in, "Content-Length: %d\r\n\r\n", len(data)); err != nil {
		return err
	}
	_, err = s.in.Write(data)
	return err
}

func (s *server) notify(method string, params any) error {
	return s.send(map[string]any{"method": method, "params": params})
}

func (s *server) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ch := make(chan message, 1)
	s.pendingMu.Lock()
	s.next++
	id := s.next
	s.pending[id] = ch
	s.pendingMu.Unlock()
	defer func() {
		s.pendingMu.Lock()
		delete(s.pending, id)
		s.pendingMu.Unlock()
	}()
	if err := s.send(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		s.notify("$/cancelRequest", map[string]int{"id": id})
		return nil, ctx.Err()
	case <-s.disconnected:
		return nil, fmt.Errorf("%s stopped responding", s.cmd.Args[0])
	case msg := <-ch:
		if msg.Error != nil {
			return nil, msg.Error
		}
		return msg.Result, nil
	}
}

// A workspace reload can invalidate a request even though the draft
// hasn't changed. rust-analyzer also returns empty results during startup.
func (s *server) lookup(ctx context.Context, method string, params any, loadingRust bool) (json.RawMessage, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		result, err := s.call(ctx, method, params)
		var rpcErr *responseError
		retry := errors.As(err, &rpcErr) && (rpcErr.Code == -32801 || rpcErr.Code == -32802)
		if loadingRust && err == nil && (string(result) == "null" || string(result) == "[]") {
			retry = true
		}
		if !retry || time.Now().After(deadline) {
			return result, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (s *server) close() {
	s.tokens.clear()
	s.cancelPull()
	timer := time.AfterFunc(time.Second, func() { terminate(s.cmd) })
	defer timer.Stop()
	if _, err := s.call(context.Background(), "shutdown", nil); err == nil {
		s.notify("exit", nil)
	}
	s.in.Close()
	<-s.done
}
