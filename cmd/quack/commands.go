package main

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type commandID int

const (
	existingKey commandID = iota
	selectLines
	deleteLines
	joinLines
	moveUp
	moveDown
	duplicateUp
	duplicateDown
	sortAscending
	sortDescending
	uppercase
	lowercase
	removeCursor
	matchBracket
	copyLocation
	nextChange
	prevChange
	nextFind
	prevFind
	nextResult
	prevResult
	keepTab
	revealFile
	reopenTab
	goBack
	goForward
	tabNumber
	openCopied
	swapEnds
	insertAbove
	insertBelow
	addAbove
	addBelow
	pasteLines
	nextMatchingFile
	prevMatchingFile
	copyMatches
	toggleChange
	nextChangedFile
	prevChangedFile
	newFile
	newFolder
	openFolder
	copyPath
	closeSaved
	trimSpaces
	splitSelection
	selectBrackets
	lastEdit
	unsavedTabs
	changedFiles
	pickGitFile
	copyOriginal
	skipMatch
	replaceSelection
	replaceProject
	pickerChoice
	pickerHeading
	findHex
	restoreHead
	restoreIndex
	compareSave
	compareFile
	compareTab
	closeCompare
	refreshCompare
	recordMacro
	stopMacro
	playMacro
	saveMacro
	pickMacro
	insertSnippet
	goSymbol
	matchCase
	wholeWord
	regularExpression
	filterIn
	filterOut
	copyToFile
	moveToFile
	recentCommands
	toggleLastTab
	pinTab
	jumpHistory
	switchTest
	completeWord
	allMatches
	growSelection
	shrinkSelection
	undoMovement
	subLeft
	subRight
	subSelectLeft
	subSelectRight
	toTabs
	toSpaces
	toggleLSP
	lspDefinition
	lspTypeDefinition
	lspImplementation
	lspReferences
	lspRename
	toggleSemantic
	toggleGitView
	toggleLineBlame
	toggleFileBlame
	pickKeyboardMode
	toggleWordWrap
	defaultWordWrap
	switchProject
	openNewWindow
	checkoutBranch
	pickEncoding
	toggleGraph
	searchCommits
	mergeOther
	rebaseOnto
	rebaseEdit
	amendCommit
	undoLastCommit
	stashWork
	listStashes
	newTab
	toggleProblems
	resolveConflicts
	mergeUseCurrent // in the order of mergeAction
	mergeUseIncoming
	mergeUseBoth
	mergePrevious
	mergeNext
	mergeSave
	mergeResolve
	mergeUndo
	loadExtension
	installExtension
	finishInstall
	manageExtensions
	reloadExtensions
	cancelExtensions
	changePrograms
)

type modifiers uint8

const (
	ctrl modifiers = 1 << iota
	shift
	alt
)

type command struct {
	name, key string
	mod       modifiers
	id        commandID
}

const switchProjectLabel = "Switch Project"

