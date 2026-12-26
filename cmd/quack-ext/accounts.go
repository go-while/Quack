package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// The login that the user chose for an account in one project. It never holds
// the token.
type login struct {
	Server  string   `json:"server"` // with the port, if it isn't 443
	Name    string   `json:"name"`
	Command []string `json:"command,omitempty"`
	Git     string   `json:"git,omitempty"` // take the login that Git has for this server
}

// A pasted token is the only one that Quack keeps itself.
func (l login) pasted() bool { return len(l.Command) == 0 && l.Git == "" }

func (l login) source() string {
	switch {
	case l.Git != "":
		return "Git"
	case len(l.Command) > 0:
		return l.Command[0]
	}
	return "Pasted token"
}

func (l login) same(o login) bool {
	return l.Server == o.Server && l.Name == o.Name && l.Git == o.Git && slices.Equal(l.Command, o.Command)
}

type signedIn struct {
	login
	token string
}

// Accounts of one extension in one project. Only this type sees tokens.
type accountStore struct {
	ext, root string
	manifest  *extbridge.Manifest
	ask       func(ctx context.Context, method string, v any) (json.RawMessage, error)
	mu        sync.Mutex // also keeps two requests from looking for the same token
	tokens    map[string]signedIn
}

const maxToken = 8 << 10

