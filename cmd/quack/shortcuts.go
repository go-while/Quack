package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A shortcut is one stroke such as "Ctrl+Shift+P", or two with a space
// between them such as "Ctrl+K Ctrl+C".
const shortcutsFile = "shortcuts.json"

// Skip whatever text an Alt shortcut or the second stroke also types.
const anyText = "any text"

var gitCommands = []command{
	{name: "Git: Checkout Branch", id: checkoutBranch},
	{name: "Git: Toggle Branch Panel", id: toggleGraph},
	{name: "Git: Search History", id: searchCommits},
	{name: "Git: Merge Branch", id: mergeOther},
	{name: "Git: Rebase onto Branch", id: rebaseOnto},
	{name: "Git: Interactive Rebase", id: rebaseEdit},
	{name: "Git: Amend Last Commit", id: amendCommit},
	{name: "Git: Undo Last Commit", id: undoLastCommit},
	{name: "Git: Stash Changes", id: stashWork},
	{name: "Git: Stashes", id: listStashes},
}

// Every command that can have a shortcut. Names identify them in
// shortcuts.json. The keys here are the ones the editor itself handles.
var shortcutCommands = func() []command {
	list := []command{{"Command Palette", "P", ctrl | shift, existingKey}}
	list = append(list, commands...)
	list = append(list,
		command{"Next Tab", "Tab", ctrl, existingKey},
		command{"Previous Tab", "Tab", ctrl | shift, existingKey},
	)
	for _, n := range "123456789" {
		list = append(list, command{"Switch to Tab " + string(n), string(n), ctrl, tabNumber})
	}
	list = append(list,
		command{"Refresh Files", "R", ctrl, existingKey},
		command{"Review Unresolved Edits", "R", ctrl | shift, existingKey},
		command{"Zoom In", "=", ctrl, existingKey},
		command{"Zoom Out", "-", ctrl, existingKey},
		command{"Reset Zoom", "0", ctrl, existingKey},
		command{"Quit", "Q", ctrl, existingKey},
	)
	list = append(list, gitCommands...)
	list = append(list,
		command{name: "Git: Resolve Conflicts", id: resolveConflicts},
		command{"Merge: Use Current Version", "1", alt, mergeUseCurrent},
		command{"Merge: Use Incoming Version", "2", alt, mergeUseIncoming},
		command{"Merge: Use Both Versions", "3", alt, mergeUseBoth},
		command{name: "Toggle LSP", id: toggleLSP},
		command{name: "Toggle Semantic Highlighting", id: toggleSemantic},
	)
	for _, action := range symbolActions {
		c := action.command
		c.name = "LSP: " + c.name
		list = append(list, c)
	}
	return list
}()

// Second keys that the editor also handles.
var shortcutAliases = map[string]string{"Redo": "Ctrl+Y", "Delete Line": "Shift+Delete"}

func nativeShortcuts(c command) []string {
	if c.key == "" {
		return nil
	}
	list := []string{c.shortcut()}
	if s := shortcutAliases[c.name]; s != "" {
		list = append(list, s)
	}
	return list
}

var nativeCommands, commandIndex = func() (map[string]int, map[command]int) {
	keys, index := make(map[string]int), make(map[command]int)
	for i, c := range shortcutCommands {
		for _, s := range nativeShortcuts(c) {
			keys[s] = i
		}
		c.name = ""
		index[c] = i
	}
	return keys, index
}()

// The shortcuts in effect. Changes made in Settings come first, then the
// preset, then Quack's own, then what extensions suggest.
// A lower layer never takes a key from a higher one.
type keymap struct {
	preset   string
	commands []command         // shortcutCommands and those of extensions
	saved    map[string]string // from shortcuts.json, also for unknown commands
	custom   map[string]string // by command name, empty for no shortcut
	bound    [][]string        // by command
	keys     map[string]int
	starts   map[string]bool // first strokes of longer shortcuts
	changed  map[string]bool // the keys and first strokes set in Settings
}

func newKeymap(preset string, saved map[string]string, extra ...command) *keymap {
	list := slices.Concat(shortcutCommands, extra)
	custom := knownShortcuts(saved, list)
	m := &keymap{
		preset: preset, commands: list, saved: saved, custom: custom, bound: make([][]string, len(list)),
		keys: make(map[string]int), starts: make(map[string]bool), changed: make(map[string]bool),
	}
	for i, c := range list {
		if s, ok := custom[c.name]; ok && s != "" && m.add(i, s) {
			first, _, _ := strings.Cut(s, " ")
			m.changed[s], m.changed[first] = true, true
		}
	}
	p := presetShortcuts[preset]
	for i, c := range list {
		if _, ok := custom[c.name]; !ok {
			for _, s := range p[c.name] {
				m.add(i, s)
			}
		}
	}
	for i, c := range list {
		_, ok := custom[c.name]
		if _, set := p[c.name]; !ok && !set {
			for _, s := range nativeShortcuts(c) {
				m.add(i, s)
			}
		}
	}
	return m
}