// Entries without a key are palette-only. Existing shortcuts are routed
// through key so they retain the same dialog, focus and binary-file rules.
var commands = []command{
	{"New Tab", "N", ctrl, newTab},
	{"New File", "", 0, newFile},
	{"New Folder", "", 0, newFolder},
	{"New Window", "", 0, openNewWindow},
	{switchProjectLabel, "", 0, switchProject},
	{"Quick Open", "P", ctrl, existingKey},
	{"Find in File", "F", ctrl, existingKey},
	{"Find in Project", "F", ctrl | shift, existingKey},
	{"Replace in Project", "H", ctrl | shift, replaceProject},
	{"Replace All in Selection", "R", ctrl | alt, replaceSelection},
	{"Find Hex Bytes", "F", ctrl | alt, findHex},
	{"Skip Occurrence", "D", ctrl | shift, skipMatch},
	{"Replace in File", "H", ctrl, existingKey},
	{"Go to Line, Column or Percentage", "G", ctrl, existingKey},
	{"Jump to Last Edit", "Backspace", ctrl | shift, lastEdit},
	{"Show Unsaved Tabs", "", 0, unsavedTabs},
	{"Open Git Changed File", "", 0, changedFiles},
	{"Toggle Git Changes in Tree", "G", ctrl | shift, toggleGitView},
	{"Toggle Current Line Blame", "", 0, toggleLineBlame},
	{"Toggle File Blame", "", 0, toggleFileBlame},
	{"Copy Original Git Lines", "", 0, copyOriginal},
	{"Go Back", "Left", alt, goBack},
	{"Go Forward", "Right", alt, goForward},
	{"Reopen Closed Tab", "T", ctrl | shift, reopenTab},
	{"Reveal Active File in Tree", "E", ctrl | shift, revealFile},
	{"Keep Preview Open", "Return", ctrl, keepTab},
	{"Open Containing Folder", "", 0, openFolder},
	{"Copy Absolute Path", "", 0, copyPath},
	{"Open Copied Location", "", 0, openCopied},
	{"Insert Line Above", "", 0, insertAbove},
	{"Insert Line Below", "", 0, insertBelow},
	{"Add Cursor Above", "Up", ctrl | alt, addAbove},
	{"Add Cursor Below", "Down", ctrl | alt, addBelow},
	{"Paste One Line per Cursor", "", 0, pasteLines},
	{"Swap Selection Ends", "", 0, swapEnds},
	{"Copy File Location", "C", ctrl | shift, copyLocation},
	{"Jump to Matching Bracket", "\\", ctrl | shift, matchBracket},
	{"Copy", "C", ctrl, existingKey},
	{"Cut", "X", ctrl, existingKey},
	{"Undo", "Z", ctrl, existingKey},
	{"Redo", "Z", ctrl | shift, existingKey},
	{"Select All", "A", ctrl, existingKey},
	{"Toggle Word Wrap", "Z", alt, toggleWordWrap},
	{"Use Default Word Wrap", "", 0, defaultWordWrap},
	{"Toggle Line Comment", "/", ctrl, existingKey},
	{"Select Next Occurrence", "D", ctrl, existingKey},
	{"Paste and Indent", "V", ctrl, existingKey},
	{"Paste Without Reindenting", "V", ctrl | shift, existingKey},
	{"Trim Trailing Whitespace", "", 0, trimSpaces},
	{"Split Selection into Cursors", "L", ctrl | shift, splitSelection},
	{"Select Inside Brackets", "", 0, selectBrackets},
	{"Select Line", "L", ctrl, selectLines},
	{"Delete Line", "K", ctrl | shift, deleteLines},
	{"Join Lines", "J", ctrl, joinLines},
	{"Move Line Up", "Up", alt, moveUp},
	{"Move Line Down", "Down", alt, moveDown},
	{"Duplicate Line Down", "Down", alt | shift, duplicateDown},
	{"Duplicate Line Up", "Up", alt | shift, duplicateUp},
	{"Remove Last Cursor", "U", ctrl, removeCursor},
	{"Sort Lines Ascending", "", 0, sortAscending},
	{"Sort Lines Descending", "", 0, sortDescending},
	{"Convert to Uppercase", "", 0, uppercase},
	{"Convert to Lowercase", "", 0, lowercase},
	{"Find Next", "F3", 0, nextFind},
	{"Find Previous", "F3", shift, prevFind},
	{"Next Project Result", "F4", 0, nextResult},
	{"Previous Project Result", "F4", shift, prevResult},
	{"Next Matching File", "", 0, nextMatchingFile},
	{"Previous Matching File", "", 0, prevMatchingFile},
	{"Copy Matching Paths", "", 0, copyMatches},
	{"Toggle Current Git Change", "", 0, toggleChange},
	{"Next Changed File in Git", "F8", 0, nextChangedFile},
	{"Previous Changed File in Git", "F8", shift, prevChangedFile},
	{"Next Git Change", "F7", 0, nextChange},
	{"Previous Git Change", "F7", shift, prevChange},
	{"Save File", "S", ctrl, existingKey},
	{"Save All", "S", ctrl | shift, existingKey},
	{"Close Other Saved Tabs", "", 0, closeSaved},
	{"Close Tab", "W", ctrl, existingKey},
	{"Open Settings", ",", ctrl, existingKey},
	{"Keyboard Mode", "M", ctrl | shift, pickKeyboardMode},
	{"Select All Occurrences", "D", ctrl | alt, allMatches},
	{"Expand Selection", "Right", alt | shift, growSelection},
	{"Shrink Selection", "Left", alt | shift, shrinkSelection},
	{"Undo Cursor Movement", "U", ctrl | shift, undoMovement},
	{"Move to Previous Subword", "Left", ctrl | alt, subLeft},
	{"Move to Next Subword", "Right", ctrl | alt, subRight},
	{"Select to Previous Subword", "Left", ctrl | alt | shift, subSelectLeft},
	{"Select to Next Subword", "Right", ctrl | alt | shift, subSelectRight},
	{"Convert Indentation to Tabs", "", 0, toTabs},
	{"Convert Indentation to Spaces", "", 0, toSpaces},
	{"Change File Encoding", "", 0, pickEncoding},
	{"Recent Commands", "", 0, recentCommands},
	{"Switch to Last Used Tab", "Q", alt, toggleLastTab},
	{"Pin or Unpin Tab", "", 0, pinTab},
	{"Search Jump History", "", 0, jumpHistory},
	{"Switch Between Source and Test", "", 0, switchTest},
	{"Complete Nearby Word", "Space", ctrl, completeWord},
	{"Copy Selection to New File", "", 0, copyToFile},
	{"Move Selection to New File", "", 0, moveToFile},
	{"Toggle Match Case", "", 0, matchCase},
	{"Toggle Whole Word", "", 0, wholeWord},
	{"Toggle Regular Expressions in Project Search", "", 0, regularExpression},
	{"Filter Lines Containing", "", 0, filterIn},
	{"Filter Lines Excluding", "", 0, filterOut},
	{"Go to Symbol", "", 0, goSymbol},
	{"Toggle Problems Panel", "", 0, toggleProblems},
	{"Insert Snippet", "", 0, insertSnippet},
	{"Start Recording Macro", "", 0, recordMacro},
	{"Stop Recording Macro", "", 0, stopMacro},
	{"Replay Macro", "", 0, playMacro},
	{"Save Macro", "", 0, saveMacro},
	{"Run Saved Macro", "", 0, pickMacro},
	{"Compare with Last Save", "", 0, compareSave},
	{"Compare with File", "", 0, compareFile},
	{"Compare with Tab", "", 0, compareTab},
	{"Close Comparison", "", 0, closeCompare},
	{"Refresh Comparison", "", 0, refreshCompare},
	{"Restore from Last Commit", "", 0, restoreHead},
	{"Restore from Staged", "", 0, restoreIndex},
}

