package extbridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const ManifestName = "quack.json"

// Manifest is the only place that declares commands and permissions, so that
// quack can list them without running the extension.
type Manifest struct {
	Schema      string             `json:"$schema,omitempty"`
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Version     string             `json:"version"`
	Description string             `json:"description,omitempty"`
	Author      string             `json:"author,omitempty"`
	License     string             `json:"license,omitempty"`
	Categories  []string           `json:"categories,omitempty"`
	Icon        string             `json:"icon,omitempty"`
	Screenshots []string           `json:"screenshots,omitempty"`
	API         int                `json:"api"`
	Main        string             `json:"main,omitempty"` // only language servers need no code
	Commands    map[string]Command `json:"commands,omitempty"`
	Views       map[string]View    `json:"views,omitempty"`
	Permissions Permissions        `json:"permissions,omitempty"`

	LanguageServers map[string]LanguageServer `json:"languageServers,omitempty"`
}

type Command struct {
	Title    string `json:"title"`
	Shortcut string `json:"shortcut,omitempty"` // used only while nothing else has it
}

// View is a list in the sidebar.
type View struct {
	Title          string `json:"title"`
	Shortcut       string `json:"shortcut,omitempty"`
	RefreshOnFocus bool   `json:"refreshOnFocus,omitempty"`
}

type Permissions struct {
	Documents string   `json:"documents,omitempty"` // read or edit
	Project   string   `json:"project,omitempty"`   // read
	Hosts     []string `json:"hosts,omitempty"`
	Git       string   `json:"git,omitempty"`      // read or checkout
	Commands  []string `json:"commands,omitempty"` // keys of QuackCommands

	Programs       map[string][]string `json:"programs,omitempty"`       // with their arguments
	CustomPrograms map[string]string   `json:"customPrograms,omitempty"` // titles, the user types the command
	Accounts       map[string]Account  `json:"accounts,omitempty"`
}

// Account describes how to sign in to a service. The host does all of it, so
// the extension never sees the token.
type Account struct {
	Title        string   `json:"title"`
	Server       string   `json:"server,omitempty"` // the user enters one if it is empty
	WhoAmI       WhoAmI   `json:"whoami"`
	Auth         string   `json:"auth,omitempty"` // bearer, token or private-token
	TokenCommand []string `json:"tokenCommand,omitempty"`
	GitServer    string   `json:"gitServer,omitempty"` // whose login in Git also works here
	Write        bool     `json:"write,omitempty"`
}

// WhoAmI is a request that tells whose token it is.
type WhoAmI struct {
	Path string `json:"path"`
	Name string `json:"name"` // the field with the name
}