// Give a command a shortcut, unless another one has it.
func (m *keymap) add(i int, s string) bool {
	first, _, long := strings.Cut(s, " ")
	if _, taken := m.keys[s]; taken || !long && m.starts[s] {
		return false
	}
	if _, taken := m.keys[first]; long && taken {
		return false
	}
	m.keys[s] = i
	m.starts[first] = m.starts[first] || long
	m.bound[i] = append(m.bound[i], s)
	return true
}

// Extensions come last. They get no key that Quack has by default either,
// since people expect that one to do nothing after they move it.
func (m *keymap) suggest(i int, s string) {
	first, _, _ := strings.Cut(s, " ")
	_, own := nativeCommands[first]
	if _, set := m.custom[m.commands[i].name]; s != "" && !own && !set {
		m.add(i, s)
	}
}

func (a *app) keymap() *keymap {
	if m := a.shortcuts; m == nil {
		a.shortcuts = a.newKeymap(nil)
	} else if m.preset != a.prefs.Shortcuts {
		a.shortcuts = a.newKeymap(m.saved)
	}
	return a.shortcuts
}

func (a *app) newKeymap(saved map[string]string) *keymap {
	var extra []command
	for _, c := range a.extensions.commands {
		if a.remote != nil {
			break
		}
		extra = append(extra, c.command)
	}
	m := newKeymap(a.prefs.Shortcuts, saved, extra...)
	for i := range extra {
		m.suggest(len(shortcutCommands)+i, a.extensions.commands[i].shortcut)
	}
	return m
}

func (e event) stroke() string {
	c := command{key: strings.ReplaceAll(e.key, " ", "")}
	if e.key == "Keypad Enter" {
		c.key = "Return"
	}
	if e.ctrl {
		c.mod |= ctrl
	}
	if e.alt {
		c.mod |= alt
	}
	if e.shift {
		c.mod |= shift
	}
	return c.shortcut()
}

var keyNames = []string{"Enter", "Escape", "Tab", "Space", "Backspace", "Delete", "Insert", "Home", "End", "PageUp", "PageDown", "Left", "Right", "Up", "Down"}

// Read a shortcut the way people write one by hand.
func parseShortcut(s string) (string, bool) {
	strokes := strings.Fields(s)
	if len(strokes) > 2 {
		return "", false
	}
	for i, stroke := range strokes {
		var e event
	modifiers:
		for {
			name, rest, ok := strings.Cut(stroke, "+")
			if !ok || rest == "" {
				break
			}
			switch strings.ToLower(name) {
			case "ctrl", "control", "cmd", "command":
				e.ctrl = true
			case "alt", "option":
				e.alt = true
			case "shift":
				e.shift = true
			default:
				break modifiers
			}
			stroke = rest
		}
		e.key = stroke
		if len(stroke) <= 3 {
			e.key = strings.ToUpper(stroke) // letters and function keys
		}
		for _, name := range keyNames {
			if strings.EqualFold(stroke, name) {
				e.key = name
			}
		}
		if strings.EqualFold(stroke, "Return") {
			e.key = "Enter"
		}
		if e.key == "" || i == 0 && !e.startsShortcut() {
			return "", false
		}
		strokes[i] = e.stroke()
	}
	return strings.Join(strokes, " "), true
}

// Leave typing and plain navigation alone.
func (e event) startsShortcut() bool {
	if e.key == "Escape" || e.altGr {
		return false
	}
	if e.ctrl || e.alt {
		return true
	}
	if len(e.key) > 1 && e.key[0] == 'F' && strings.Trim(e.key[1:], "0123456789") == "" {
		return true
	}
	switch e.key {
	case "Insert":
		return true
	case "Delete", "Backspace", "Return", "Keypad Enter", "Enter":
		return e.shift
	}
	return false
}