func (c command) event() event {
	return event{key: c.key, ctrl: c.mod&ctrl != 0, alt: c.mod&alt != 0, shift: c.mod&shift != 0}
}

func (c command) available(d *document) bool {
	if c.id >= loadExtension {
		return true
	}
	if c.id == newTab || c.id == replaceProject || c.id == switchProject || c.id == openNewWindow || c.id == checkoutBranch || c.id == toggleGraph || c.id == searchCommits || c.id == mergeOther || c.id == rebaseOnto || c.id == rebaseEdit || c.id == amendCommit || c.id == undoLastCommit || c.id == stashWork || c.id == listStashes {
		return true
	}
	if c.id == toggleWordWrap || c.id == defaultWordWrap {
		return !d.binary()
	}
	if d != nil && d.readOnly {
		switch c.id {
		case existingKey:
			switch c.key {
			case "C", "A", "F", "G", "P", "W", "Tab", "Q", ",":
				return true
			}
			return false
		case nextChangedFile, prevChangedFile, nextChange, prevChange, nextFind, prevFind, matchCase, wholeWord, regularExpression, copyPath, copyLocation, swapEnds, growSelection, shrinkSelection, allMatches, toggleGitView, tabNumber, toggleLastTab, pickKeyboardMode:
			return true
		default:
			return false
		}
	}
	switch c.id {
	case findHex:
		return d.binary()
	case existingKey:
		switch c.key {
		case "P", ",", "R", "W":
			return true
		case "F":
			return d != nil || c.mod&shift != 0
		case "H", "/", "D", "V", "X":
			return d != nil && !d.binary()
		}
		return d != nil
	case toggleLSP, toggleSemantic, matchCase, wholeWord, regularExpression, recentCommands, toggleLastTab, jumpHistory, lastEdit, unsavedTabs, changedFiles, pickGitFile, reopenTab, goBack, goForward, nextResult, prevResult, tabNumber, openCopied,
		newFile, newFolder, nextMatchingFile, prevMatchingFile, copyMatches, nextChangedFile, prevChangedFile, toggleGitView, pickKeyboardMode:
		return true
	case pinTab, nextFind, prevFind, keepTab, revealFile, copyLocation, swapEnds, openFolder, copyPath, closeSaved:
		return d != nil
	default:
		return d != nil && !d.binary()
	}
}