var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,99}$`)

func signedOut(format string, args ...any) error {
	return extbridge.Errorf(extbridge.SignedOut, fmt.Sprintf(format, args...))
}

func reads(method string) bool { return method == http.MethodGet || method == http.MethodHead }

// Headers that can't change who asks, or turn a read into a write.
func accountHeader(name string) bool {
	switch name = strings.ToLower(name); name {
	case "accept", "accept-language", "content-type", "if-none-match", "if-modified-since", "user-agent":
		return true
	}
	return strings.HasSuffix(name, "-version")
}

// Check a request that gets the token of server.
func accountRequest(m *extbridge.Manifest, q fetchRequest, server string) (*url.URL, error) {
	v, ok := m.Permissions.Accounts[q.Account]
	if !ok {
		return nil, extbridge.Errorf(extbridge.PermissionDenied, "Add \""+q.Account+"\" to permissions.accounts in quack.json")
	}
	u, err := url.Parse(q.URL)
	if err != nil {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, "That is not a valid URL")
	}
	if u.Scheme != "https" || u.User != nil || strings.TrimSuffix(strings.ToLower(u.Host), ":443") != server {
		return nil, extbridge.Errorf(extbridge.PermissionDenied, "The login of "+v.Title+" is only for https://"+server)
	}
	if !reads(q.Method) {
		switch q.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			return nil, extbridge.Errorf(extbridge.InvalidArgument, "There is no method "+q.Method)
		}
		if !v.Write {
			return nil, extbridge.Errorf(extbridge.PermissionDenied, `Add "write": true to the account in quack.json`)
		}
	} else if q.Body != "" {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, "A "+q.Method+" request can't have a body")
	}
	if len(q.Body) > extbridge.MaxText {
		return nil, extbridge.Errorf(extbridge.TooLarge, "The body is over 1 MiB")
	}
	for k := range q.Headers {
		if !accountHeader(k) {
			return nil, extbridge.Errorf(extbridge.InvalidArgument, "The header "+k+" isn't allowed with an account")
		}
	}
	return u, nil
}

func (s *accountStore) request(ctx context.Context, q fetchRequest, in signedIn) (any, error) {
	req, err := http.NewRequestWithContext(ctx, q.Method, q.URL, strings.NewReader(q.Body))
	if err != nil {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, err.Error())
	}
	for k, v := range q.Headers {
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "Quack-extension")
	}
	v := s.manifest.Permissions.Accounts[q.Account]
	switch v.Auth {
	case "token":
		req.Header.Set("Authorization", "token "+in.token)
	case "private-token":
		req.Header.Set("Private-Token", in.token)
	default:
		req.Header.Set("Authorization", "Bearer "+in.token)
	}
	// Following a redirect would send the token somewhere else.
	r, err := send(req, func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse })
	if err != nil {
		return nil, err
	}
	if r.(fetchResponse).Status == http.StatusUnauthorized {
		return nil, signedOut("%s no longer accepts the login. Sign in again", v.Title)
	}
	return r, nil
}

func (s *accountStore) read(ctx context.Context, q fetchRequest) (any, error) {
	if !reads(q.Method) {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, "Use ctx.send to change something with an account")
	}
	return s.perform(ctx, q, nil)
}

func (s *accountStore) perform(ctx context.Context, q fetchRequest, confirm func(signedIn, *url.URL) (bool, error)) (any, error) {
	l, err := s.current(q.Account)
	if err != nil {
		return nil, err
	}
	u, err := accountRequest(s.manifest, q, l.Server)
	if err != nil {
		return nil, err
	}
	in, err := s.resolve(ctx, q.Account, l)
	if err != nil {
		return nil, err
	}
	if confirm != nil {
		if ok, err := confirm(in, u); err != nil || !ok {
			return nil, err
		}
	}
	r, err := s.request(ctx, q, in)
	if e := extbridge.AsError(err); e != nil && e.Code == extbridge.SignedOut {
		s.mu.Lock()
		delete(s.tokens, q.Account)
		s.mu.Unlock()
	}
	return r, err
}

func (s *accountStore) serve(ctx context.Context, method string, data json.RawMessage) (any, error) {
	var q struct {
		fetchRequest
		Run     uint64 `json:"run"`
		Server  string `json:"server"`
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal(data, &q); err != nil {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, err.Error())
	}
	if _, ok := s.manifest.Permissions.Accounts[q.Account]; !ok {
		return nil, extbridge.Errorf(extbridge.PermissionDenied, "Add \""+q.Account+"\" to permissions.accounts in quack.json")
	}
	type public struct {
		Name   string `json:"name"`
		Server string `json:"server"`
	}
	switch method {
	case "accounts.current":
		l, err := s.current(q.Account)
		if e := extbridge.AsError(err); e != nil {
			if e.Code == extbridge.SignedOut {
				return nil, nil
			}
			return nil, err
		}
		return public{l.Name, l.Server}, nil
	case "accounts.signIn":
		l, err := s.signIn(ctx, q.Run, q.Account, q.Server)
		if err != nil || l == nil {
			return nil, err
		}
		return public{l.Name, l.Server}, nil
	case "accounts.signOut":
		return nil, s.signOut(ctx, q.Account)
	case "http.send":
		if reads(q.Method) {
			return nil, extbridge.Errorf(extbridge.InvalidArgument, "Use http.fetch to read")
		}
		return s.perform(ctx, q.fetchRequest, func(in signedIn, u *url.URL) (bool, error) {
			b, err := s.ask(ctx, extbridge.Confirm, extbridge.WriteRequest{Run: q.Run, Name: in.Name, Server: in.Server,
				Method: q.Method, Path: u.RequestURI(), Summary: q.Summary, Fields: bodyFields(q.Body)})
			return string(b) == "true", err
		})
	}
	return nil, extbridge.Errorf(extbridge.InvalidArgument, "unknown call "+method)
}

// What the user sees of a body before sending it.
func bodyFields(body string) (list []string) {
	if body == "" {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &fields) != nil {
		return []string{fmt.Sprintf("%d bytes: %.200s", len(body), body)}
	}
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		if len(list) == 20 {
			return append(list, fmt.Sprintf("and %d more fields", len(fields)-20))
		}
		text := string(fields[k])
		var s string
		if json.Unmarshal(fields[k], &s) == nil {
			text = s
		}
		list = append(list, fmt.Sprintf("%.50s: %.400s", k, text))
	}
	return list
}

// Logins by project and account.
type loginFile map[string]map[string]login

func (s *accountStore) file() (string, loginFile, error) {
	dir, err := stateDir(s.ext)
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, "accounts.json")
	all := loginFile{}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, all, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &all)
	}
	return path, all, err
}

func (s *accountStore) change(f func(loginFile)) error {
	storageLock.Lock()
	defer storageLock.Unlock()
	path, all, err := s.file()
	if err != nil {
		return err
	}
	f(all)
	b, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return replaceFile(path, b)
}

// The chosen login, if the extension still describes the account like it did
// when the user chose it.
func (s *accountStore) current(id string) (login, error) {
	v, ok := s.manifest.Permissions.Accounts[id]
	if !ok {
		return login{}, extbridge.Errorf(extbridge.PermissionDenied, "Add \""+id+"\" to permissions.accounts in quack.json")
	}
	storageLock.Lock()
	_, all, err := s.file()
	storageLock.Unlock()
	if err != nil {
		return login{}, err
	}
	l, ok := all[s.root][id]
	if !ok || !s.usable(v, l) {
		return login{}, signedOut("Sign in to %s first", v.Title)
	}
	return l, nil
}

func (s *accountStore) usable(v extbridge.Account, l login) bool {
	return extbridge.ValidServer(l.Server) && (v.Server == "" || v.Server == l.Server) &&
		(l.Git == "" || l.Git == gitServer(v, l.Server)) && (len(l.Command) == 0 || slices.Equal(l.Command, tokenCommand(v, l.Server, l.Name)))
}

func tokenCommand(v extbridge.Account, server, name string) (list []string) {
	for _, arg := range v.TokenCommand {
		list = append(list, strings.NewReplacer("{account}", name, "{server}", server).Replace(arg))
	}
	return list
}

func gitServer(v extbridge.Account, server string) string {
	return strings.ReplaceAll(v.GitServer, "{server}", server)
}

func takesName(v extbridge.Account) bool {
	return slices.ContainsFunc(v.TokenCommand, func(s string) bool { return strings.Contains(s, "{account}") })
}

// Find the token of a login, and make sure that it belongs to that account.
// There is no other login to fall back to.
func (s *accountStore) resolve(ctx context.Context, id string, l login) (signedIn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in, ok := s.tokens[id]; ok && in.same(l) {
		return in, nil
	}
	v := s.manifest.Permissions.Accounts[id]
	token, err := "", error(nil)
	switch {
	case l.Git != "":
		token, err = gitCredential(ctx, "fill", "host="+l.Git+"\n")
	case len(l.Command) > 0:
		token, err = runTokenCommand(ctx, l.Command)
	default:
		token, err = s.credential(ctx, "fill", l, "")
	}
	if ctx.Err() != nil {
		return signedIn{}, ctx.Err()
	}
	if err != nil {
		return signedIn{}, signedOut("There is no login for %s on %s. Sign in again", l.Name, l.Server)
	}
	in := signedIn{l, token}
	name, err := s.whoAmI(ctx, id, in)
	if err != nil {
		return signedIn{}, err
	}
	if name != l.Name {
		return signedIn{}, signedOut("The login of %s now belongs to %s, not %s. Sign in again", v.Title, name, l.Name)
	}
	s.tokens[id] = in
	return in, nil
}

func (s *accountStore) whoAmI(ctx context.Context, id string, in signedIn) (string, error) {
	v := s.manifest.Permissions.Accounts[id]
	r, err := s.request(ctx, fetchRequest{URL: "https://" + in.Server + v.WhoAmI.Path, Method: http.MethodGet, Account: id}, in)
	if err != nil {
		return "", err
	}
	res := r.(fetchResponse)
	var fields map[string]json.RawMessage
	var name string
	if res.Status != http.StatusOK || json.Unmarshal([]byte(res.Body), &fields) != nil || json.Unmarshal(fields[v.WhoAmI.Name], &name) != nil || !namePattern.MatchString(name) {
		return "", extbridge.Errorf(extbridge.Failed, fmt.Sprintf("%s did not say whose login this is (status %d)", in.Server, res.Status))
	}
	return name, nil
}

func validToken(b []byte) (string, error) {
	token := strings.TrimSpace(string(b))
	if token == "" || len(token) > maxToken || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r >= 0x7f }) {
		return "", errors.New("not a token")
	}
	return token, nil
}

// Programs run outside of the project, so its files can't change what they
// do. Tokens in the environment would replace the login that the user chose.
func accountProgram(ctx context.Context, name string, args ...string) (*exec.Cmd, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, name, args...)
	configure(cmd)
	cmd.Dir, cmd.WaitDelay = home, time.Second
	for _, v := range os.Environ() {
		if k, _, _ := strings.Cut(v, "="); !strings.HasSuffix(strings.ToUpper(k), "_TOKEN") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	return cmd, nil
}

func runTokenCommand(ctx context.Context, args []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd, err := accountProgram(ctx, args[0], args[1:]...)
	if err != nil {
		return "", err
	}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return validToken(out)
}

// Git's credential helper keeps pasted tokens. The made-up host keeps them
// apart from the logins that Git itself uses, and from other extensions.
func (s *accountStore) credential(ctx context.Context, action string, l login, token string) (string, error) {
	text := "host=" + strings.ReplaceAll(l.Server, ":", "-") + "." + s.ext + ".quack.invalid\nusername=" + l.Name + "\n"
	if token != "" {
		text += "password=" + token + "\n"
	}
	return gitCredential(ctx, action, text)
}

func gitCredential(ctx context.Context, action, fields string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd, err := accountProgram(ctx, "git", "-c", "credential.interactive=false", "-c", "core.askPass=", "credential", action)
	if err != nil {
		return "", err
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_ASKPASS=", "SSH_ASKPASS=")
	cmd.Stdin = strings.NewReader("protocol=https\n" + fields + "\n")
	out, err := cmd.Output()
	if err != nil || action != "fill" {
		return "", err
	}
	for _, line := range strings.Split(string(out), "\n") {
		if password, ok := strings.CutPrefix(line, "password="); ok {
			return validToken([]byte(password))
		}
	}
	return "", errors.New("no password")
}

func parseServer(text string) (string, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	if rest, ok := strings.CutPrefix(text, "https://"); ok {
		text, _, _ = strings.Cut(rest, "/")
	}
	text = strings.TrimSuffix(text, ":443")
	if !extbridge.ValidServer(text) {
		return "", extbridge.Errorf(extbridge.InvalidArgument, "Enter a server like git.example.com. It must use https")
	}
	return text, nil
}

// Ask the user for a login. A nil login means that they closed a question.
func (s *accountStore) signIn(ctx context.Context, run uint64, id, server string) (*login, error) {
	v := s.manifest.Permissions.Accounts[id]
	prompt := func(method, title, value string) (string, bool, error) {
		b, err := s.ask(ctx, method, map[string]any{"run": run, "title": title, "value": value})
		var text *string
		if err == nil {
			err = json.Unmarshal(b, &text)
		}
		if err != nil || text == nil {
			return "", false, err
		}
		return *text, true, nil
	}
	if v.Server != "" {
		server = v.Server
	} else {
		text, ok, err := prompt("ui.prompt", v.Title+" server", server)
		if err != nil || !ok {
			return nil, err
		}
		if server, err = parseServer(text); err != nil {
			return nil, err
		}
	}

	type option struct {
		extbridge.PickItem
		login *login
		kind  string
	}
	var options []option
	storageLock.Lock()
	_, all, err := s.file()
	storageLock.Unlock()
	if err != nil {
		return nil, err
	}
	for _, root := range slices.Sorted(maps.Keys(all)) {
		l, ok := all[root][id]
		if ok && l.Server == server && s.usable(v, l) && !slices.ContainsFunc(options, func(o option) bool { return o.login.same(l) }) {
			options = append(options, option{extbridge.PickItem{Label: "Continue as " + l.Name, Note: l.source()}, &l, ""})
		}
	}
	if v.TokenCommand != nil {
		options = append(options, option{extbridge.PickItem{Label: "Run “" + strings.Join(tokenCommand(v, server, "NAME"), " ") + "”"}, nil, "command"})
	}
	if v.GitServer != "" {
		options = append(options, option{extbridge.PickItem{Label: "Use Git's login for " + gitServer(v, server)}, nil, "git"})
	}
	options = append(options, option{extbridge.PickItem{Label: "Paste a token"}, nil, "paste"})
	items := make([]extbridge.PickItem, len(options))
	for i, o := range options {
		items[i] = o.PickItem
	}
	b, err := s.ask(ctx, "ui.pick", map[string]any{"run": run, "title": "Sign in to " + server, "items": items})
	if err != nil {
		return nil, err
	}
	var at *int
	if err := json.Unmarshal(b, &at); err != nil || at == nil || *at < 0 || *at >= len(options) {
		return nil, err
	}

	o := options[*at]
	in := signedIn{login: login{Server: server}}
	switch {
	case o.login != nil:
		if in, err = s.resolve(ctx, id, *o.login); err != nil {
			return nil, err
		}
	case o.kind == "git":
		in.Git = gitServer(v, server)
		if in.token, err = gitCredential(ctx, "fill", "host="+in.Git+"\n"); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, signedOut("Git has no login for %s", in.Git)
		}
		if in.Name, err = s.whoAmI(ctx, id, in); err != nil {
			return nil, err
		}
	case o.kind == "command":
		if takesName(v) {
			name, ok, err := prompt("ui.prompt", v.Title+" account name", "")
			if err != nil || !ok {
				return nil, err
			}
			in.Name = strings.TrimSpace(name)
			if !namePattern.MatchString(in.Name) {
				return nil, extbridge.Errorf(extbridge.InvalidArgument, "That is not an account name")
			}
		}
		in.Command = tokenCommand(v, server, in.Name)
		if in.token, err = runTokenCommand(ctx, in.Command); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, signedOut("“%s” gave no login", strings.Join(in.Command, " "))
		}
		name, err := s.whoAmI(ctx, id, in)
		if err != nil {
			return nil, err
		}
		if in.Name != "" && !strings.EqualFold(name, in.Name) {
			return nil, signedOut("That login belongs to %s, not %s", name, in.Name)
		}
		in.Name, in.Command = name, tokenCommand(v, server, name)
	default:
		text, ok, err := prompt(extbridge.Secret, "Token for "+server, "")
		if err != nil || !ok {
			return nil, err
		}
		if in.token, err = validToken([]byte(text)); err != nil {
			return nil, extbridge.Errorf(extbridge.InvalidArgument, "That is not a token")
		}
		if in.Name, err = s.whoAmI(ctx, id, in); err != nil {
			return nil, err
		}
		s.credential(ctx, "approve", in.login, in.token)
		if saved, _ := s.credential(ctx, "fill", in.login, ""); saved != in.token {
			s.ask(ctx, "ui.notify", extbridge.Notice{Text: "Git has no credential helper to keep the token, so the login ends with this window", Level: "warning"})
		}
	}
	s.mu.Lock()
	s.tokens[id] = in
	s.mu.Unlock()
	return &in.login, s.change(func(all loginFile) {
		if all[s.root] == nil {
			all[s.root] = make(map[string]login)
		}
		all[s.root][id] = in.login
	})
}

func (s *accountStore) signOut(ctx context.Context, id string) error {
	s.mu.Lock()
	delete(s.tokens, id)
	s.mu.Unlock()
	var old login
	used := false
	err := s.change(func(all loginFile) {
		old = all[s.root][id]
		delete(all[s.root], id)
		if len(all[s.root]) == 0 {
			delete(all, s.root)
		}
		for _, logins := range all {
			for _, l := range logins {
				used = used || l.same(old)
			}
		}
	})
	if err == nil && old.Name != "" && old.pasted() && !used {
		s.credential(ctx, "reject", old, "")
	}
	return err
}

// Delete the logins and data of an extension.
func forget(id string) error {
	if !extbridge.ValidID(id) {
		return fmt.Errorf("%q is not the id of an extension", id)
	}
	dir, err := stateDir(id)
	if err != nil {
		return err
	}
	s := &accountStore{ext: id}
	_, all, err := s.file()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, logins := range all {
		for _, l := range logins {
			if l.pasted() {
				if _, err := s.credential(ctx, "reject", l, ""); err != nil {
					return fmt.Errorf("Git could not delete the login of %s: %w", l.Name, err)
				}
			}
		}
	}
	return os.RemoveAll(dir)
}