// Keys that Vim and Emacs handle before any shortcut that isn't your own.
func modeClaims(mode, stroke string) bool {
	switch mode {
	case vimMode:
		return slices.Contains([]string{"Ctrl+R", "Ctrl+F", "Ctrl+B", "Ctrl+D", "Ctrl+U", "Ctrl+["}, stroke)
	case emacsMode:
		key, ok := strings.CutPrefix(stroke, "Ctrl+")
		if ok && (key == "Space" || len(key) == 1 && strings.Contains("ABDEFGHKNPRSVWXY/-_", key)) {
			return true
		}
		key, ok = strings.CutPrefix(stroke, "Alt+")
		key = strings.TrimPrefix(key, "Shift+")
		if key == "," || key == "." {
			return ok
		}
		return ok && !strings.Contains(stroke, "Shift+") && (key == "Backspace" || len(key) == 1 && strings.Contains("BDFVWXY", key))
	}
	return false
}

// The shortcuts of a command that work in this keyboard mode.
func (a *app) shortcutsFor(i int) []string {
	m, mode := a.keymap(), a.prefs.KeyboardMode
	c := m.commands[i]
	if _, ok := m.custom[c.name]; ok {
		return m.bound[i]
	}
	if c.key != "" {
		if s := profileShortcuts[mode][c.shortcut()]; s != "" {
			return []string{s}
		}
	}
	var list []string
	for _, s := range m.bound[i] {
		first, _, _ := strings.Cut(s, " ")
		if !modeClaims(mode, first) {
			list = append(list, s)
		}
	}
	return list
}

func (a *app) commandShortcut(c command) string {
	c.name = ""
	i, ok := commandIndex[c]
	if c.id >= extensionCommands {
		i = len(shortcutCommands) + int(c.id-extensionCommands)
		ok = i < len(a.keymap().commands)
	}
	if !ok {
		return a.shortcutLabel(c.shortcut())
	}
	if list := a.shortcutsFor(i); len(list) > 0 {
		return list[0]
	}
	return ""
}

// Hints name an action by Quack's own key. Show the one in effect.
func (a *app) shortcutLabel(key string) string {
	i, ok := nativeCommands[key]
	if !ok || shortcutCommands[i].id == keepTab { // Ctrl+Enter also confirms
		return profileShortcut(a.prefs.KeyboardMode, key)
	}
	return a.commandShortcut(shortcutCommands[i])
}

// The key that reloads files, or the command to run without one.
func (a *app) refreshHint() string {
	if s := a.shortcutLabel("Ctrl+R"); s != "" {
		return s
	}
	return "Run Refresh Files"
}

func (a *app) popupOrDialog() bool {
	return a.session == nil || a.welcome != nil || a.settings != nil || a.picker != nil || a.naming != nil ||
		a.treeMenu != nil || a.status.menu != 0 || a.dialog != ""
}

// The sidebar and its search only run commands that don't need the editor.
func (a *app) sidebarCommand(id commandID) bool {
	switch id {
	case newTab, nextResult, prevResult, reopenTab, revealFile, replaceSelection, replaceProject, findHex, toggleGitView, nextChangedFile, prevChangedFile, pickKeyboardMode:
		return true
	case nextChange, prevChange:
		return a.sidebarFocused() && (a.gitView != nil || a.revision != nil)
	}
	return false
}

// Whether a shortcut for the command means anything where the focus is.
// Fields and dialogs keep their own keys for everything else.
func (a *app) shortcutApplies(c command) bool {
	// A question has letters of its own, and one of them discards edits.
	if a.welcome != nil || a.confirming() || a.dialog == "conflict" {
		return false
	}
	if c.id == existingKey {
		return true
	}
	if a.popupOrDialog() {
		return false
	}
	code := a.focus == "code"
	if !code && !a.searchFocused() && a.focus != extensionFocus && !a.sidebarFocused() {
		return false
	}
	switch c.id {
	case mergeUseCurrent, mergeUseIncoming, mergeUseBoth:
		return code && a.syncUI.editor != nil
	case lspDefinition, lspTypeDefinition, lspImplementation, lspReferences, lspRename:
		return code && a.prefs.EnableLSP && a.lspAvailable()
	case keepTab:
		if a.syncUI.editor != nil {
			return false // the same key resolves the merge
		}
	case tabNumber:
		return true
	}
	if c.key != "" {
		return code || a.sidebarCommand(c.id)
	}
	return a.offers(c) && (code || c.available(nil))
}

type keyMatch uint8

const (
	keyUnbound keyMatch = iota
	keyBound            // the event is now the one the editor handles
	keyRuns             // a command without a key of its own
	keyTaken            // waiting for the next stroke, or no longer a shortcut
)