func (a *app) commandKey(e event) bool {
	if a.prefs.EnableLSP && a.focus == "code" && (e.key == "F12" || e.key == "F2" && e.ctrl) && a.lspAvailable() {
		for _, action := range symbolActions {
			k := action.event()
			if e.key == k.key && e.ctrl == k.ctrl && e.alt == k.alt && e.shift == k.shift {
				a.askLSP(action.id)
				return true
			}
		}
	}
	if e.ctrl && e.shift && !e.alt && e.key == "P" {
		a.openCommands()
		return true
	}
	if e.ctrl && !e.alt && !e.shift && isTabNumber(e.key) {
		// SDL on X11 can also send the digit as text after switching tabs.
		a.suppressText = true
		a.switchTab(int(e.key[0] - '1'))
		return true
	}
	// Shift+Delete is a second binding for Delete Line.
	if a.focus == "code" && e.key == "Delete" && e.shift && !e.ctrl && !e.alt && !a.doc().binary() {
		e.key, e.ctrl = "K", true
	}
	if !e.ctrl && !e.alt && e.key != "F3" && e.key != "F4" && e.key != "F7" && e.key != "F8" {
		return false
	}
	if e.key == "Keypad Enter" {
		e.key = "Return"
	}
	for _, c := range commands {
		if c.id == existingKey || c.key == "" || c.key != e.key {
			continue
		}
		b := c.event()
		if a.searchFocused() || a.focus == extensionFocus || a.sidebarFocused() {
			if !a.sidebarCommand(c.id) {
				continue
			}
		}
		if e.ctrl == b.ctrl && e.shift == b.shift && e.alt == b.alt && c.available(a.doc()) {
			a.runCommand(c)
			if c.id == toggleLastTab || c.id == completeWord || c.id == pickKeyboardMode {
				a.keys.skipText = e.key
			}
			return true
		}
	}
	return false
}

func isTabNumber(key string) bool { return len(key) == 1 && key[0] >= '1' && key[0] <= '9' }

