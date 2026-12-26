package extbridge

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// QuackCommands are the commands of Quack that an extension can run, with
// their names in the palette. They change nothing outside of the project's
// open documents, except for saving them. None of them deletes or discards
// something, uses the clipboard, pushes or quits.
var QuackCommands = map[string]string{
	"addCursorAbove":       "Add Cursor Above",
	"addCursorBelow":       "Add Cursor Below",
	"deleteLine":           "Delete Line",
	"duplicateLineDown":    "Duplicate Line Down",
	"duplicateLineUp":      "Duplicate Line Up",
	"expandSelection":      "Expand Selection",
	"find":                 "Find in File",
	"findInProject":        "Find in Project",
	"findNext":             "Find Next",
	"findPrevious":         "Find Previous",
	"goBack":               "Go Back",
	"goForward":            "Go Forward",
	"goToLastEdit":         "Jump to Last Edit",
	"goToLine":             "Go to Line, Column or Percentage",
	"goToMatchingBracket":  "Jump to Matching Bracket",
	"goToSymbol":           "Go to Symbol",
	"indentWithSpaces":     "Convert Indentation to Spaces",
	"indentWithTabs":       "Convert Indentation to Tabs",
	"insertLineAbove":      "Insert Line Above",
	"insertLineBelow":      "Insert Line Below",
	"joinLines":            "Join Lines",
	"lastTab":              "Switch to Last Used Tab",
	"lowercase":            "Convert to Lowercase",
	"moveLineDown":         "Move Line Down",
	"moveLineUp":           "Move Line Up",
	"newTab":               "New Tab",
	"nextChangedFile":      "Next Changed File in Git",
	"nextGitChange":        "Next Git Change",
	"nextTab":              "Next Tab",
	"previousChangedFile":  "Previous Changed File in Git",
	"previousGitChange":    "Previous Git Change",
	"previousTab":          "Previous Tab",
	"quickOpen":            "Quick Open",
	"redo":                 "Redo",
	"reopenTab":            "Reopen Closed Tab",
	"replace":              "Replace in File",
	"revealFile":           "Reveal Active File in Tree",
	"save":                 "Save File",
	"saveAll":              "Save All",
	"selectAll":            "Select All",
	"selectAllOccurrences": "Select All Occurrences",
	"selectBrackets":       "Select Inside Brackets",
	"selectLine":           "Select Line",
	"selectNextOccurrence": "Select Next Occurrence",
	"shrinkSelection":      "Shrink Selection",
	"sortLinesAscending":   "Sort Lines Ascending",
	"sortLinesDescending":  "Sort Lines Descending",
	"splitSelection":       "Split Selection into Cursors",
	"switchTest":           "Switch Between Source and Test",
	"toggleBranchPanel":    "Git: Toggle Branch Panel",
	"toggleComment":        "Toggle Line Comment",
	"toggleFileBlame":      "Toggle File Blame",
	"toggleGitView":        "Toggle Git Changes in Tree",
	"toggleLineBlame":      "Toggle Current Line Blame",
	"toggleProblems":       "Toggle Problems Panel",
	"toggleWordWrap":       "Toggle Word Wrap",
	"trimWhitespace":       "Trim Trailing Whitespace",
	"undo":                 "Undo",
	"uppercase":            "Convert to Uppercase",
}

// CheckCommand returns why an extension can't run a command of Quack.
func (p Permissions) CheckCommand(id string) error {
	if QuackCommands[id] == "" {
		return Errorf(InvalidArgument, fmt.Sprintf("Quack has no command %q for extensions. Use one of: %s", id, strings.Join(slices.Sorted(maps.Keys(QuackCommands)), ", ")))
	}
	if !slices.Contains(p.Commands, id) {
		return Errorf(PermissionDenied, fmt.Sprintf("Add %q to permissions.commands in quack.json", id))
	}
	return nil
}

type RunQuack struct {
	Run     uint64 `json:"run"`
	Command string `json:"command"`
}

// Select sets the selection in the current document. The first is the main one.
type Select struct {
	Run        uint64  `json:"run"`
	Selections []Range `json:"selections"`
}

const MaxSelections = 1000

// A shortcut that an extension suggests can't replace a key that moves or
// types, and has one spelling. A second stroke is optional.
const (
	letterKey   = `(Ctrl\+(Alt\+)?|Alt\+)(Shift\+)?[A-Z0-9]`
	functionKey = `(Ctrl\+)?(Alt\+)?(Shift\+)?F([1-9]|1[0-2])`
)

var shortcutPattern = regexp.MustCompile(`^(` + letterKey + `|` + functionKey + `)( ((Ctrl\+)?(Alt\+)?(Shift\+)?[A-Z0-9]))?$`)

func checkShortcut(s string) error {
	if s != "" && !shortcutPattern.MatchString(s) {
		return fmt.Errorf(`shortcut: %q must look like "Ctrl+Alt+K", "Alt+Shift+F9" or "Ctrl+Alt+K S", in this order, with letters, digits and function keys`, s)
	}
	return nil
}