// Turn a stroke into the key its command has always had, so that every pane
// and dialog keeps its own handling of it. With mine set, leave keys from a
// preset for later, since Vim and Emacs come before those.
func (a *app) resolveKey(e *event, mine bool) (keyMatch, command) {
	var c command
	if modifierKey(e.key) || e.altGr || a.welcome != nil {
		return keyUnbound, c
	}
	m, stroke := a.keymap(), e.stroke()
	first := a.keys.stroke
	a.keys.stroke = ""
	if first != "" {
		if e.repeat { // still held, perhaps without its modifier
			a.keys.stroke = first
			return keyTaken, c
		}
		a.notice = ""
		if e.key == "Escape" {
			return keyTaken, c
		}
		i, ok := m.keys[first+" "+stroke]
		if !ok && first == "Ctrl+X" && a.prefs.KeyboardMode == emacsMode {
			a.syncKeyboard()
			a.keys.emacs.prefix = true
			return keyUnbound, c
		}
		if !ok {
			a.message(first + " " + stroke + " is not a shortcut")
			return keyTaken, c
		}
		c = m.commands[i]
		if !a.shortcutApplies(c) {
			a.message(c.name + " isn't available here")
			return keyTaken, c
		}
	} else {
		if mine && !m.changed[stroke] {
			return keyUnbound, c
		}
		if m.starts[stroke] {
			if a.popupOrDialog() || a.focus != "code" && a.form() != nil {
				return keyUnbound, c
			}
			a.keys.stroke = stroke
			a.message(stroke + " …")
			return keyTaken, c
		}
		i, ok := m.keys[stroke]
		if ok {
			c = m.commands[i]
		}
		native, usual := nativeCommands[stroke]
		if !ok || !a.shortcutApplies(c) {
			// The command that had this key moved away. Fields may still use it.
			field := a.form() != nil && e.ctrl && len(e.key) == 1 && strings.Contains("ACVXYZ", e.key)
			if usual && (!ok || native != i) && !a.popupOrDialog() && !field &&
				a.shortcutApplies(shortcutCommands[native]) {
				return keyTaken, c
			}
			return keyUnbound, c
		}
		if usual && native == i {
			if mine {
				return keyBound, c // ahead of Vim and Emacs
			}
			return keyUnbound, c
		}
	}
	if c.key == "" {
		return keyRuns, c
	}
	kind := e.kind
	*e = c.event()
	e.kind = kind
	return keyBound, c
}

// Read shortcuts.json. Skip entries that make no sense, but keep them there.
func (a *app) loadShortcuts() error {
	var saved map[string]string
	if err := readConfig(shortcutsFile, &saved); err != nil {
		return err
	}
	a.shortcuts = a.newKeymap(saved)
	return nil
}

func knownShortcuts(saved map[string]string, list []command) map[string]string {
	custom := make(map[string]string)
	for _, c := range list {
		if s, ok := saved[c.name]; ok {
			if s, ok = parseShortcut(s); ok {
				custom[c.name] = s
			}
		}
	}
	return custom
}

// Write only what changed, so shortcuts set in another window stay.
func (a *app) saveShortcuts(change func(map[string]string)) error {
	saved := make(map[string]string)
	path, err := configFile(shortcutsFile)
	if err != nil {
		return err
	}
	if err = readConfig(shortcutsFile, &saved); err != nil {
		var syntax *json.SyntaxError
		var kind *json.UnmarshalTypeError
		if !errors.As(err, &syntax) && !errors.As(err, &kind) {
			return err
		}
		// Keep a hand edit with a typo, so it can be repaired.
		if err = os.Rename(path, path+".bad"); err != nil {
			return err
		}
		saved = nil
	}
	if saved == nil {
		saved = make(map[string]string)
	}
	change(saved)
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	err = atomicWrite(path, 0600, func(w io.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(saved)
	}, nil)
	if err == nil {
		a.shortcuts = a.newKeymap(saved)
	}
	return err
}

// The other commands that would lose their shortcut to this one.
func (m *keymap) conflicts(i int, s string) []int {
	var list []int
	first, _, long := strings.Cut(s, " ")
	for j, bound := range m.bound {
		if j != i && slices.ContainsFunc(bound, func(b string) bool {
			return b == s || long && b == first || !long && strings.HasPrefix(b, s+" ")
		}) {
			list = append(list, j)
		}
	}
	return list
}

func (a *app) setShortcut(i int, s string) error {
	return a.saveShortcuts(func(saved map[string]string) {
		m := a.newKeymap(saved) // another window may have saved
		if s != "" {
			for _, j := range m.conflicts(i, s) {
				if name := m.commands[j].name; m.custom[name] != "" {
					saved[name] = ""
				}
			}
		}
		saved[m.commands[i].name] = s
	})
}

func (a *app) resetShortcut(i int) error {
	name := a.keymap().commands[i].name
	return a.saveShortcuts(func(saved map[string]string) { delete(saved, name) })
}
