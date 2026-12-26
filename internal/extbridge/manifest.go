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
	API         int                `json:"api"`
	Main        string             `json:"main"`
	Commands    map[string]Command `json:"commands,omitempty"`
	Views       map[string]View    `json:"views,omitempty"`
	Permissions Permissions        `json:"permissions,omitempty"`
}

type Command struct {
	Title string `json:"title"`
}

// View is a list in the sidebar.
type View struct {
	Title          string `json:"title"`
	RefreshOnFocus bool   `json:"refreshOnFocus,omitempty"`
}

type Permissions struct {
	Documents string   `json:"documents,omitempty"` // read or edit
	Project   string   `json:"project,omitempty"`   // read
	Hosts     []string `json:"hosts,omitempty"`
	Git       string   `json:"git,omitempty"` // read or checkout

	Accounts map[string]Account `json:"accounts,omitempty"`
}

// Account describes how to sign in to a service. The host does all of it, so
// the extension never sees the token.
type Account struct {
	Title        string   `json:"title"`
	Server       string   `json:"server,omitempty"` // the user enters one if it is empty
	WhoAmI       WhoAmI   `json:"whoami"`
	Auth         string   `json:"auth,omitempty"` // bearer, token or private-token
	TokenCommand []string `json:"tokenCommand,omitempty"`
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
	return m, m.validate()
}

func oneLine(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= limit && !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f })
}

func (m *Manifest) validate() error {
	switch {
	case !idPattern.MatchString(m.ID) || len(m.ID) > 64:
		return fmt.Errorf("id: %q must look like \"publisher.name\", in lowercase", m.ID)
	case !oneLine(m.Name, 40):
		return errors.New("name: must be one line of at most 40 bytes")
	case !versionPattern.MatchString(m.Version):
		return fmt.Errorf("version: %q must look like \"1.0.0\"", m.Version)
	case m.API != API:
		return fmt.Errorf("api: this version of Quack supports %d, not %d", API, m.API)
	case !filepath.IsLocal(filepath.FromSlash(m.Main)) || !strings.HasSuffix(m.Main, ".ts"):
		return fmt.Errorf("main: %q must be a .ts file inside the extension", m.Main)
	case len(m.Commands)+len(m.Views) == 0:
		return errors.New("commands: declare a command or a view, since nothing else starts an extension")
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
	for id, c := range m.Commands {
		if !commandPattern.MatchString(id) {
			return fmt.Errorf("commands.%s: use letters, digits and dashes, starting with a lowercase letter", id)
		}
		if !oneLine(c.Title, 80) {
			return fmt.Errorf("commands.%s.title: must be one line of at most 80 bytes", id)
		}
	}
	for id, v := range m.Views {
		if !commandPattern.MatchString(id) {
			return fmt.Errorf("views.%s: use letters, digits and dashes, starting with a lowercase letter", id)
		}
		if !oneLine(v.Title, 40) {
			return fmt.Errorf("views.%s.title: must be one line of at most 40 bytes", id)
		}
	}
	for _, host := range m.Permissions.Hosts {
		if !hostPattern.MatchString(host) {
			return fmt.Errorf("permissions.hosts: %q must be a lowercase host name without a scheme, port or wildcard", host)
		}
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
	for _, host := range p.Hosts {
		list = append(list, "Connect to "+host)
	}
	if p.Git != "" {
		list = append(list, "Read the names of branches and remotes")
	}
	if p.Git == "checkout" {
		list = append(list, "Fetch and switch branches, and show the push review")
	}
	// The window cuts long lines, and nobody should agree to half a command.
	writes := false
	for _, id := range slices.Sorted(maps.Keys(p.Accounts)) {
		v := p.Accounts[id]
		writes = writes || v.Write
		if v.Server != "" {
			list = append(list, "Use your login on "+v.Server)
		} else {
			list = append(list, "Use your login on a "+v.Title+" server")
		}
		if v.TokenCommand != nil {
			list = append(list, "Run “"+strings.Join(v.TokenCommand, " ")+"”")
		}
	}
	if writes {
		list = append(list, "Send changes with your login, after you confirm each one")
	}
	return list
}