var (
	idPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)
	commandPattern = regexp.MustCompile(`^[a-z][a-zA-Z0-9-]*$`)
	hostPattern    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	serverPattern  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(:[1-9][0-9]{0,4})?$`)
	programPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
	versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
)

func ReadManifest(dir string) (*Manifest, error) {
	f, err := os.Open(filepath.Join(dir, ManifestName))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<10+1))
	if err != nil {
		return nil, err
	}
	if len(b) > 64<<10 {
		return nil, errors.New(ManifestName + " is over 64 KiB")
	}
	return ParseManifest(b)
}

func ParseManifest(b []byte) (*Manifest, error) {
	m := new(Manifest)
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields() // a misspelled permission must not go unnoticed
	if err := dec.Decode(m); err != nil {
		return nil, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("unexpected data after the manifest")
	}
	return m, m.validate()
}

func oneLine(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= limit && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029'
	})
}

func ValidID(s string) bool { return len(s) <= 64 && idPattern.MatchString(s) }

func (m *Manifest) validate() error {
	switch {
	case !ValidID(m.ID):
		return fmt.Errorf("id: %q must look like \"publisher.name\", in lowercase", m.ID)
	case !oneLine(m.Name, 40):
		return errors.New("name: must be one line of at most 40 bytes")
	case !versionPattern.MatchString(m.Version):
		return fmt.Errorf("version: %q must look like \"1.0.0\"", m.Version)
	case m.API != API:
		return fmt.Errorf("api: this version of Quack supports %d, not %d", API, m.API)
	case m.Main == "" && (len(m.LanguageServers) == 0 || len(m.Commands)+len(m.Views) > 0 || m.Permissions.Digest() != Permissions{}.Digest()):
		return errors.New("main: name the .ts file with the code. Only an extension that just adds language servers needs none")
	case m.Main != "" && (!filepath.IsLocal(filepath.FromSlash(m.Main)) || !strings.HasSuffix(m.Main, ".ts")):
		return fmt.Errorf("main: %q must be a .ts file inside the extension", m.Main)
	case m.Main != "" && len(m.Commands)+len(m.Views) == 0:
		return errors.New("commands: declare a command or a view, since nothing else starts the code of an extension")
	case len(m.Commands) > 100:
		return errors.New("commands: at most 100")
	case len(m.Views) > 20:
		return errors.New("views: at most 20")
	case m.Permissions.Documents != "" && m.Permissions.Documents != "read" && m.Permissions.Documents != "edit":
		return errors.New(`permissions.documents: must be "read" or "edit"`)
	case m.Permissions.Project != "" && m.Permissions.Project != "read":
		return errors.New(`permissions.project: must be "read"`)
	case m.Permissions.Git != "" && m.Permissions.Git != "read" && m.Permissions.Git != "checkout":
		return errors.New(`permissions.git: must be "read" or "checkout"`)
	case len(m.Permissions.Accounts) > 10:
		return errors.New("permissions.accounts: at most 10")
	}
	if m.Author != "" && !oneLine(m.Author, 120) || m.License != "" && !oneLine(m.License, 120) ||
		len(m.Categories) > 10 || slices.ContainsFunc(m.Categories, func(v string) bool { return !oneLine(v, 40) }) {
		return errors.New("invalid author, license or categories")
	}
	imagePath := func(v string) bool {
		return oneLine(v, 255) && filepath.IsLocal(filepath.FromSlash(v)) && !strings.ContainsAny(v, "\\:") && filepath.ToSlash(filepath.Clean(v)) == v
	}
	if m.Icon != "" && !imagePath(m.Icon) || len(m.Screenshots) > 6 || slices.ContainsFunc(m.Screenshots, func(v string) bool { return !imagePath(v) }) {
		return errors.New("use repository paths for the icon and up to six screenshots")
	}
	for id, c := range m.Commands {
		if !commandPattern.MatchString(id) {
			return fmt.Errorf("commands.%s: use letters, digits and dashes, starting with a lowercase letter", id)
		}
		if !oneLine(c.Title, 80) {
			return fmt.Errorf("commands.%s.title: must be one line of at most 80 bytes", id)
		}
		if err := checkShortcut(c.Shortcut); err != nil {
			return fmt.Errorf("commands.%s.%w", id, err)
		}
	}
	for id, v := range m.Views {
		if !commandPattern.MatchString(id) {
			return fmt.Errorf("views.%s: use letters, digits and dashes, starting with a lowercase letter", id)
		}
		if !oneLine(v.Title, 40) {
			return fmt.Errorf("views.%s.title: must be one line of at most 40 bytes", id)
		}
		if err := checkShortcut(v.Shortcut); err != nil {
			return fmt.Errorf("views.%s.%w", id, err)
		}
	}
	for _, host := range m.Permissions.Hosts {
		if !hostPattern.MatchString(host) {
			return fmt.Errorf("permissions.hosts: %q must be a lowercase host name without a scheme, port or wildcard", host)
		}
	}
	for i, id := range m.Permissions.Commands {
		if err := m.Permissions.CheckCommand(id); err != nil {
			return fmt.Errorf("permissions.commands: %w", err)
		}
		if slices.Contains(m.Permissions.Commands[:i], id) {
			return fmt.Errorf("permissions.commands: %q is there twice", id)
		}
	}
	if err := m.Permissions.validatePrograms(); err != nil {
		return err
	}
	if err := m.validateServers(); err != nil {
		return err
	}
	for id, v := range m.Permissions.Accounts {
		if err := v.validate(); err != nil {
			return fmt.Errorf("permissions.accounts.%s.%w", id, err)
		}
		if !commandPattern.MatchString(id) {
			return fmt.Errorf("permissions.accounts.%s: use letters, digits and dashes, starting with a lowercase letter", id)
		}
	}
	return nil
}

// Git's login for one site must not go to another one, whatever an extension
// asks for.
func sameSite(server, git string) bool {
	if server == "" {
		return git == "{server}"
	}
	return git == server || ValidServer(git) && strings.Contains(git, ".") && strings.HasSuffix(server, "."+git)
}

const maxTokenCommand = 60

// ValidServer reports whether s is a lowercase host name with an optional port.
func ValidServer(s string) bool { return len(s) <= 255 && serverPattern.MatchString(s) }

func (v Account) validate() error {
	switch {
	case !oneLine(v.Title, 40):
		return errors.New("title: must be one line of at most 40 bytes")
	case v.Server != "" && !ValidServer(v.Server):
		return fmt.Errorf("server: %q must be a lowercase host name with an optional port", v.Server)
	case !strings.HasPrefix(v.WhoAmI.Path, "/") || strings.ContainsAny(v.WhoAmI.Path, "?#\\ \r\n"):
		return errors.New("whoami.path: must start with a slash and have no query")
	case !oneLine(v.WhoAmI.Name, 40):
		return errors.New("whoami.name: name the field that holds the account name")
	case v.Auth != "" && v.Auth != "bearer" && v.Auth != "token" && v.Auth != "private-token":
		return errors.New(`auth: must be "bearer", "token" or "private-token"`)
	case v.GitServer != "" && !sameSite(v.Server, v.GitServer):
		return errors.New(`gitServer: must be the server, or the end of its name such as "example.com" for "api.example.com". Use "{server}" if the user enters the server`)
	case v.TokenCommand != nil && (len(v.TokenCommand) == 0 || len(v.TokenCommand) > 12 || !programPattern.MatchString(v.TokenCommand[0])):
		return errors.New("tokenCommand: must be a program name without a path and at most 11 arguments")
	}
	for _, arg := range v.TokenCommand {
		if !oneLine(arg, maxTokenCommand) || strings.Contains(arg, " ") {
			return errors.New("tokenCommand: an argument can't be empty or have spaces")
		}
	}
	if len(strings.Join(v.TokenCommand, " ")) > maxTokenCommand {
		return fmt.Errorf("tokenCommand: must have at most %d bytes, so that the user sees all of it", maxTokenCommand)
	}
	return nil
}

// Digest changes when the extension asks for something else, so that an
// earlier approval no longer counts.
func (p Permissions) Digest() string {
	p.Hosts = slices.Clone(p.Hosts)
	slices.Sort(p.Hosts)
	p.Commands = slices.Clone(p.Commands)
	slices.Sort(p.Commands)
	return fmt.Sprintf("%x", sha256.Sum256(Data(p)))[:16]
}

// Describe lists what the user agrees to.
func (p Permissions) Describe() (list []string) {
	switch p.Documents {
	case "read":
		list = append(list, "Read open documents")
	case "edit":
		list = append(list, "Read and edit open documents")
	}
	if p.Project != "" {
		list = append(list, "Read files in this project")
	}
	if len(p.Commands) > 0 {
		var names []string
		for _, id := range slices.Sorted(slices.Values(p.Commands)) {
			names = append(names, QuackCommands[id])
		}
		list = append(list, "Run commands of Quack: "+strings.Join(names, ", "))
	}
	list = append(list, p.describePrograms()...)
	// One line for each site. Signing in asks which login to use, so
	// commands have their own lines.
	sites, commands, fromGit := []string{}, []string{}, false
	covered := make(map[string]bool)
	for _, id := range slices.Sorted(maps.Keys(p.Accounts)) {
		v := p.Accounts[id]
		where, does := v.Server, "Read "
		if where == "" {
			where = "a " + v.Title + " server"
		}
		if v.Write {
			does = "Read and change "
			covered[v.Server] = true
		}
		sites = append(sites, does+where+" with your login")
		if v.TokenCommand != nil {
			commands = append(commands, "Run “"+strings.Join(v.TokenCommand, " ")+"”")
		}
		fromGit = fromGit || v.GitServer != ""
	}
	for _, host := range p.Hosts {
		if !covered[host] {
			list = append(list, "Connect to "+host)
		}
	}
	list = append(append(list, sites...), commands...)
	if fromGit {
		list = append(list, "Use the login that Git has for the same site")
	}
	switch p.Git {
	case "read":
		list = append(list, "Read the names of branches and remotes")
	case "checkout":
		list = append(list, "Read, fetch and switch branches, and show the push review")
	}
	return list
}