func (a *app) runCommand(c command) {
	if m := a.syncUI.editor; m != nil && c.id >= mergeUseCurrent && c.id <= mergeUndo {
		a.runMergeAction(m, mergeAction(c.id-mergeUseCurrent), -1)
		return
	}
	if c.id == resolveConflicts {
		a.whenSynced(func() { a.recoverMenu(a.syncUI.snap) })
		return
	}
	if a.runExtensionCommand(c) {
		return
	}
	d := a.doc()
	if !c.available(d) {
		return
	}
	if t := a.current(); t != nil && t.Untitled && (c.id == revealFile || c.id == openFolder || c.id == copyPath) {
		if t.diff != nil {
			a.message("This tab is a comparison, not a file")
			return
		}
		a.message("Save this tab to a file first")
		return
	}
	switch c.id {
	case newTab:
		a.newUntitled()
	case switchProject:
		a.closeProject = true
	case openNewWindow:
		a.newWindow = true
	case checkoutBranch:
		a.pickBranch()
	case toggleGraph:
		a.toggleBranchPanel()
	case mergeOther:
		a.withSnapshot(a.pickMerge)
	case rebaseOnto:
		a.withSnapshot(a.pickRebase)
	case rebaseEdit:
		a.withSnapshot(a.rebaseRecent)
	case amendCommit:
		a.startAmend()
	case undoLastCommit:
		a.withSnapshot(a.undoCommit)
	case stashWork:
		a.withSnapshot(a.stashChanges)
	case listStashes:
		a.withSnapshot(a.pickStash)
	case searchCommits:
		a.openHistorySearch()
	case toggleProblems:
		a.toggleProblems()
	case toggleWordWrap, defaultWordWrap:
		a.setWrap(a.wrapPath(), c.id == defaultWordWrap)
	case pickKeyboardMode:
		a.choices(keyboardPicker, keyboardModes[:], func(i int) {
			p := a.prefs
			p.KeyboardMode = keyboardModes[i]
			if p.KeyboardMode != a.prefs.KeyboardMode {
				a.applyPreferences(p)
			}
		})
		a.picker.choiceIcons = keyboardModeIcons
		a.picker.selected = max(0, slices.Index(keyboardModes[:], a.prefs.KeyboardMode))
	case pickEncoding:
		a.pickEncoding()
	case toggleLineBlame, toggleFileBlame:
		p := a.prefs
		if c.id == toggleLineBlame {
			p.LineBlame = !p.LineBlame
		} else {
			p.FileBlame = !p.FileBlame
		}
		a.applyPreferences(p)
		if (p.LineBlame || p.FileBlame) && d != nil && d.root.len() > maxDiffBytes {
			a.message("Git blame supports text files up to 32 MiB")
		}
	case toggleSemantic:
		p := a.prefs
		p.SemanticHighlighting = !p.SemanticHighlighting
		a.applyPreferences(p)
		if p.SemanticHighlighting {
			a.message("Semantic highlighting enabled")
		} else {
			a.message("Semantic highlighting disabled")
		}
	case toggleLSP:
		p := a.prefs
		p.EnableLSP = !p.EnableLSP
		if p.EnableLSP {
			a.message("LSP enabled")
		} else {
			a.message("LSP disabled")
		}
		a.applyPreferences(p)
	case lspDefinition, lspTypeDefinition, lspImplementation, lspReferences, lspRename:
		a.askLSP(c.id)
	case existingKey:
		a.shortcutAction(c.event())
	case allMatches:
		a.allOccurrences()
	case growSelection:
		a.expandSelection()
	case shrinkSelection, undoMovement:
		if a.restoreSelection() {
			a.reveal()
		} else {
			a.message("No previous selection")
		}
	case subLeft, subRight, subSelectLeft, subSelectRight:
		d.rememberSelection()
		for i, cursor := range d.carets {
			cursor.Head = d.root.subword(cursor.Head, c.id == subRight || c.id == subSelectRight)
			if c.id == subLeft || c.id == subRight {
				cursor.Anchor = cursor.Head
			}
			d.carets[i] = cursor
		}
		a.reveal()
	case recentCommands:
		a.recentCommands()
	case toggleLastTab:
		a.lastUsedTab()
	case pinTab:
		a.pinTab(a.current())
	case jumpHistory:
		a.pickJump()
	case switchTest:
		a.switchTest()
	case completeWord:
		a.completeWord()
	case copyToFile, moveToFile:
		a.selectionToFile(c.id == moveToFile)
	case matchCase, wholeWord, regularExpression:
		a.toggleSearch(c.id)
	case filterIn, filterOut:
		a.askText(c.name, a.querySelection(), func(q string) { a.filterLines(q, c.id == filterOut) })
	case goSymbol:
		a.clearSearch()
		a.quick = true
		a.search.set("@")
		a.focus = "search"
		a.scheduleSearch()
	case insertSnippet:
		a.insertSnippet()
	case recordMacro:
		a.recordMacro()
	case stopMacro:
		a.stopMacro()
	case playMacro:
		a.playMacro(a.macros.steps)
	case saveMacro:
		a.saveMacro()
	case pickMacro:
		a.pickMacro()
	case compareSave:
		a.startCompare(compareSpec{kind: compareSave})
	case compareTab:
		a.compareTab()
	case compareFile:
		a.clearSearch()
		a.quick, a.quickCompare, a.focus = true, true, "search"
		a.scheduleSearch()
	case closeCompare:
		a.endComparison()
	case refreshCompare:
		a.startCompare(a.lastComparison)
	case restoreHead, restoreIndex:
		a.restoreChange(c.id == restoreIndex)
	case tabNumber:
		n, _ := strconv.Atoi(c.key)
		a.switchTab(n - 1)
	case keepTab:
		a.keepPreview()
	case revealFile:
		a.revealFile()
	case reopenTab:
		a.reopenTab()
	case lastEdit:
		from := a.location()
		if p := a.nav.lastEdit; p.name != "" && a.restoreLocation(p, false) {
			a.remember(from)
		} else {
			a.message("No last edit available")
		}
	case unsavedTabs, changedFiles:
		a.openFilePicker(c.id)
	case pickGitFile:
		a.openGitEntry(c.name)
	case copyOriginal:
		text := a.originalLines()
		if text == "" {
			a.message("No original Git lines here")
		} else {
			a.copyWithNotice(text, "Original lines copied", "original lines")
		}
	case goBack, goForward:
		a.travel(c.id == goForward)
	case skipMatch:
		a.selectOccurrence(true)
	case replaceProject:
		a.openProjectReplace()
	case replaceSelection:
		if len(d.carets) != 1 || d.main().empty() {
			a.message("Select one block of text to replace in")
			return
		}
		a.prompt("replace")
		a.kept = nil
		a.finder.selection = true
		a.field.set("")
		a.uncoverMatch()
	case findHex:
		a.prompt("find")
		a.finder.hex = true
		a.field.set("")
		a.hexHigh = 0
	case nextFind, prevFind:
		if a.findOpen() && !a.findFocused() {
			a.recordFind()
		}
		if a.lastFind == "" || a.lastHex && !d.binary() {
			a.prompt("find")
			return
		}
		a.searchFile(a.lastFind, c.id == prevFind)
	case nextResult, prevResult:
		a.stepResult(c.id == prevResult)
	case nextChange, prevChange:
		a.stepChange(c.id == prevChange)
	case nextMatchingFile, prevMatchingFile:
		a.stepResultFile(c.id == prevMatchingFile)
	case copyMatches:
		text, msg := a.matchingPaths()
		if text != "" {
			a.copyWithNotice(text, msg, "file paths")
		} else {
			a.message(msg)
		}
	case toggleChange:
		a.toggleChange()
	case toggleGitView:
		a.toggleGitView()
	case nextChangedFile, prevChangedFile:
		a.stepChangedFile(c.id == prevChangedFile)
	case newFile, newFolder:
		a.newEntry(c.id == newFolder)
	case openFolder:
		a.openExternal(filepath.Dir(d.path))
	case copyPath:
		a.copyEntryPath(a.activeName())
	case closeSaved:
		a.closeSavedTabs()
	case openCopied:
		a.openLocation(clipboard())
	case swapEnds:
		d.rememberSelection()
		for i, cur := range d.carets {
			d.carets[i] = cursor{cur.Head, cur.Anchor}
		}
		a.reveal()
	case copyLocation:
		if d.src != nil && d.src.ready != nil && !d.indexedThrough(d.main().Head) {
			err := d.installIndex(<-d.src.indexResults())
			a.finishJump(d, err)
			if err != nil {
				a.notify(iconWarning, err.Error())
				return
			}
		}
		a.copyWithNotice(a.fileLocation(), "File location copied", "file location")
	case matchBracket, selectBrackets:
		a.jumpBracket(c.id == selectBrackets)
	case removeCursor:
		if len(d.carets) > 1 {
			d.rememberSelection()
			d.carets = d.carets[:len(d.carets)-1]
			a.reveal()
		}
	default:
		version := d.version
		a.target, d.pending = nil, -1
		var err error
		switch c.id {
		case insertAbove, insertBelow:
			err = d.insertLine(c.id == insertAbove)
		case addAbove, addBelow:
			d.rememberSelection()
			err = d.addCursor(c.id == addAbove)
		case selectLines:
			d.rememberSelection()
			err = d.lineCommand(c.id)
		case splitSelection:
			d.rememberSelection()
			err = d.splitLines()
		case toSpaces, toTabs:
			err = d.convertIndent(c.id == toTabs)
		case trimSpaces:
			err = d.trimTrailing()
		case pasteLines:
			err = d.pasteLines(clipboard())
		default:
			err = d.lineCommand(c.id)
		}
		if err != nil {
			a.notify(iconWarning, err.Error())
		} else if version != d.version {
			a.editDone()
		} else {
			a.reveal()
		}
	}
}

