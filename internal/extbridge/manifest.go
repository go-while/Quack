package extbridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	Title string `json:"title"`
}

type Permissions struct {
	Documents string   `json:"documents,omitempty"` // read or edit
	Project   string   `json:"project,omitempty"`   // read
	Hosts     []string `json:"hosts,omitempty"`
}

var (
	idPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)
	commandPattern = regexp.MustCompile(`^[a-z][a-zA-Z0-9-]*$`)
	hostPattern    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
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
	return list
}
