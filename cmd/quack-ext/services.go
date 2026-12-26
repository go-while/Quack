package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const (
	maxResponse = 3 << 20 // leaves room for the escaped text in a message
	maxStorage  = 1 << 20
)

func allowedURL(m *extbridge.Manifest, raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, "That is not a valid URL")
	}
	if u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return nil, extbridge.Errorf(extbridge.PermissionDenied, "Only https URLs without a port or credentials are allowed")
	}
	if !slices.Contains(m.Permissions.Hosts, u.Hostname()) {
		return nil, extbridge.Errorf(extbridge.PermissionDenied, "Add \""+u.Hostname()+"\" to permissions.hosts in quack.json")
	}
	return u, nil
}

type fetchRequest struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	Account string            `json:"account"`
}

type fetchResponse struct {
	Status  int               `json:"status"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

var transport http.RoundTripper = &http.Transport{
	Proxy:               http.ProxyFromEnvironment,
	DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
	TLSHandshakeTimeout: 10 * time.Second,
	ForceAttemptHTTP2:   true,
	MaxIdleConns:        8,
	IdleConnTimeout:     30 * time.Second,
}

func fetch(ctx context.Context, m *extbridge.Manifest, q fetchRequest) (any, error) {
	if _, err := allowedURL(m, q.URL); err != nil {
		return nil, err
	}
	if len(q.Body) > extbridge.MaxText {
		return nil, extbridge.Errorf(extbridge.TooLarge, "The body is over 1 MiB")
	}
	req, err := http.NewRequestWithContext(ctx, q.Method, q.URL, strings.NewReader(q.Body))
	if err != nil {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, err.Error())
	}
	for k, v := range q.Headers {
		if strings.EqualFold(k, "Host") {
			continue
		}
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "Quack-extension")
	}
	return send(req, func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if _, err := allowedURL(m, next.URL.String()); err != nil {
			return err
		}
		// Go only drops the headers it knows to be secret.
		if next.URL.Host != via[0].URL.Host {
			for k := range q.Headers {
				next.Header.Del(k)
			}
		}
		return nil
	})
}

func send(req *http.Request, redirect func(*http.Request, []*http.Request) error) (any, error) {
	client := http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: redirect}
	res, err := client.Do(req)
	if err != nil {
		var denied *extbridge.Error
		if errors.As(err, &denied) {
			return nil, denied
		}
		return nil, extbridge.Errorf(extbridge.Network, err.Error())
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return nil, extbridge.Errorf(extbridge.Network, err.Error())
	}
	if len(b) > maxResponse {
		return nil, extbridge.Errorf(extbridge.TooLarge, "The response is over 3 MiB")
	}
	r := fetchResponse{Status: res.StatusCode, URL: res.Request.URL.String(), Headers: map[string]string{}, Body: string(b)}
	for k, v := range res.Header {
		r.Headers[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	return r, nil
}

// Read a file of the project. A link can't lead out of it.
func readProjectFile(dir string, data json.RawMessage) (any, error) {
	var q struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(data, &q); err != nil {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, err.Error())
	}
	name := filepath.FromSlash(q.Path)
	if !filepath.IsLocal(name) {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, "The path must stay inside the project")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(name) // opening a pipe would block
	if errors.Is(err, fs.ErrNotExist) {
		return nil, extbridge.Errorf(extbridge.NotFound, "There is no file "+q.Path)
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, q.Path+" is not a file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, extbridge.MaxText+1))
	if err != nil {
		return nil, err
	}
	if len(b) > extbridge.MaxText {
		return nil, extbridge.Errorf(extbridge.TooLarge, q.Path+" is over 1 MiB")
	}
	if !utf8.Valid(b) {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, q.Path+" is not UTF-8 text")
	}
	return string(b), nil
}

func stateDir(id string) (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "state")
	}
	dir := filepath.Join(base, "quack", "extensions", id)
	return dir, os.MkdirAll(dir, 0o700)
}

// Replace a file in one step, so that a killed host leaves the old one.
func replaceFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// Every window reads the file again, but two that write at the same moment
// keep the last one.
var storageLock sync.Mutex

func store(id, method string, data json.RawMessage) (any, error) {
	var q struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(data, &q); err != nil {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, err.Error())
	}
	storageLock.Lock()
	defer storageLock.Unlock()
	dir, err := stateDir(id)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "storage.json")
	values := map[string]json.RawMessage{}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &values)
	} else if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return nil, err
	}
	switch method {
	case "storage.get":
		if v := values[q.Key]; v != nil {
			return v, nil
		}
		return nil, nil
	case "storage.set":
		values[q.Key] = q.Value
	case "storage.remove":
		delete(values, q.Key)
	}
	if b, err = json.Marshal(values); err != nil {
		return nil, err
	}
	if len(b) > maxStorage {
		return nil, extbridge.Errorf(extbridge.TooLarge, "The storage of an extension is limited to 1 MiB")
	}
	return nil, replaceFile(path, b)
}