func (a *app) fileLocation() string {
	d := a.doc()
	if d.binary() {
		return fmt.Sprintf("%s:0x%X", a.activeName(), d.hexOffset())
	}
	x, y := d.root.xy(d.main().Head, d.indent.size())
	return fmt.Sprintf("%s:%d:%d", a.activeName(), y+1, x+1)
}

func (a *app) stepResult(reverse bool) {
	n := len(a.results)
	if a.quick || n == 0 {
		a.message("No project results")
		return
	}
	i, step := a.resultSelect, 1
	if reverse {
		step = -1
	}
	// The first result is highlighted before it has ever been opened.
	if i < 0 || i >= n {
		i = 0
		if reverse {
			i = n - 1
		}
	} else if v, d := a.results[i], a.doc(); d != nil && a.activeName() == v.path && d.main() == v.selection(a.search.text) {
		i = (i + step + n) % n
	}
	for count := 0; count < n; count++ {
		if !a.results[i].group {
			a.jump(i)
			a.revealRow(a.sidebarList(), i, 1)
			return
		}
		i = (i + step + n) % n
	}
}

func (a *app) stepChange(reverse bool) {
	if a.revision != nil {
		a.stepRevision(reverse)
		return
	}
	if a.comparison != nil {
		a.stepDifference(reverse)
		return
	}
	g, d := &a.changes, a.doc()
	if len(g.hunks) == 0 || g.name != a.activeName() || g.snapshot != d.root {
		a.message("No Git changes available")
		return
	}
	row := d.root.prefix(d.main().Head).lines
	// Git can anchor a deletion just past the final line.
	last := d.root.lines() - 1
	target := min(last, g.hunks[0].line)
	if reverse {
		target = min(last, g.hunks[len(g.hunks)-1].line)
	}
	for _, h := range g.hunks {
		if reverse {
			if h.line+max(1, h.added) <= row {
				target = h.line
			}
		} else if min(h.line, last) > row {
			target = h.line
			break
		}
	}
	a.gotoPosition(target+1, 1)
}

// Scan in bounded windows in either direction. A match is deliberately
// textual, so it works without a parser, a syntax cache or a file index.
const bracketPairs = "()[]{}"

func (t *tree) bracketStart(ctx context.Context, at int, inside bool, buf []byte) (int, int) {
	for _, p := range []int{at, at - 1} {
		if i := strings.IndexByte(bracketPairs, t.at(p)); i >= 0 {
			return p, i
		}
	}
	if inside {
		// Walk past complete nested pairs to the nearest enclosing opener.
		depth := 0
		for at > 0 && ctx.Err() == nil {
			lo := max(0, at-len(buf))
			if readWindow(t, lo, buf[:at-lo]) != nil {
				break
			}
			for at > lo {
				at--
				if i := strings.IndexByte(bracketPairs, buf[at-lo]); i >= 0 {
					if i%2 == 1 {
						depth++
					} else if depth > 0 {
						depth--
					} else {
						return at, i
					}
				}
			}
		}
	}
	return -1, -1
}

func (t *tree) bracketEnd(ctx context.Context, at, i int, buf []byte) int {
	const pairs = bracketPairs
	step := 1 - 2*(i%2)
	depth := 1
	for p := at + step; p >= 0 && p < t.len() && ctx.Err() == nil; {
		lo, hi := p, min(t.len(), p+len(buf))
		if step < 0 {
			lo, hi = max(0, p+1-len(buf)), p+1
		}
		if readWindow(t, lo, buf[:hi-lo]) != nil {
			return -1
		}
		for ; p >= lo && p < hi; p += step {
			switch buf[p-lo] {
			case pairs[i]:
				depth++
			case pairs[i^1]:
				depth--
				if depth == 0 {
					return p
				}
			}
		}
	}
	return -1
}

func (a *app) jumpBracket(inside bool) {
	d := a.doc()
	root, cs := d.root, slices.Clone(d.carets)
	a.scanFile(root.len(), func(ctx context.Context) func() {
		buf := make([]byte, min(32<<10, root.len()))
		for i, c := range cs {
			from, pair := root.bracketStart(ctx, c.Head, inside, buf)
			if pair < 0 {
				continue
			}
			at := root.bracketEnd(ctx, from, pair, buf)
			if at < 0 {
				continue
			}
			if inside {
				cs[i] = cursor{min(from, at) + 1, max(from, at)}
			} else {
				cs[i] = point(at)
			}
		}
		return func() {
			defer a.remember(a.location())
			d.rememberSelection()
			d.carets = cs
			a.reveal()
		}
	})
}
