# Quack guide

Quack is a small Go code editor for [Linux, macOS, Windows, FreeBSD, NetBSD and OpenBSD](../README.md#downloads). Click a file in the tree to open it. Type in the top left field to search the project. Press `Esc` to return to the same tree position.

## Build and run

The editor and its tests live in [cmd/quack](../cmd/quack). On Linux, run `make` to build `./quack`, the optional [language server helper](#language-servers) `./quack-lsp` and `./quack-ext` for [extensions](extensions.md). Use `make quack` to build just the editor.

Quack links SDL3 dynamically. On Linux, Make uses the system development package (`libsdl3-dev` on Ubuntu 26.04 and newer) when pkg-config can find it. Otherwise Make downloads and verifies SDL 3.4.22 and builds a shared library under `.sdl3/`. Keep that directory with the checkout. For a standalone installation, see the [archive instructions](install.md#unix-install).

On Linux, run `make` once before opening the checkout in an editor. Go commands and `gopls` look in `.sdl3/` and then the standard compiler paths. For a custom SDL3 installation, Make uses pkg-config automatically. Pass `-tags=sdl3pkgconfig` to direct Go commands or set it in the language server’s build flags to use pkg-config too.

For a Linux build, use Go 1.26 or newer with cgo, a C compiler, pkg-config, SDL3, Wayland client, X11, Xext, XInput, HarfBuzz and FreeType development headers, OpenGL 3.3 and ripgrep. On Ubuntu with Go already installed, the build and run commands are

```sh
sudo apt install build-essential pkg-config cmake curl libgl-dev libegl-dev libx11-dev libxext-dev libxi-dev libxrandr-dev libxcursor-dev \
  libxfixes-dev libxss-dev libxtst-dev libwayland-dev libxkbcommon-dev libdbus-1-dev libibus-1.0-dev ripgrep xdg-utils \
  libharfbuzz-dev libfreetype-dev fonts-noto-color-emoji fonts-firacode fonts-dejavu-core fontconfig libglib2.0-bin
make
./quack
./quack .
./quack /path/to/project
./quack /path/to/file.go
```

Run `quack` to see the welcome screen. Click **Open folder** or press `Ctrl+O` (`⌘O` on macOS) to choose a folder. On Linux and the BSDs, Quack uses the system picker through the XDG desktop portal and falls back to Zenity or KDialog. Windows and macOS use their built-in dialogs. Use `quack .` to open the current folder directly.

Open the command palette with `Ctrl+Shift+P` and choose **Switch Project** to close the current project and return to the welcome screen. A maximized window stays maximized. Quack keeps your tabs and unsaved edits for next time. Choose **New Window** to keep the current project open. In either case, you can open a local folder or an SSH project from the welcome screen.

With no file open, click the duck in the center of the editor to switch projects, or the project path below it to copy the path. You can also right-click the title bar duck and choose **Switch Project** or **New Window**. Middle-click the title bar duck to open a new window, or drag it to move the current window.

Click anywhere on the **Did you know?** card below the duck for another tip. Quack shuffles the tips when you open a project and shows each available tip once before reshuffling. The keys follow your [keyboard mode](#keyboard-mode) and [custom shortcuts](#custom-shortcuts). To add or change a tip, edit [tips.txt](../cmd/quack/tips.txt).

The welcome pond uses your theme and keeps moving while the window has focus, even without mouse or keyboard input. It pauses when Quack loses focus, a dialog opens or a project is opening. On detected software renderers, the pond stays still. Opening a file or folder directly skips the pond entirely.

Choose **Open remote** to enter an [SSH URL](#remote-folders-over-ssh). Press Enter to connect or Esc to cancel. Once a local or remote folder opens, start typing to search the project. Press Esc to return to the editor. Opening a file directly puts the cursor in the file.

**Recent** lists the last 30 projects, including [SSH folders](#remote-folders-over-ssh), plus older projects with saved drafts. It shows up to five at a time, or up to eight in a tall or fullscreen window. SSH folders show their host and as much of the folder as fits. Scroll and click a project, or use the arrow keys and Enter to reopen it.

A dot on a project icon marks unsaved edits or unresolved conflicts. **Reopen edited** opens each marked project in its own window, bringing existing windows to the front. Quack checks drafts locally and only connects to an SSH host when you open that project.

Local folders that no longer exist turn red. **Clear not found** removes them from the list, except for projects with unsaved edits. SSH folders aren't checked. To remove any single entry, hover over it and click the **×** at the end of its row, or select it with the arrow keys and press Delete. This never deletes the folder or its drafts. If you open the folder again, it returns to the list with its drafts.

Quack stores recent paths and SSH URLs in `$XDG_STATE_HOME/quack/recent.json` (by default `~/.local/state/quack/recent.json`). Removing this file clears the history. Projects with drafts can still appear because Quack also records their paths in the session files.

On Linux, macOS and the BSDs, Quack returns your shell prompt after the first frame. You can close the terminal and keep editing. Use `quack -wait .` to keep the command running until you close the editor. The `-trace` option also stays in the foreground and prints the GPU name, drawable size, scaling and timings through the first buffer swap.

The window title shows just the project folder name. Quack restores the last session for that folder, including the window size and position from normal windowed mode. You return to the screen you left: tabs, a project search and its results, Git Changes with the unfinished commit message, history and its search, an open commit or comparison, the find panel, and the places **Back** and **Forward** lead to. Searches and Git views load again, so they show the current state of the project. Clicking, scrolling or typing before they are ready stops the rest from being restored. Use `-maximized` or `-fullscreen` before the path to change the window size.

Opening a local or SSH folder that's already open brings its window to the front. If you chose the folder on the welcome screen, that screen closes.

Run `quack path/to/file.go` to open a file in the closest open project that contains it. Quack brings that window forward and opens a new tab or focuses the existing tab. The tab stays open when you preview other files. If no open project contains the file, its parent folder becomes the project.

Run `./quack -version` to check the release version. Local builds made with `make` report the short commit hash, which also appears on the welcome screen. Plain `go build` reports `dev`.

Run `quack -restart` to restart every open window with the executable you run it from. Each window saves its session and returns with the same project, tabs, drafts and window state. A window that is saving or running a Git operation finishes first. `make` does this after it builds a new `./quack`.

On Linux and BSD, run `./quack -install-desktop` to add Quack to your applications menu and the **Open With** list for text files. The launcher points to this executable and opens the welcome screen when launched without a file. Run the command again if you move the binary. The launcher and [duck icons](../assets/icons/quack/linux/hicolor) go under `$XDG_DATA_HOME`, which defaults to `~/.local/share`.

### NetBSD and OpenBSD

Use the amd64 or arm64 system compiler and Go with cgo. Install the OS development and X11 sets, including the X headers, fonts and OpenGL libraries. Run Quack in an X session with OpenGL 3.3 and a monospace font. Fontconfig provides font discovery, ripgrep provides project search, and `xdg-open` uses your desktop’s file associations. Install Git for change markers and GLib for `gio trash`.

On **NetBSD 11.1**, install the X sets `xbase`, `xcomp`, `xetc`, `xfont` and `xserver`. With pkgsrc binary packages configured for amd64 or aarch64, run as root

```sh
pkg_add go pkgconf cmake gmake curl harfbuzz ripgrep dejavu-ttf xdg-utils glib2 git
```

The SDL3 binary package for NetBSD 11 lacks OpenGL support. From the repository root, build a local copy with GLX and set the library paths in your regular user’s shell.

```sh
export PATH=/usr/pkg/bin:/usr/X11R7/bin:$PATH
export PKG_CONFIG_PATH=/usr/pkg/lib/pkgconfig:/usr/X11R7/lib/pkgconfig
sh scripts/build-sdl3.sh
export PKG_CONFIG_PATH="$PWD/.sdl3/lib/pkgconfig:$PKG_CONFIG_PATH"
export CGO_LDFLAGS="-Wl,-rpath,$PWD/.sdl3/lib"
```

On **OpenBSD 8.0**, include Xenocara and the compiler sets during installation. Run as root

```sh
pkg_add go sdl3 harfbuzz ripgrep xdg-utils glib2 git
```

On either system, run these commands from the repository root as your regular user. `GOTOOLCHAIN=local` uses the packaged Go compiler.

```sh
export GOTOOLCHAIN=local
pkg-config --modversion sdl3 x11 gl harfbuzz freetype2
fc-match monospace
go test ./cmd/quack -run '^Test(NativeFileOperations|Rename|Move|InlineRename|Duplicate|Workflow)'
go build -trimpath -ldflags="-s -w" -o quack ./cmd/quack
./quack -trace .
```

#### Renames and recovery

[NetBSD](https://man.netbsd.org/NetBSD-11.1/rename.2) and [OpenBSD](https://man.openbsd.org/OpenBSD-8.0/rename.2) can replace an existing destination during an ordinary rename. Checking first would still let another process claim the name in between. Quack creates each name exclusively using a hard link for a file or symlink and a new directory for a folder. **The whole move is non-atomic.** Other processes can see two names for a file or a partly populated folder. Folder identities change and open directory handles stay with the old directories. Duplicate uses the same rules to publish its copy.

Quack scans folders in the background, including hidden entries and `.git`. It stops on unsupported entries such as special files, filesystem boundaries, BSD file flags or folder permissions it cannot preserve. The filesystem must allow hard links. Recreated folders retain ordinary permissions, group and modification time to filesystem precision. Avoid concurrent changes during the move, especially through open handles or other programs running as your user. You can keep editing. Saving and tree changes wait until the move finishes.

If a move stops partway through, look beside the destination for **`.quack-move-…/RECOVER.txt`**. Quack leaves the paths in that note for manual recovery and keeps draft paths unchanged on failure.

1. Back up the old path, new path and recovery folder before editing anything. Some names can refer to the same file.
2. Compare both paths with `original` and any `retiring` entry in the recovery folder. Copy missing files into a fresh folder and keep both versions of any conflict.
3. Check the recovered files and reopen your drafts before removing leftovers. Quack never resumes or rolls back an interrupted rename automatically.

## Remote folders over SSH

Click **Open remote** and enter a URL such as `ssh://dev@example.com/home/dev/app`. You can use an SSH config alias or specify the user and port. The same addresses work from the command line.

```sh
quack ssh://dev@example.com/home/dev/app
quack ssh:my-server:/home/dev/app
quack ssh://dev@example.com:2222/home/dev/my%20app
```

Quack uses the local OpenSSH client and your SSH configuration. First connect with `ssh` in a terminal to verify the host key and confirm you can log in without a prompt. Load your key into your SSH agent if needed. Passwords in URLs are rejected. The Unix server needs `python3` (3.8 or later) on its command path. Quack sends a small helper over SSH for the session. There is nothing to install on the server.

The window title identifies the SSH host. Expand folders and click a file to download its contents into a private temporary file. Quack shows the size and asks first if the file is over 100 MiB. These files download in the background, with progress in their tab, so you can keep working in other files. Press `Esc` in the tab or close it to stop the download. Press `Ctrl+R` or open the file again to be asked again. If the server is slow to answer anything else, Quack shows a notice and `Esc` stops waiting. A save that takes over three seconds offers the same. Quack keeps tabs and draft logs locally for each project URL. Reopen the same URL to resume. `Ctrl+S` uploads the current file and `Ctrl+Shift+S` saves all edited files. Uploads use their own connection, so you can open other files and folders meanwhile. Each save checks the remote revision before uploading and again before replacing the file. If it changed, press `Ctrl+R` to reload and recover your edits. Review unresolved edits with `Ctrl+Shift+R`.

When someone else changes a file on the server, the file tree and open tabs without unsaved edits update by themselves. A tab with unsaved edits, or a file over 1 MiB, keeps its text and shows a notice until you press `Ctrl+R`. Quack watches up to 4,096 open files and 4,096 expanded folders per project.

Quick Open and project search run on the server. They skip hidden entries, symbolic links and `node_modules`. Text search skips binary files and files over 8 MiB, and includes local text drafts. The SSH tree supports creating files and folders. Rename requires a server with Linux `renameat2` support. Git indicators, Duplicate, Trash and Open with System are local-only.

## Editing

The shortcuts below describe **Regular**, the default [keyboard mode](#keyboard-mode). Press `Ctrl+Shift+M` to switch to Vim or Emacs throughout Quack. You can [change any of them](#custom-shortcuts) or use the ones from another editor.

Press `Ctrl+Shift+P` to open the command palette. Type part of a name, such as `dup` for Duplicate Line, or a shortcut such as `Ctrl+/` to see what it does. Then use the arrow keys and Enter or click a result. Press Esc to return to your selection and sidebar search. The palette ranks frequently chosen commands higher. **Recent Commands** searches your palette history for this window.

Drag the Quack logo or the empty space beside the tabs to move the window. Double-click either to maximize or restore it. Drag an edge or corner to resize it. Closing the window keeps unsaved edits in the project session.

On macOS, the standard window controls sit above the sidebar search field. You can drag the empty space beside them. The duck sits to the right of the settings gear. On other platforms, look for the duck beside search and the window controls at the far right.

Click **+** after the last tab or press `Ctrl+N` to start writing without a file. The tab takes its title from the first line that has any text. The unnamed tab and its text stay in the project session across restarts. **Save All** skips it. `Ctrl+S` asks for a path relative to the project folder, such as `foo/bar/notes.md`, creates any missing folders and reveals the new file in the tree. It never replaces an existing file.

Files open just to the right of the current tab. The tab bar scrolls to bring the new tab fully into view. Selecting a file that is already open takes you to its existing tab.

Clicking a file in the tree or search results uses a single preview tab with an italic title. Clicking another file replaces the active preview in place. If you switched away from the preview, the new preview opens beside your current tab. Edit the file or double-click its tab, editor text, file tree entry or search result to keep it open. It stays open even if you undo your edit or save the file.

Right-click a tab to pin, unpin or close it. The palette also offers **Pin or Unpin Tab**. Pinned tabs stay open when you preview another file. A pin replaces the × on each pinned tab. Click the pin to unpin the tab and restore the close button.

Choose **Reveal File in Tree** to expand the folders and select the file for the tab you right-clicked. The active tab stays open and selected.

**Close Tabs to the Right** and **Close All Other Tabs** work from the tab you right-clicked. Both keep pinned tabs, drafts, conflicts and files still saving.

Right-click a tab or empty space on the tab bar and choose **Reopen Closed Tab** to return to the last tab you closed.

Right-click a file or folder and choose **Copy Path** to copy its absolute path or SSH URL.

Right-click anywhere in the file tree and choose **Collapse All** to close every folder. When you reopen a folder, its subfolders stay collapsed.

The same menu offers **New File**, **New Folder**, **Rename** and **Duplicate**. New items go inside the folder you clicked or beside the file you clicked. Right-click empty space to create an item at the project root. Type the name in the tree and press Enter to confirm or Esc to cancel.

**Duplicate** suggests an unused name and copies the saved contents in the background. Unsaved edits stay with the original. Folder copies include hidden files, skip `.git` and preserve symbolic links without following them.

Choose **Delete** and confirm **Move to Trash** to send a file or an entire folder to the system Trash. Press Esc to cancel. Quack uses the macOS Trash, Windows Recycle Bin or `gio trash` on Linux and the BSDs. Open tabs keep their drafts. To recover a file, restore it from Trash and press Ctrl+R.

Scroll over the tabs with either wheel axis or a trackpad. Down or right moves toward later tabs, up or left toward earlier ones. Faded edges show where more tabs are hidden. The strip uses the same scroll settings as the editor. Selecting a file brings its tab into view.

Drag a tab to reorder it. Hold it near either edge to scroll through hidden tabs. Moving farther past the edge speeds up scrolling, up to 800 logical pixels per second. Release to place the tab or press Esc to cancel.

Right-click a folder and choose **Search in Folder**. The file tree shows only that folder, and the search field names it until you type. Click the × button or press Esc to return to the project. Local and SSH searches both use unsaved drafts in place of saved files.

**Match case** and **Whole word** apply to Find, Replace, highlighting, repeat searches, project and folder searches, and line filters. Use the Find buttons or click the **Aa** or underlined **ab** icon above project results. In text search fields, Alt+C and Alt+W toggle these options. With Whole word on and Match case off, `user` finds `User` but skips `user_id` and `username`. Hex searches stay exact.

The **.\*** icon beside them, or Alt+R in the project search field, reads the project search as a regular expression in [Go syntax](https://pkg.go.dev/regexp/syntax). Each match stays within one line, so `^` and `$` mean the start and end of a line. Find, Replace and line filters always look for plain text.

Find sits below the code and floats over it in small windows. It shows which match you are on, such as **2 of 14**. Counting stops after 10,000 matches and skips files over 1 MiB. The next match has an outline until you select it. Click the arrow buttons or press Enter and Shift+Enter to move between matches. Use ↑ and ↓ in the search field to recall recent searches. Quack keeps up to 32 submitted queries of at most 4 KiB per search mode in memory for this window. Press Esc to cancel a long search.

Clicking outside Find closes it. To keep it open while you edit and switch tabs, turn off **Hide find/replace on blur** in **Settings → Editor**. It then stays until you click its **X** or press Esc. Ctrl+F returns to it.

Expand the chevron for Replace. Its first button selects the next match as **Find next**, then becomes **Replace**. Tab switches fields and Ctrl+Enter replaces all matches. To limit changes to one block, select it and press `Ctrl+Alt+R`. The **Selection** panel replaces matches only in that block. Undo reverses the whole operation. Whole-file Replace All leaves one cursor. Use Select All Occurrences to keep a selection at each match instead.

Press `Ctrl+Shift+H` to search and replace across the project. **Replace with** appears below the project search, and Tab switches between the two. Press Enter there or click **Replace all**, then confirm. Quack replaces every match in the list and skips binary and read-only files. If a match changed since the search, it leaves all files alone. The files open as unsaved drafts, each with a single undo step. Review them, then press Ctrl+Shift+S to save all. In a regular expression search, `$1` and `${name}` insert a group. A search that stops at 3,000 matches has to be narrowed first. To replace within one folder, use **Search in Folder** before pressing the shortcut.

In any text field, double-click to select a word or triple-click to select the whole value. Hold Ctrl to move or delete by word and Shift to extend a selection. Each field has its own undo and redo history. For example, Ctrl+Z while renaming a file restores the previous name without undoing a code edit.

In the editor, double-click and drag to select whole words or operators. Triple-click and drag up or down to select full lines. Drag back across the starting point to extend the selection in the opposite direction.

Closing an edited tab prompts you to save, discard or cancel. Enter saves by default, D discards and Esc cancels. Closing the entire window keeps drafts for the next session.

| Action | Shortcut |
| --- | --- |
| Open or close Settings | Ctrl+, |
| Command palette | Ctrl+Shift+P |
| Choose keyboard mode | Ctrl+Shift+M |
| Open by file name, optionally with a position such as `main.go:27:5` | Ctrl+P, arrows, Enter |
| Find a declaration in this draft | Ctrl+P, type `@name`, Enter |
| Complete an identifier from nearby words | Ctrl+Space |
| Search the project using a short, single-line selection | Ctrl+Shift+F, arrows, Enter |
| Focus the search when no file or list has focus | Tab |
| Find in file | Ctrl+F, Enter for the next match |
| Repeat the last Find, even after closing it | F3 or Shift+F3 |
| Next or previous project result | F4 or Shift+F4 |
| Toggle Git changes in the file tree | Ctrl+Shift+G |
| Search Git history with the graph focused (Regular mode) | Ctrl+F |
| Next or previous Git change in this file | F7 or Shift+F7 |
| Next or previous changed file | F8 or Shift+F8 |
| Replace in file | Ctrl+H, Tab to replacement, Enter to replace, Ctrl+Enter for all |
| Go to a line, line and column, or percentage, such as `123:45` or `75%` | Ctrl+G |
| Copy the project-relative path and text position or hex offset | Ctrl+Shift+C |
| Jump to the matching bracket | `Ctrl+Shift+\` |
| Jump to the last edit across files | Ctrl+Shift+Backspace |
| Go back or forward through recent jumps | Alt+Left or Alt+Right |
| Rename a file or folder | F2 or right-click → Rename |
| Reveal the active file in the tree | Ctrl+Shift+E |
| Add a cursor | Alt+click |
| Add a cursor above or below | Ctrl+Alt+Up or Ctrl+Alt+Down |
| Remove the last extra cursor | Ctrl+U |
| Select the next occurrence | Ctrl+D |
| Select all occurrences | Ctrl+Alt+D |
| Make a rectangular selection by display column | Alt+Shift+drag |
| Expand or shrink a selection | Alt+Shift+Right or Left |
| Undo a cursor move or selection change | Ctrl+Shift+U |
| Move within a name such as `getUserID` | Ctrl+Alt+Left or Right, add Shift to select |
| Delete backward or forward, removing any intervening whitespace on the first press and the token on the next | Ctrl+Backspace or Ctrl+Delete |
| Skip a match by moving only the newest selection | Ctrl+Shift+D |
| Split the selection into cursors at the end of each selected line | Ctrl+Shift+L |
| Search and replace across the project | Ctrl+Shift+H, Tab between fields, Enter |
| Replace all in one selected block | Ctrl+Alt+R |
| Select, delete or join lines | Ctrl+L, Ctrl+Shift+K or Shift+Delete, Ctrl+J |
| Move lines up or down | Alt+Up or Alt+Down |
| Duplicate lines above or below | Alt+Shift+Up or Alt+Shift+Down |
| Copy or cut selected text, or whole lines when nothing is selected | Ctrl+C, Ctrl+X |
| Paste with automatic indentation or keep the copied indentation | Ctrl+V, Ctrl+Shift+V |
| Select all | Ctrl+A |
| Undo and redo | Ctrl+Z, Ctrl+Shift+Z or Ctrl+Y |
| Indent, unindent, toggle line comments | Tab, Shift+Tab, Ctrl+/ |
| Next or previous tab | Ctrl+Tab, Ctrl+Shift+Tab |
| Switch between the last two open tabs | Alt+Q |
| Switch to a tab by position | Ctrl+1 through Ctrl+9 |
| Keep the preview tab open | Ctrl+Enter |
| New unnamed tab | Ctrl+N |
| Reopen a closed tab | Ctrl+Shift+T |
| Save one or all | Ctrl+S, Ctrl+Shift+S |
| Close tab | Ctrl+W or middle-click |
| Close the window when no tabs are open | Ctrl+W |
| Leave a search or collapse selections | Esc |
| Refresh files and check for disk changes | Ctrl+R |
| Review unresolved edits | Ctrl+Shift+R |
| Scroll horizontally | Shift+wheel or horizontal trackpad scroll |
| Zoom code or reset | Ctrl+=, Ctrl+-, Ctrl+0 |
| Quit and keep drafts | Ctrl+Q or close the window |

Undo groups typing, corrections, line breaks and tab insertion until you pause for half a second. You can undo immediately. Moving the cursor, switching tabs or saving starts a new group. A paste has its own undo step.

Right-click a selection in the text editor to **Copy**, **Cut** or **Paste** over it. If you right-click outside the selection, Copy and Cut use the clicked line and Paste inserts at the click.

With several empty cursors, Copy and Cut take each distinct line once in cursor order, up to 8 MiB in total. Cut removes text only after the clipboard accepts it. Multiline paste aligns the block to each destination and keeps relative indentation. Both paste shortcuts follow the file’s line endings.

To append text to several lines, select them, press `Ctrl+Shift+L` and type. Blank lines inside the selection get a cursor too. Quack has no fixed cursor count limit. Large edits use more memory and can take longer. A rectangle stops at the end of each short line.

Type an opening bracket or a quote supported by the file’s language to wrap several selections together. Backspace between the two characters of a newly inserted empty pair removes both. In Markdown and plain text, single quotes, double quotes and backticks are literal. Type three backticks to start or end a Markdown code block.

`Ctrl+/` uses the file’s detected language. For example, it inserts `--` in SQL, `#` in Dockerfiles and `//` in Go. HTML and CSS use paired comment markers on each line.

Use **Sort Lines Ascending** or **Sort Lines Descending** in the palette to order the selected lines. **Convert to Uppercase** and **Convert to Lowercase** change just the selected text. Line commands treat overlapping selections as one block. A selection that ends at column one leaves that last line alone. Undo reverses the whole edit across all cursors.

Line and column numbers start at one. Columns follow the displayed tab width. Bracket jumps count nested pairs of `()`, `[]` or `{}`, including those in strings and comments. Back, Forward and Reopen keep up to 64 positions each while the window is open. Reopening a discarded tab loads the file from disk.

Enter `75%` in Go to Line to move three quarters of the way through the current buffer, measured in bytes. Quack snaps to a character boundary. If the destination is still being indexed, you can keep working. Editing, moving the cursor, pressing Esc or switching tabs cancels the jump.

### Word wrap

Press **Alt+Z**, click the wrap icon beside the line ending in the status bar, or choose **Toggle Word Wrap** in the command palette. The underline shows when wrapping is on. Quack remembers your choice for that file in the project, even after you close its tab. **Use Default Word Wrap** clears the override. Set the default for all projects under **Settings → Editor → Word wrap**. It starts off.

Wrapping fits text to the pane without adding line breaks to saved or copied text. Markdown and plain text continue at the left edge. Code can also break after punctuation. Continuations use the line’s leading whitespace plus one indentation level, capped at half the available width. A long word can break between characters.

Use the arrow keys, Page Up and Page Down to move through screen rows. Shift extends your selection. Home and End stay on the current row. On the first row, Home still switches between the first nonblank character and the start. Ctrl+Home and Ctrl+End go to the ends of the file. Vim `j` and `k` and Emacs Ctrl+N and Ctrl+P follow screen rows. Line commands, adding a cursor above or below, and rectangular selection use source lines. The status bar reports source positions.

**Split** and **Unified** comparisons wrap long lines by default so you can see edits at the ends of lines. Both sides honor the same per-file override. Opening a comparison leaves your editor settings unchanged. Clicking a continuation in a patch selects the source line for Git actions. In a merge, the two versions line up with one another and the result skips alignment gaps. The wrap icon in the status bar changes the setting for the file being resolved.

The minimap shows wrapped rows, including continuation indents. Quack calculates the overview in the background. On very large files the scrollbar adjusts as Quack measures more rows. A jump far into a long line waits for the exact breaks. You can keep editing or move elsewhere to cancel it. Binary views keep their byte grid.

### Keyboard mode

Click the current mode’s icon at the right end of the status bar, press `Ctrl+Shift+M` or run **Keyboard Mode** from the command palette. The current mode is highlighted. Choose **Regular**, **Vim** or **Emacs** with the arrow keys and Enter, or click a mode.

The change takes effect immediately and applies across projects. You can also change the mode under **Settings → Shortcuts**.

Vim and Emacs take priority when a shortcut has two meanings. Press `Ctrl+Shift+P` to look up a command by name or by its current shortcut. For example, in Emacs, `Ctrl+S` searches and `Ctrl+X Ctrl+S` saves. You can also run **Save File** or **Refresh Files** from the palette.

### Custom shortcuts

**Settings → Shortcuts** lists the commands with their current shortcuts. Type to filter by name or by shortcut, such as `tab` or `ctrl+k`. Press Esc to leave the filter and `Ctrl+F` to return to it.

Click a shortcut, press the new keys and then Enter to save or Esc to cancel. A shortcut can have two strokes, such as `Ctrl+K Ctrl+C`. It starts with Ctrl, Alt or a function key. Quack tells you which command would lose its shortcut before you save. While you edit, click the trash icon or press Delete to remove the shortcut, or click the arrow to go back to the preset's. Your own shortcuts have keys in the accent color.

Choose a **Preset** to start from the shortcuts of **VS Code**, **Sublime Text**, **JetBrains** or **Visual Studio**. Commands that the other editor doesn't have keep Quack's shortcuts where those are free. Your own changes stay when you switch presets.

All of this works in every keyboard mode. In Vim and Emacs, your own shortcuts come first, then the mode's keys, then the preset. The list leaves out shortcuts that the mode uses for something else.

Your changes are saved in `shortcuts.json` beside [settings.json](#settings), by command name. You can also edit it by hand. An empty shortcut removes it. Open windows read the file when they start.

```json
{
  "Delete Line": "Ctrl+D",
  "Toggle Line Comment": "Ctrl+K Ctrl+C",
  "Quit": ""
}
```

Movements, selections and edits apply at every cursor. Undo restores the whole edit. Searches and jumps take you to one destination. An explicit copy (`y` in Vim or `Alt+W` in Emacs) updates the system clipboard. Deletes and kills stay in Quack. When the number of cursors matches, each cursor gets its own text back. To paste from another app, run **Paste and Indent** or **Paste Without Reindenting**.

#### Vim

Files open in Normal mode. Check the status bar for the current mode and any unfinished command. To replace a word, type `ciw`, enter the new text and press `Esc`. Move to another word and press `.` to repeat the change.

| Action | Keys |
| --- | --- |
| Move, skip words, jump to line edges | `h j k l`, `w b e`, `0 ^ $` |
| Go to a line or matching bracket | `gg`, `G`, `12G`, `%` |
| Find a character on the line | `f`, `F`, `t` or `T` followed by the character |
| Enter Insert mode or open a line | `i a I A`, `o O` |
| Select characters or lines | `v`, `V` |
| Delete, change or copy | `d`, `c` or `y` with a motion or text object, such as `3dw`, `ciw` or `di"` |
| Work on whole lines | `dd`, `cc`, `yy`, `J` |
| Delete or replace a character, put text | `x`, `r` then a character, `p` or `P` |
| Undo, redo, repeat | `u`, `Ctrl+R`, `.` |
| Search forward or backward, repeat search | `/`, `?`, `n`, `N` |
| Save, save all, close tab, save and close | `:w`, `:wa`, `:q`, `:wq` then Enter |

Use `j` and `k` in lists and menus. Search, rename, palette and dialog fields open in Insert mode. Press `Esc` once to keep the text and enter Normal mode. Use `h` and `l` within the field, `j` and `k` for results or history, and `i` to resume typing. Press `Esc` again to dismiss.

Binary files open in Normal mode. Press `i` to overwrite bytes in the hex or ASCII column. In hex overwrite mode, `dd` writes one byte. Press `Esc` to cancel an unfinished byte and return to navigation.

#### Emacs

Use `Ctrl+Space` to set the mark, then move to select text. Press `Ctrl+G` to cancel a selection, pending command or search. During incremental search, cancellation restores the starting cursors and scroll position.

| Action | Keys |
| --- | --- |
| Move by character, word or line | `Ctrl+B/F`, `Alt+B/F`, `Ctrl+P/N` |
| Move to line edges or file edges | `Ctrl+A/E`, `Alt+<` and `Alt+>` |
| Navigate results, menus and lists | `Ctrl+P` and `Ctrl+N` |
| Delete backward or forward | `Ctrl+H` and `Ctrl+D` |
| Cut or copy the selection | `Ctrl+W` and `Alt+W` |
| Kill to end of line or by word | `Ctrl+K`, `Alt+D`, `Alt+Backspace` |
| Paste a kill, then cycle through earlier kills | `Ctrl+Y`, then `Alt+Y` |
| Undo | `Ctrl+/` or `Ctrl+X U` |
| Search forward or backward as you type | `Ctrl+S` and `Ctrl+R`. Repeat to advance, press Enter to accept. |
| Open the command palette or Quick Open | `Alt+X`, `Ctrl+X Ctrl+F` |
| Save, save all, close tab | `Ctrl+X Ctrl+S`, `Ctrl+X S`, `Ctrl+X K` |

### Palette commands

Press `Ctrl+Shift+P` and type part of a file path to switch to any open tab, including drafts and tabs past the ninth. You can also search for these commands by name.

| Command | What it does |
| --- | --- |
| Search Jump History | Finds a previous location by path or position. |
| Switch Between Source and Test | Looks in the same folder for pairs such as `edit.go` and `edit_test.go`, `app.ts` and `app.spec.ts`, or `main.py` and `test_main.py`. |
| Convert Indentation to Tabs / Spaces | Changes leading indentation on the current or selected lines using the current tab width. |
| Change File Encoding | Chooses UTF-8 with or without a byte order mark (BOM), then writes it on the next save. Some programs only read files that start with a BOM, such as games that load `.yml` translations. You can also click the encoding in the status bar. Existing files keep the encoding they have. |
| Filter Lines Containing / Excluding | Enter a query to preview up to 3,000 matching or nonmatching lines. Enter jumps to a line. Esc closes the preview. Neither changes the text. |
| Copy Selection to New File / Move Selection to New File | Select one range and enter a new name in the same folder. Quack creates the file before changing the source. Undo in the source restores moved text and keeps the new file and its edits intact. Works locally, and over SSH on filesystems supporting hard links. |
| Show Unsaved Tabs | Filters the tab list to drafts and conflicts. Type a path to narrow the results. |
| Open Git Changed File | Searches the latest local Git status by file path, including individual files in new folders. |
| Toggle Git Changes in Tree | Shows only changed files and their parent folders. Toggle again to restore the full tree. |
| Toggle Current Line Blame | Shows who last changed the line at the primary caret. |
| Toggle File Blame | Adds an author and age column to the editor gutter. |
| Copy Original Git Lines | Copies removed lines from the open inline diff or the change at the cursor. The diff uses LF line endings. |
| Trim Trailing Whitespace | Removes spaces and tabs from the ends of the selected lines or the current line. |
| Select Inside Brackets | Selects the contents of a bracket pair at the cursor or the nearest enclosing pair. Uses the same textual matching as bracket jumps. |
| Open Copied Location | Opens a project location from the clipboard, such as `cmd/quack/hex.go:127:5` or `image.png:0x40`. Alt+Left takes you back. |
| Swap Selection Ends | Moves each cursor to the other end of its selection. |
| Insert Line Above / Below | Adds an indented blank line without splitting the current line. |
| Add Cursor Above / Below | Adds one cursor at the same display column where possible. |
| Paste One Line per Cursor | Distributes clipboard lines in cursor creation order, like Copy. Counts must match and selections must be separate. Ctrl+V still pastes the full clipboard at each cursor. |
| Next / Previous Matching File | Skips to the first match in another file in the project results. |
| Copy Matching Paths | Copies each path once, in result order. A notice indicates an ongoing or limited search. |
| Toggle Current Git Change | Opens or closes the inline diff at the cursor. |
| Next / Previous Changed File in Git | Previews available changes in tree order and reveals the file, even inside a collapsed folder. |
| New File / New Folder | Creates a single entry in the selected folder, the active file’s folder or the project root. Existing entries are protected. |
| Open Containing Folder | Opens the active file’s folder in the desktop file manager. |
| Copy Absolute Path | Copies the full path of a text or binary file. |
| Close Other Saved Tabs | Keeps the active tab, pinned tabs, drafts, conflicts and files still saving. |

A large edit can pause the editor while it copies the text and again while it prepares the recovery log. Save normally to write the file to disk.

The editor, file tree and search results scroll in pixels. Quack follows one axis at a time. Clear turns switch axes immediately. For small or mixed movements, a second sample confirms the turn and both samples count. A 120 ms pause starts a fresh gesture. Shift+wheel switches immediately to horizontal scrolling in the editor.

Page Up and Page Down move one page from the caret with a one-row overlap, even if you’ve scrolled the caret out of view. If the new position is already visible, the view stays still. Hold Shift to extend the selection. Each press counts, even while the view is moving.

When the caret moves out of view, the editor scrolls smoothly to bring it back. This works horizontally, vertically and in both directions together. Click the scrollbar track or the minimap to scroll to a position, or drag the handle to follow the pointer. All these actions use **Smooth factor**. Set it to **1.00** or set **Scroll speed** to **0.00** for immediate movement.

Click a scrollbar arrow to scroll smoothly by one row. Hold it for 400 ms to keep scrolling, then release the button or move off the arrow to stop.

Quack uses XInput2 on X11 and the Windows Precision Touchpad APIs where available. On older Windows systems it uses Direct Manipulation. Some touchpad drivers send only wheel steps. If scrolling jumps, [check which input Windows sends](gui-testing.md#windows-touchpad).

Horizontal scrolling uses the widest line in the document, even when that line is offscreen. For large files, Quack indexes the first 256 KiB immediately and the rest in the background. The horizontal range updates when indexing finishes and as you edit, undo or redo.

Drag the divider to resize the sidebar. It keeps its share of the window when the window changes size. Double-click it to expand the sidebar as far as the editor allows. Double-click it again at full width to restore the default width. A blue dot marks an unsaved tab.

In local projects, Quick Open (`Ctrl+P`) and project search follow ripgrep's default ignore rules. Both include non-hidden files that Git tracks even when they match a Git ignore rule. Quick Open matches characters in order anywhere in the file path. File names that start with your text come first, then names and paths containing it. File names use the file tree's Git colors, with the matching letters highlighted. The **>_** icon marks Quick Open. A label beside it shows when you are searching **Symbols** or picking a file to **Compare**. A row you select stays selected while more results arrive.

Project search groups matches by file and shows how many each file has. The total is beside the search option icons. The up and down arrows next to them open the previous or next match, like Shift+F4 and F4. Every row opens the match it highlights. Matches on the same line share one line number and are joined by a vertical line. In a tall enough sidebar, the panel below the results shows the selected match with its file, line and surrounding text. Click it to open the match. In short windows, the selected row grows to two lines instead.

Project search starts with case-sensitive literal text. Open text drafts take precedence over disk files, including in ignored folders. Refine the query if it reaches 3,000 matches.

### Language servers

LSP is off by default. Put `quack-lsp` beside `quack` or on your `PATH`. Install the server you need separately. Use language servers only in trusted projects. Some servers run project build scripts or load plugins.

| Files | Server |
| --- | --- |
| Go | `gopls` |
| TypeScript and JavaScript, including JSX and TSX | TypeScript 7 or later in the project, or `typescript-language-server --stdio` for older versions |
| Rust | `rust-analyzer` |
| Python | `pyright-langserver --stdio` |
| C and C++ | `clangd` |

[Extensions](extensions.md#language-servers) can add servers for other languages. Click the language in the status bar to allow one in the project.

For Go, Quack looks for `gopls` on `PATH` first. If your desktop launcher can find `go` but misses `gopls`, Quack also checks Go’s installation directory (`GOBIN` or the first `GOPATH` entry’s `bin` directory).

For TypeScript 7 or later, Quack uses Node.js to run the project's own `node_modules/typescript/bin/tsc --lsp --stdio`. Open the folder containing `node_modules` as the project. Without that local installation, Quack looks for `typescript-language-server` and then `tsc` on `PATH`. The latter needs TypeScript 7 or later. Make sure Node.js and any external servers you use are on the editor's `PATH`, which can differ from your shell's when launched from the desktop.

Open a trusted local project folder, click the language name in the status bar and turn on **Enable LSP**. This preference applies to all supported languages. You can also change it in Settings or the command palette (`Ctrl+Shift+P`). Turning it on also trusts the open project. In any other project, click the language name and choose **Trust** once before a server can start. Quack remembers the choice for that folder. In trusted projects, Quack automatically starts the helper and the language server when you open a supported file. Allow time for the server to index the project.

The language name turns amber while the server starts or the project isn't trusted yet, blue with an underline when it’s running, and red if it fails. Hover over it for a short status. Click it to see the server name, executable path, launch arguments and process ID when available. If startup fails, the panel shows the reason and a **Retry** button. After five minutes without a request the server goes **Idle**. Click **Start** in the panel or keep editing to start it again.

**Semantic Highlighting** is on by default when LSP is enabled. Quack draws built-in colors immediately, then uses the server to refine the colors of types and function or method calls. In JavaScript and TypeScript, `light` keeps its variable color in both `const light = x => x` and `array.map(light)`. It gets the function color in `light(color)` and `function light(color) {}`. Constructors such as `Map` in `new Map()` use the type color.

In Rust, `parse::<u32>` keeps its reference color in `items.map(parse::<u32>)` and gets the function color in `parse::<u32>(text)`. Tuple structs such as `Point(x, y)` and callable traits such as `Fn(u32)` use the type color.

In C and C++, Quack uses local declarations to recognize typedefs, aliases and constructors while clangd starts. In `node.as<int>()`, `as` gets the function color. A reference such as `auto f = parse<int>` keeps its normal identifier color. Types supplied by headers or macros may still change color when clangd resolves them.

In Python, Quack colors class names, aliases and expressions inside f-strings locally. For example, `Path` uses the type color in `Path(name)`, and `resolve` uses the function color in `f"{path.resolve()}"`. Pyright provides hover information and diagnostics but does not advertise semantic tokens.

Quack asks for visible lines after you pause. For servers that only color whole files, such as clangd, it reuses results while scrolling and requests incremental updates when available. If a file repeatedly takes too long to color, Quack refreshes it on save until the server responds quickly again. Files without server support keep their built-in highlighting.

Switch off **Semantic highlighting** in Settings or run **Disable Semantic Highlighting** in the command palette to keep diagnostics, hover and navigation without the extra coloring. Quack remembers your choice when you restart or toggle LSP.

Red squiggles mark errors and amber squiggles mark warnings. Quack shows a short message after the code where space permits. A `+N` count means there are more problems on that line. Hover over the message to see all of them, or over an underline to see that problem alongside any symbol documentation. Diagnostics update when you pause typing, even before you save.

When the project has problems, the status bar shows how many beside the line and column, in red if there are errors and in amber if there are only warnings. Click the count to open the **Problems panel** below the editor, or run **Toggle Problems Panel** from the command palette. It groups problems by file, starting with files that have errors. Click a problem to jump to it or a file name to fold its list. Drag the panel's top edge or header to resize it, or double-click either to restore the default height. The panel closes when the last problem is fixed. Quack remembers the height and whether the panel is open for each project.

How much of the project the panel covers depends on the language server. gopls finds compile errors in every package, but only adds warnings for packages with an open file. rust-analyzer checks every crate. TypeScript servers check every open TypeScript and JavaScript tab, so closing a tab removes its problems. clangd and Pyright only report the current file and any with unsaved edits. Quack looks for files that changed on disk when its window regains focus or the Git status changes, then asks the server again.

Pause over a symbol to see type information and documentation without moving the caret. Quack renders Markdown and highlights signatures and code examples using the editor's syntax colors. Long panels have a scrollbar and use the editor's scrolling settings.

Drag across text to copy the selection on release. To select beyond the visible lines, hold the pointer past the top or bottom edge. The farther you drag, the faster the panel scrolls. Double-click a word to copy it, or click the copy icon at the top right to copy everything. The icon briefly changes to a checkmark after copying. The clipboard receives the displayed text without Markdown formatting or extra line breaks from wrapping.

Hover over an underlined link to preview its destination in the status bar. Click it to open it in your browser. For JavaScript and TypeScript, Quack adds an **MDN Reference** link for recognized standard built-ins such as `Array.map` and `Math.sin` when the server omits one. Press `Esc` to dismiss the panel.

Hold `Ctrl` (`Cmd` on macOS) and hover over a symbol to underline it and show the hand pointer. Click while holding the key to try **Go to Definition**, then **Go to Symbol** for an exact name in the current draft, then **Go to Type Definition**. Quack skips the location you clicked. The local symbol lookup also works with LSP disabled.

Right-click a symbol or search for `LSP` in the palette to use these actions. Availability depends on the language server.

| Action | Shortcut |
| --- | --- |
| Go to Definition | `F12` |
| Go to Type Definition | `Alt+F12` |
| Go to Implementation | `Ctrl+F12` |
| Find References | `Shift+F12` |
| Rename Symbol | `Ctrl+F2` |

Choose a result to jump within the project and use `Alt+Left` to go back. For **Rename Symbol**, enter the new name and review the list of affected files. Choose a file to inspect its replacements. **Apply to drafts** changes all affected tabs together. Undo once per tab or use **Save All** to write the changes. Quack rejects renames that require file operations or edits outside the project.

Requests include the active UTF-8 draft and related unsaved text drafts (up to 8 MiB each and 32 MiB total). Word completion stays local.

The helper keeps one server at a time and exits after five minutes without a request. **Disable LSP** and quitting the editor also stop the helper and its server. The setting is saved across launches.

### Extensions

Extensions add commands, sidebar views and pages, written in TypeScript. Browse **Discover**, **Installed** and **Updates** in **Settings → Extensions**, or install directly from Git. Quack starts one only when you use it, and never waits for it. See [Quack Extensions](extensions.md).

### Symbols, snippets and macros

Choose **Go to Symbol** or type `@` in Quick Open. Type part of a name, press Enter to jump, then Alt+Left to return. The list comes from the current draft. Quack recognizes common declarations in Go, JavaScript, TypeScript, JSX, TSX, Python and Rust, plus Markdown headings. Other languages use general patterns. Unusual syntax and multiline declarations can be missed.

Choose **Insert Snippet** to search built-in and custom templates. With one cursor, insert a template and type over the first field. Tab advances, Shift+Tab goes back, and Esc leaves the text in place. Quack uses the document’s indentation and line endings.

To add a template, put `snippets.json` beside [settings.json](#settings). Use a file extension without a dot, or `*` for every language. Fields are visited in numeric order. `$0` sets the final cursor position. Use `\t` for each indentation level and `\n` for a line break.

```json
{
  "ts": {
    "Export function": "export function ${1:name}(${2}) {\n\t${3}\n}$0"
  }
}
```

Choose **Start Recording Macro** with one cursor. For example, press Home, Shift+End, type a quote to wrap the selected text, then press Down and Home. Choose **Stop Recording Macro**, then **Replay Macro** to repeat those edits and movements. Line and word commands such as **Delete Line**, Vim's `d` and `c` commands and the Emacs kill commands run again on the text at the caret. If a Vim command cannot find its range there, such as `ci(` without brackets, the replay stops. With one cursor, when a key typed in the code changes it in a way that cannot be recorded, Quack says so. Other changes, such as Replace or edits with several cursors, are left out without a message. Replay works across keyboard modes. Esc stops a long replay. One Undo reverses the completed portion. File and menu actions stay outside the recording.

Recordings last for this window. **Save Macro** stores the recording by name in `macros.json` beside the settings file. **Run Saved Macro** searches those names. Recordings can include typed or pasted text. Avoid saving secrets in macros.

### Comparing text

Choose **Compare with Last Save** for the active file’s saved contents, **Compare with File** for another project file on disk, or **Compare with Tab** for another tab’s current draft. The header identifies the reference. F7 and Shift+F7 step through differences. Esc or **Close Comparison** returns to the Git gutter. If an edit invalidates the comparison, use **Refresh Comparison**. The preview supports up to 32 MiB per side and 500,000 newline characters across both.

## Binary files

Quack checks the first 8 KiB for binary data. The left column shows hex bytes, and the right column shows printable ASCII. Dim dots stand for nonprintable bytes. A literal period (`2E`) stays bright.

Click **Open ↗** at the right of the header to view the saved file in your desktop’s default app. Unsaved edits stay in Quack.

Click a byte and type two hex digits, or click on the right and type printable characters. Tab switches columns. Each edit overwrites bytes in place and keeps the file length fixed. Escape cancels an unfinished hex pair. Undo, draft recovery and Save work in both columns.

Drag to select bytes in both columns. Ctrl+C copies up to 8 MiB as hex or displayed ASCII, depending on the active column. Ctrl+V accepts pairs such as `41 42` on the left and printable ASCII on the right.

Press `Ctrl+Alt+F` or choose **Find Hex Bytes** to search for byte values such as `00 FF 41` or `00ff41`. The **HEX** label identifies this mode. Enter a complete pair of digits per byte. F3 and Shift+F3 repeat the search after you close the panel.

Ctrl+F finds literal text across rows, including unsaved edits. Searching for `.` finds only actual periods. Project search skips binary drafts. Ctrl+G accepts a hexadecimal byte offset such as `0x40` or a percentage. **Copy Binary Location** (Ctrl+Shift+C) includes the byte offset, which stays the same when you resize the window.

## Status bar

The left side groups Git controls with the current file. Click the file path to copy its project-relative path. Buffer size and line count appear beside it when space allows. In a comparison, the numbers of added and removed lines take their place.

On the right, click the line and column to jump to a line or click the indentation to change it. The wrap icon beside the encoding and line ending toggles [word wrap](#word-wrap). Click the language name to manage [language servers](#language-servers) and the keyboard icon to switch modes. Selection and cursor counts appear beside the position when space allows.

When Git is installed, Quack shows the current branch and the file's Git status, including staged and partly staged changes. The file tree and tabs mark modified files with **M**, untracked files with **U**, added files with **A**, renames with **R**, copies with **C**, deletions with **D** and conflicts with **!**. A colored dot on a folder summarizes changes inside it, including deleted paths. The file tree shows ignored files and folders in muted grey and other untracked entries in green. Tracked files keep their normal Git colors even when they match an ignore rule.

Click the **branch name** to show or hide the [branch panel](#browse-git-history) with the commit graph and Git controls. Click the **down arrow** beside it to [switch branches](#check-out-a-branch-or-commit). Click the **plus and minus icon with the file count beside it** or press **Ctrl+Shift+G** to open [Git Changes](#stage-and-commit-changes). A blue underline marks whatever is switched on or open. The count includes each changed file once. Use **↑** and **↓** to preview files and **Enter** to focus the preview. Click the icon again or press **Esc** in the tree to restore the previous folders and scroll position.

**F8** and **Shift+F8** visit the next and previous changed files with the filter on or off. In Git Changes they visit both sections, including deleted files. In the normal tree they skip missing files. Use **F7** and **Shift+F7** to step through changes within a file.

When reviewing unstaged edits, **Staging area** shows the Git index and **Working tree** shows the file on disk. **Unsaved draft** means the comparison includes edits that have not been saved.

The tree and status bar reflect files on disk. The dot on an editor tab marks unsaved edits. Quack checks Git in the background on open, after saving or renaming, when the window regains focus and periodically while editing. Press **Ctrl+R** to refresh immediately.

Click **Tabs** or **Spaces** to select what Tab inserts and choose a width of 1–8 cells. The choice applies immediately to that file and stays with it across sessions. Changing the setting leaves existing text untouched. **Auto-detect** clears the override and checks the first 32 KiB of the current buffer, including any restored edits. Hard tabs default to four cells because their display width isn't stored in the file.

## Browse Git history

Click the branch name in the status bar to open the **branch panel** below the file tree. Click it again to close the panel. It shows a graph of local branches and remote branches already known to Git. The graph and search results show recent commits across branches first, keeping each parent below its children. The header counts each commit in the graph once, including rows that load as you scroll. The ring marks the current commit. Ages use short units such as **2h**, **2d** and **3w**. The current commit is also in bold.

Hover over a commit to see the author and local date and time at the top. The subject appears below, followed by the branch labels and full commit ID. Hover over the author, subject or ID to reveal a button that copies the author as `Name <email>`, the subject or the full ID.

Drag across any text, including the timestamp, to copy it on release. Double-click a word to copy it immediately and briefly highlight it. A checkmark confirms the copy, in place of the clock for the date. Long tooltips scroll as you drag past the top or bottom. Press **Esc** to dismiss the tooltip.

The commit text sits right beside the graph. As you scroll, it moves to make room for the widest row in view, and all rows stay aligned.

When a path in view runs past the graph's edge, a minimap of all lanes appears below the list. Each bar is a lane in its own color, brighter if it has a path in the rows on screen, and the highlighted area marks the lanes in view. Drag it, swipe sideways or use **Shift+wheel**. Only the graph moves. The label beside the minimap, such as `1-8/18`, shows the lanes in view and their total, with **+** if later pages could add more. With the graph focused, **←** and **→** pan one column at a time. **↑** and **↓** bring the selected commit's dot into view.

Click a commit message, hash or branch label to **inspect** the commit. **Enter** inspects the selected row. Double-click a commit to keep its tab. Neither changes your branch or files. The commit opens on an [overview](#read-a-whole-commit) of all its changes, in a tab of its own after your open files. A file you select opens in a second tab beside it. Close that tab to return to the overview. Closing the overview, **Back** or Esc returns to your files. Double-click a file in the list or either tab to keep that one too, so that the next commit opens beside it. The other tabs stay too when you switch to another tab, in italics, until you open another commit or go **Back**. Kept tabs stay when you go **Back** and until you close them. Selecting one opens its commit again. Reopening the project restores these tabs. The sidebar shows the full message, author, date and changed files. The up and down arrows above the files open the previous or next one, like Shift+F8 and F8. Click the full hash at the top to copy it. Drag across the message, author or date to copy that text on release, or double-click a word. Hover over the headline, body or author for a button that copies the headline, the body or the author as `Name <email>`. Right-click a commit and choose **Copy Commit ID** to copy its full hash.

- Use **↑** and **↓** to preview a changed file, then **Enter** to focus its diff. **F7** moves to the next change and **F8** to the next file in this comparison. Add **Shift** to go backwards.
- Both panes are read-only. The left shows the parent and the right shows the selected commit. The first commit has an empty left pane. For a merge, use **Parent 1** above the message to choose another parent.
- Press **Esc** or click **‹ Back** to return to the same graph row or search result.

### Read a whole commit

The overview shows every changed file of a commit or comparison on one page, with three lines around each change. The header of the file you are reading stays at the top.

- Click a file's header to open its full comparison, or double-click a line to open the file there. The heading above the files in the sidebar, or the overview's tab, returns to the same place.
- Click the arrow in a header to fold or unfold that file.
- Drag across lines, or Shift+click, to select them. **Ctrl+C** copies them without the `+` and `-` signs.
- **F7** and **Shift+F7** move between changes. The arrows, **Page Up**, **Page Down**, **Home** and **End** scroll.
- Files longer than 3,000 lines are cut short. Open them to see the rest.

### Use the branch panel

The panel starts closed. Quack remembers whether it is open for all projects, across branch switches and restarts. You can also run **Git: Toggle Branch Panel** from the command palette.

Drag the panel's top edge or header to resize it. Double-click either to reset it to half of the sidebar. Where it meets the sidebar's edge, one drag resizes both and a double-click resets both. Each project keeps its own height. Click the gear in the panel's header for the [Git controls](#sync-branches-and-remotes).

A commit you click opens above the panel in place of the file tree, and the graph stays visible. Press **Esc** to get the tree back. **Tab** moves between the tree and the graph, and **Esc** returns to the editor.

To search history, click the search icon in the panel's header, press **Ctrl+F** with the graph focused or run **Git: Search History**. The graph then fills the sidebar. Click the branch name to return to the panel, or press **Esc** in the list.

The panel is hidden in Git Changes, search results, a file's list of commits and SSH projects. From any of these in a local project, click the branch name to return to it.

### Author avatars

**Settings → Project tools → Git avatars** controls the graph, search results, file history, commit details and blame. Hover over an author in blame to see the name and email recorded in Git.

- **Local initials only** is the default. Quack draws initials in a consistent color without contacting an avatar service.
- **Disabled** hides avatars and makes no avatar requests.
- **Remote avatars** shows initials while Quack looks up visible authors. It tries the repository's Git host, then Gravatar, and keeps the initials if neither has a picture.

Quack picks the host from the `origin` remote, or from the first other remote on a supported host:

| Host | What Quack asks |
|---|---|
| GitHub | [Commits API](https://docs.github.com/en/rest/commits/commits#get-a-commit) |
| GitLab.com | [GraphQL API](https://docs.gitlab.com/api/graphql/) |
| Bitbucket Cloud | [Commits API](https://developer.atlassian.com/cloud/bitbucket/rest/api-group-commits/) |
| Codeberg and Gitea.com | Their Gitea-compatible commits API |
| Gitee | Its commits API |

Quack sends the host the repository name and a commit ID. If the host can't identify the author of a local commit, Quack checks the remote-tracking branches for a published commit with the same author email and tries its ID. Self-hosted servers and other hosts go straight to Gravatar.

For private repositories, Quack uses the credential Git has saved for that host, without prompting. For GitHub it first tries `GH_TOKEN`, `GITHUB_TOKEN` and the GitHub CLI login. If the host refuses the credential, Quack asks again without it. GitHub noreply addresses already contain an account ID or username, so Quack gets those pictures from GitHub whichever host the repository uses. Bots such as GitHub Actions show their app's logo in GitHub repositories.

If the host has no picture, Quack sends a [SHA-256 hash of the normalized email](https://docs.gravatar.com/rest/hash/) to Gravatar. When the host itself points to a Gravatar, Quack requests that one.

Remote mode stores image URLs and thumbnails in `quack/git-avatars` under the operating system's cache directory. Cached pictures work offline. Quack refreshes them after seven days and remembers missing pictures for six hours. Temporary errors get a shorter retry interval. Switching to either local mode cancels pending requests and leaves the disk cache in place.

To refresh an outdated picture, open **Settings → Project tools**, click **Clear caches** and press `Ctrl+,` to return to Git. With **Remote avatars** enabled, Quack looks up visible authors again without losing your place in history.

### Search history

Click the search icon in the branch panel to open **Search history**. The search covers the current revision and every known local and remote branch, including commits beyond the loaded graph. Matching text in commit subjects and IDs is highlighted. Select a result to inspect it. Click **X** or press **Esc** to clear the field and return to the graph. With the field empty, click **X** to close the history and return to the previous view.

| Query | Finds |
| --- | --- |
| `sidebar` | Text in a commit subject, message body or author name |
| `author:"Alex Lee"` | Commits by a matching author |
| `a3f19c` | Commit IDs starting with these characters |
| `file:cmd/quack/scroll.go` | Commits touching this path, relative to the repository root |
| `author:alex file:"old folder/file.go" scroll` | A combination of filters and text |

Paths are literal, even when Quack has a subfolder open. You can search either name of a renamed file. To follow the file through earlier names, use **Git History** on the file itself.

### Right-click in the graph

The menu depends on what you click:

- **A commit** — its message, hash or place in the graph. Check it out, create a branch or tag there, cherry-pick, revert or [edit](#edit-commits-with-an-interactive-rebase) it, or reset your branch to it. The menu also lists the branches and tags at the commit. **Copy Message** copies the full commit message. **Copy as Patch** copies text for `git am` or `git apply`.
- **A local branch.** Check it out, merge it, rebase onto it, rename it or delete it. Your current branch offers **Pull** and **Push** instead of the actions that make no sense for it. For another branch, **Fast-forward to** its upstream moves it without a checkout, and **Push** or **Publish** sends it from where you are. Fast-forwarding uses what you last fetched and changes nothing if the branch has commits of its own.
- **A remote branch.** Check it out as a local branch, fetch its remote, **Set as Upstream** of your current branch or delete it on the server.
- **A tag.** Check it out, merge it, push it or delete it.
- **+2** or a similar number lists the branches and tags without room in the row.

An arrow at the right leads to another menu or a question. The menu of a branch or tag leads to its commit. For repositories on GitHub, **Open on GitHub** shows a commit or a remote branch in your browser. A commit has to be pushed first.

### Compare commits or branches

Right-click a commit, branch or tag and choose **Compare with** your current branch. **Show Commits Not in** your branch lists what it is missing. For something your branch already contains, **Show Commits Since** lists what came after it.

To compare any two, right-click the first commit or branch label and choose **Select for Comparison**. The header shows your base. Right-click the target and choose **Compare with Selected**. A commit comparison shows the two snapshots directly.

For two branch labels, **Changes since split** compares the common ancestor with the target branch. Use the menu above the file list to switch to **Compare tips**. This includes changes unique to the base branch too. If Git cannot find a common ancestor, choose **Compare tips**.

### Check out a branch or commit

Click the down arrow beside the branch name in the status bar, or press **Ctrl+Shift+P** and choose **Git: Checkout Branch**. Type part of a branch name, then click a result or press **Enter** to switch. **Esc** cancels. The picker lists local and known remote branches even when their commits are outside the loaded graph. Use **Fetch** to update remote branches.

**Track remote** next to `origin/dev` means Quack will create a local tracking branch named `dev`. If both names point to the same commit, Quack shows just `dev`. If they differ, the picker marks `origin/dev` as **Detached HEAD**. Choosing it checks out its exact commit and leaves `dev` unchanged.

You can also right-click a branch label in the graph and choose **Checkout**. Choosing Checkout on a commit message or hash detaches HEAD, even when that row also has a branch label. Commits you make with a detached HEAD won't advance a branch.

Switching affects the whole repository. If you have unsaved edits, choose **Save All and Switch** or **Cancel**. Git carries compatible changes across and stops if switching would overwrite work. Press **Esc** to cancel a switch that takes too long. Some files may already have changed by then. Files already saved remain saved. If switching would leave a detached commit behind, **Create Branch and Switch** lets you name a branch for it before continuing.

The branch panel stays open after a switch.

### Compare and restore a file

Right-click a file in the local file tree and choose **Git History**. The sidebar lists the commits that changed that file on the current branch, following renames Git detects. Use **↑** and **↓** to preview each revision or click anywhere on a commit, including its hash. Press **Enter** to move focus into the preview. Your branch stays checked out.

Git comparisons open in one of three views. Pick **Unified**, **Split** or **Gutter** in the bar above the text. In file history, the selected revision is read-only and your editable draft sits beside or below it. You can select text, **Find** and **Copy** in either version. The panes scroll together and differences update as you type. Switching revisions keeps you near the same code. Use **F7** and **Shift+F7** to move between changes. Press **Esc** to return to the file tree.

**Split** shows one version in each pane. **Unified** stacks them in one column. Removed lines are marked **−** and sit above their replacements, marked **+**. The gutter shows the old line number, then the new one. Editing, selecting, staging and restoring work the same way. Until you choose, Quack uses **Split** when each pane fits about 48 characters and **Unified** otherwise.

To compare two historical versions, right-click one revision and choose **Select for Comparison**, then right-click another and choose **Compare with Selected**. Both versions are read-only. Quack shows both paths if the file moved.

Quack remembers your choice across Git comparisons and restarts. Picking the view the window would use anyway makes it automatic again. The normal editor keeps its usual change markers. In file history's **Gutter** view, click a marker to see the corresponding lines from your draft.

The minimap on the right marks changes across the file. In **Gutter** it includes expanded changes. In **Split** it shows both versions in aligned columns when each pane has room for 80 characters. Otherwise, colored markers appear beside the scrollbar. Click or drag the minimap to scroll without moving the caret or losing focus in the history list.

- **Restore This Change** replaces one block in the draft. Click it in the expanded change or right-click a gutter marker. Undo works immediately. Save when ready.
- **Restore File to This Revision** is in the commit's right-click menu. Confirm **Restore and Save** to replace the entire file at its current path and save immediately. **Undo** brings back your previous draft. Save again to put that draft on disk.

Neither action stages changes. Comparisons support text files up to 32 MiB per side and 500,000 line breaks combined. A deletion has no file to restore.

### Trace a line with Git blame

Right-click in a local working file or open the command palette. **Toggle Current Line Blame** shows the author, age and subject beside the primary caret line. With word wrap off, scroll right past the end of the line with **Shift+wheel** or a sideways swipe to read the annotation. Diagnostics take priority. **Toggle File Blame** adds an author and age column in the gutter. It also works with line numbers hidden. Both settings start off and work independently.

New or modified draft lines show **Uncommitted**. Click a committed annotation to inspect the original file and line in the commit that changed it. Press **Esc** to return to your draft. Blame supports text files up to 32 MiB.

## Sync branches and remotes

Open a local Git project and click the branch name for the **branch panel**. Click the gear at the top left to show or hide the sync controls. The time of the last fetch appears beside the commit count, after a download icon, when there is room. Progress appears there too, and the gear becomes a **Cancel** button while an operation can still stop. The controls also appear when saved local work needs your attention, and **Git Changes** then shows a button to resume it. On narrow sidebars, open **More** for Pull and Push. A branch that was never pushed shows **Local only**. In a project without any remote, the gear opens a menu instead. Projects opened as SSH folders use a separate file service. For Git sync, open a local clone, which can use an SSH or HTTPS remote.

| Control | What it does |
| --- | --- |
| **↑** | Inspect outgoing commits and changes since the split with the Push destination. |
| **↓** | Inspect incoming commits and changes since the split with the Pull upstream. |
| **Fetch** | Update the locally known branches of one remote or all remotes. Leave your files in place. |
| **Pull** | Fetch the selected upstream and integrate its commits into the current branch. |
| **Push** | Review commits and the destination, then confirm publication. |
| **More** | Merge, rebase, amend, undo and stash. Manage branches, remotes, tracking, publishing and remote deletion. |

The menus group related actions under headings and show branches, tags and commit IDs in the colors of the graph. The arrow at the right of an action means it asks for more before it does anything, and red marks actions that can lose work. Type to filter a menu. Short menus show the field once you start typing.

The counts use locally known commits. A dash means Quack cannot calculate a count yet. **Git auto-fetch** starts off. Enable it in Settings and set **Fetch interval** in minutes. The default is five minutes. Automatic fetches run while the project has focus. If a background fetch fails, check the connection and use a manual Fetch to retry.

### Manage branches

Right-click a commit or branch in History and choose **Create Branch Here**. Enter a name, then use **Checkout** separately if you want to switch. Right-click a local branch to rename or delete it. Renaming a local branch leaves its name on the server unchanged. Git protects branches in use by another worktree.

Deleting an unmerged branch can leave commits without a branch name. Review the commits missing from the current branch first. Force deletion requires typing the name. **Delete Remote Branch** is a separate action. Select the remote and branch, review the target and type the branch name to confirm. The local branch remains.

### Merge or rebase a branch

Right-click a branch label in the graph and choose **Merge … into** your current branch, or **Rebase** your branch **onto** it. Right-clicking a commit message uses the branch at that commit. On a commit without a branch you can still rebase onto it. You can also choose **More → Merge Branch** or **Rebase onto Branch**, or run **Git: Merge Branch** and **Git: Rebase onto Branch** from the command palette.

If your branch has no commits of its own, a merge can **Fast-forward** to the other branch or **Create a merge commit**. Otherwise select **Review before committing merge** to inspect the staged result and edit the message first.

A rebase replays your commits with new IDs. The menu says how many it replays, how many of them you already pushed and whether it flattens merges. After rebasing pushed commits, use **Force Push with Lease**.

If local changes are in the way, **Stash & Merge** and **Stash & Rebase** work like [Stash & Pull](#pull-and-protect-local-work). Conflicts work the [same way too](#resolve-and-resume).

### Edit commits with an interactive rebase

Right-click a commit on your branch and choose **Interactive Rebase from Here** to edit it and everything after it. **More → Interactive Rebase** or **Git: Interactive Rebase** in the command palette starts with the commits you haven't pushed yet, or with the last ten. To move them at the same time, choose **Rebase … onto** another branch, then **Interactive rebase**.

To change a single commit, right-click it and choose **Edit Commit**, then **Reword**, **Squash**, **Stop at** or **Drop**. The list opens with that step filled in.

The commits take the place of the file tree, oldest first. Nothing changes until you click **Start rebase**. Click a commit to read it in the editor, and drag it to change the order. Click the action at its left to choose another, or press its key:

| Key | Action |
| --- | --- |
| **P** | Pick: keep the commit |
| **R** | Reword: change its message |
| **E** | Edit: stop after it to change its files |
| **S** | Squash: join it with the commit above and edit their message |
| **F** | Fixup: join it with the commit above and drop its message |
| **D** | Drop: remove the commit |

**Up** and **Down** select a commit, and **Alt+Up** and **Alt+Down** move it. **Tab** switches between the list and the message below it. **Ctrl+Enter** starts the rebase. **Escape** cancels, and asks first if you changed the list.

The line above the buttons says what is missing, or how many commits you already pushed would be rewritten. After rebasing those, use **Force Push with Lease**. The list can't include merges, so start after the last one.

At an **Edit** stop, change and stage files, then click **Continue** to add them to the commit. Conflicts and local changes that are in the way work the same as in [any other rebase](#merge-or-rebase-a-branch).

### Cherry-pick or revert a commit

Right-click a commit from another branch and choose **Cherry-pick** to apply its changes to the current branch. For a commit already on your branch, choose **Revert** to add a new commit that undoes it. For a merge, pick the parent to compare it with. Parent 1 is usually the branch that was merged into.

Unrelated edits that aren't staged can stay. If the commit changes nothing on your branch, choose **Skip This Commit** or **Abort**. Quack also picks up a cherry-pick or revert that you started in a terminal.

### Amend, undo or reset

Click the **pencil** beside the checkmark in the commit field to amend the last commit. Its message replaces your draft. Edit it, stage more changes if you like, then commit. Click the pencil again to stop amending and get your draft back. Quack also stops when another commit arrives on the branch.

Choose **Undo Last Commit** in the menu of the newest commit to take it apart. Its changes are staged again and its message is back in the field.

To go back further, right-click a commit and choose **Reset … to Here**:

- **Keep changes staged** and **Keep changes unstaged** leave your files alone. The changes from the commits after it become local changes.
- **Reset files too** makes your files match the commit. If you have local changes, you can **Stash them first** or **Discard them**. Discarding asks you to type the name of the branch. Quack never overwrites an untracked file.

The notice shows the ID your branch had before. To go back, run `git reset` with that ID in a terminal. Quack warns you when a commit is already pushed. **More** and the command palette also have **Amend Last Commit** and **Undo Last Commit**.

### Discard changes to a file

Right-click a file under **Unstaged** and choose **Discard Changes** to return it to its staged version, or to the last commit if nothing is staged. The confirmation tells you when the file also has unsaved edits. **This can't be undone.** New files have **Delete** instead, which moves them to the Trash.

### Tag commits

Tags are gold in the graph. Right-click a commit and choose **Create Tag Here**. Type a name, then create a plain tag or one with a message. The menu of a tag can also **Push** it to a remote and **Delete** it from this computer. Quack never replaces or deletes a tag on the server.

You can merge a tag, or check it out with a detached HEAD. The branch picker lists tags last. A tag on a commit that no branch has doesn't appear in the graph, only in the picker.

### Stash changes

Choose **More → Stash Changes** or run **Git: Stash Changes** to set all your local changes aside. You can include untracked files and add a message. Files with unsaved edits are saved first, and the menu says how many.

**Stashes** in the same places lists what you put aside, including the stashes that Quack or a terminal made. Pick one to:

- **Apply** it and keep the stash, or **Pop** it to drop the stash as well. What was staged is staged again when possible. When it isn't, **Pop** keeps the stash.
- **Inspect** its changes in the editor. **Inspect Untracked Files** shows the new files in it.
- **Create Branch** from the commit you made the stash on. The changes go there and the stash is dropped.
- **Drop** it. The notice has its ID, in case you need it back.

If a stash conflicts with your files, it stays in the list and the conflicts appear [in the sidebar](#resolve-and-resume). Drop it once you have resolved them.

### Configure remotes and publish

Use **More → Manage Remotes** to add, edit, rename or remove a remote. Removing a remote disconnects this repository from it. The server repository remains intact. Keep tokens and passwords out of URLs.

Fetch the branches first. Use **Set Pull Upstream** to choose where updates come from. Use **Set Push Destination** to send work elsewhere. For example, pull from `upstream/main` and push to `origin/topic`. Quack stores the Push remote in Git's branch configuration and the destination branch in `branch.<name>.quackPushBranch`. Other clients may use a different Push branch.

For a new branch, choose **Publish Branch**, select the destination and choose whether to set an upstream. Confirm the outgoing preview. If another client updates the destination after review, fetch and compare again. **Force Push with Lease** can remove commits from the server branch. Review both sides and type the destination branch name. Quack checks the server against the exact commit you reviewed, even if a background fetch ran afterward.

Manual transfers use your Git credential helper and SSH agent. Quack can also ask for a username, token or key passphrase. Secret input is masked and excluded from project sessions. Use **Escape** to cancel a prompt. Verify new SSH hosts using your usual SSH client. If Push stops before confirmation, choose **More → Check Push** to read the server branch without resending the update. Quack compares it with the original and requested commits. Fetch the destination to refresh local counts and inspect its history. If publishing was interrupted, check the upstream setting too.

### Pull and protect local work

Pull advances the branch immediately when a fast-forward is safe. Unrelated edits remain in place. When both sides have new commits, choose **Merge** to join the histories or **Rebase** to replay your local commits with new IDs. A clean merge commits automatically. Select **Review before committing merge** to inspect the staged result and edit the merge message first.

**Stash & Pull** sets local work aside when needed. Affected drafts stay unsaved unless you tick **Save files before stashing**. Save drafts over 64 MiB before stashing. Select the untracked files to include. Quack preselects paths the update would overwrite. An unchecked collision stops the update. Move any blocking ignored files yourself. If a second Quack window has unsaved work in the same working tree, protect that work there before retrying.

### Resolve and resume

Files that Git could not merge are listed under **Merge conflicts** in the sidebar, above the branch panel. In **Git Changes** the list is at the top. It covers the whole repository, including files outside an open subfolder. The number beside a file counts its open conflicts. Resolved files keep a check mark until the merge ends.

Click a file to open it in the editor. The current and incoming versions appear side by side with their lines aligned, above the editable **Result**. In a rebase they are the updated branch and the commit being replayed, in a revert the current version and the one without the commit. The buttons say so. Current changes are green and incoming ones are blue, with the changed words marked. Lines you wrote yourself have a yellow edge. Scrolling one half shows the same place in the other. Drag the bar between them to resize both.

| Action | Button | Shortcut |
| --- | --- | --- |
| Take one version of a conflict | **Use current** or **Use incoming** | Alt+1 or Alt+2 |
| Take both versions | **Use both** | Alt+3 |
| Go to the next or previous conflict | The arrows beside the count | F7 or Shift+F7 |
| Save without resolving | **Save** | Ctrl+S |
| Save and stage | **Mark resolved** | Ctrl+Enter |

After **Mark resolved**, the next file with conflicts opens. The buttons above apply to the conflict at the cursor. Each conflict in the result also has its own **Current**, **Incoming** and **Both**. You can edit the result like any other text.

- The tab stays open when you open other files, and the next conflict you click takes its place. Double-click the file in the list or its tab to keep the tab. Merge tabs close after a restart, but the results stay.
- **Undo** or **Ctrl+Z** takes back the last choice or edit.
- Closing the tab, pressing **Escape** in a temporary one or opening another file keeps unfinished work. If the file has changed on disk since then, the editor opens the current file. Your earlier result stays in the menu at the top right of the conflict list as **Save a copy** until the merge or rebase ends.
- If one side deleted a file that the other changed, the deleted text appears in red beside the changed version. Choose **Delete file**, or edit the result and choose **Keep file**.
- Choose a whole version for a binary file. When restoring an unsaved draft, Quack saves the kept version to disk if the incoming file was deleted or a binary file changed length. For a conflicting rename, choose the destination or keep both paths. Resolve submodule revisions externally and refresh.
- Click **Continue** below the list after resolving every file. The branch panel shows which rebase step is active. A later commit may need another decision. If you continue in a terminal instead, look at the commit message there: it can still hold the list of conflicts Git added. **Abort** abandons the current integration and its conflict resolutions. During a rebase, cherry-pick or revert, **Skip This Commit** in the menu at the top right of the list leaves out the commit it stopped at. It is not offered when the rebase stopped to edit a commit.
- After integration or abort, Quack restores staged changes, saved edits and unsaved drafts separately. A file can need more than one decision. If an incoming tracked file occupies a stashed untracked path, restore your copy beside it or merge the text as an unstaged edit.

After closing the editor, reopen the same project and use the sidebar to resume. Quack checks the operation against Git. It stores the original file versions and unfinished results privately under `quack/git-sync` in the [state directory](#drafts-and-recovery). Recovery files can contain source text and unsaved edits. If you finished the merge or rebase in a terminal, use **Save a copy** to keep an unfinished result before restoring local work. If a restored file or staged version has changed since the last checkpoint, Quack stops. Keep the backup and stash while reviewing those changes. Use **Save a copy** in the same menu for the versions it has not put back, then **Discard preserved work** to end the recovery. Your stash stays, but it does not hold unsaved drafts. If you made a newer stash during the operation, Quack leaves both stashes in place. A conflict during restoration can occur after the branch has already updated. Resume the local work instead of repeating Pull.

## Stage and commit changes

**Unstaged** shows changes in the open folder. **Staged** shows everything ready to commit in the repository, including changes staged in a terminal or outside the open folder. Short lists sit together. Long ones share the space and scroll separately. Click a heading to collapse or expand its list.

A partly staged file appears in both sections. For example, if the last commit has `height=100`, the staging area has `height=120` and your draft has `height=140`, the two entries show different comparisons.

| Section | Left | Right | Click a change marker in Unified or Split |
| --- | --- | --- | --- |
| **Unstaged** | Staged version, `120` | Editable draft, `140` | **Stage This Change** includes the full replacement. **Restore This Change** puts `120` back in the draft. Undo returns it to `140`. |
| **Staged** | Last commit, `100` | Staged version, `120` | **Unstage This Change** returns the staged value to `100`. Both panes are read-only and the draft stays at `140`. |

- Click **+** beside a file in the sidebar to stage it or **−** to unstage it. You can also right-click and choose **Stage File**, **Unstage File** or [**Discard Changes**](#discard-changes-to-a-file). Use these actions for binary files or files beyond the text preview limits.
- If a file differs from its staged version only in its line endings or the final newline, there is no change to click and the heading says **Line endings differ**. Stage the whole file to include it.
- Select changed lines and right-click **Stage Selection** or **Unstage Selection**. **Ctrl+click** combines separate red and green lines across the panes. For a replacement, include both the old lines to remove and the new lines to add. Selecting only a green line keeps the old text.
- If the file has unsaved edits, Quack asks before saving the whole file. Only the chosen changes enter the staging area. Restoring a block edits the draft without saving or staging it.
- In **Gutter**, click a marker in the working file to see removed lines. Drag over the red lines to select individual deletions, or right-click a deletion marker and choose **Stage Deletion**.

Type a message at the bottom of the tree. **Enter** adds a line. Click the **checkmark** in the corner of the message field or press **Ctrl+Enter** in it to commit the staged changes. The checkmark lights up when there is something to commit. Point at it to see how many files it includes. During a merge, rebase, cherry-pick or revert it continues the operation. A merge uses your message. The others keep the original ones. If Git rejects the commit, the message stays in the field. If a hook or filter takes longer than two seconds, the checkmark becomes a red **×**, which stops the running commit or staging operation. A commit that Git has already created stays.

## Git changes in the gutter

In Git Changes the gutter compares the working file with the staged version. In the normal tree it compares the file with the last commit (`HEAD`), including staged, unstaged and unsaved edits. A green bar marks added lines, a gold bar marks replacements and a red triangle marks a deletion between lines. These markers also work with line numbers hidden.

Click a marker to see that change inline. Red rows show the old text and green rows show the editable text. Click the header or press **Esc** to close the diff. Clicking a line number still selects the line.

Choose **Restore from Last Commit** or **Restore from Staged** in the palette, or click **Restore HEAD** or **Restore staged** in the expanded header. This replaces one change in the draft. The saved file and staging area stay untouched. Undo reverses the restore. If the staged version has multiple changes in that range, close the header and put the cursor on the one to restore.

Quack runs comparisons in the background. For tracked files larger than 32 MiB, save to refresh the gutter. Quack skips previews with more than 32 MiB of removed text or 250,000 changes.

## Settings

Click the gear beside Minimize or press `Ctrl+,` to open Settings. Press `Ctrl+,` again or click **Back to editor** to resume editing.

The tabs in the title bar group the settings. Click one, press `Ctrl+Tab` or `Ctrl+Shift+Tab` for the next or previous, or `Ctrl+1` through `Ctrl+5` to pick one by position.

| Tab | Settings |
| --- | --- |
| **Appearance** | Color theme, fonts and sizes, scale and line height, with a preview |
| **Editor** | Line numbers, current line highlight, ligatures, word wrap, indent guides, caret and minimap |
| **Shortcuts** | Keyboard mode, shortcut presets and a [shortcut for each command](#custom-shortcuts) |
| **Scrolling** | Overscroll, scrolling past the last line, speed and smoothing |
| **Project tools** | Language servers, semantic highlighting, Git auto-fetch, avatars and clearing caches |

**[Keyboard mode](#keyboard-mode)** switches between Regular, Vim and Emacs.

**Clear caches** resets the window's display caches and deletes saved Git avatars and failed lookups across projects. Quack rebuilds the caches as needed. Your preferences, open tabs, drafts and undo history stay intact.

**[Language servers (LSP)](#language-servers)** checks supported files for errors and warnings, shows details on hover and adds navigation and rename actions to the right-click menu. It’s off by default.

**[Semantic highlighting](#language-servers)** lets the active language server refine the colors of functions, methods and types. It defaults to on. While LSP is off, the switch is inactive and shows whether your choice is saved for later.

**Indent guides** draw a vertical line for each indentation level using the file's tab size. They follow spaces and tabs and continue across short gaps. Quack estimates nesting from whitespace and looks at most eight lines and 512 bytes in either direction to bridge empty lines.

**Minimap** shows an overview of the file and its Git changes along the right edge. Click to jump or drag the highlighted area to scroll without moving the caret. It's on by default. The editor shows a scrollbar instead when the minimap is off or would leave less than about 60 columns for unwrapped lines. Set its width from 64 to 176 pixels beside the switch in Settings.

Quack samples up to 1,024 lines and the first 100 columns of each line in the background. Colors are approximate. Scrolling reuses the cached overview.

**Smooth caret blinking** fades the 1.5 px text caret in and out over a 1.2 second cycle. Turn it off for a sharp blink. In either mode, the caret stays visible while you type or scroll and rests fully visible after 10 seconds of inactivity.

**Scroll speed** sets the distance. At the default **1.00**, a wheel step at normal speed moves 64 logical pixels. Try **0.50** for half the distance or **2.00** for twice as far. Set it to **0.00** for one immediate line per wheel step. Native pixel gestures still follow your fingers at zero.

**Smooth factor** sets how quickly the view reaches its target. Lower values ease in more gradually. The default is **0.30**. Set it to **1.00** for immediate movement at your chosen speed.

**Adaptive power** appears after Quack receives whole wheel steps. At **1.00**, the first step moves at 0.10× speed. Steps 30 ms apart move at normal speed. Quicker swipes can reach 3×. Higher powers make the difference between slow and fast swipes more pronounced. Set power to **0.00** for fixed speed. Fractional wheel input and native pixel gestures bypass this adjustment automatically.

Drag a slider or use the minus and plus buttons for 0.01 increments. Speed ranges from 0 to 10, smoothing from 0.01 to 1 and power from 0 to 2.

**Overscroll bounce** lets you pull past an edge with increasing resistance. The content springs back when you stop. This works independently of smoothing and never changes the saved position beyond the edge.

**Scroll past last line** lets you scroll until the last line sits at the top of the editor. It's on by default. Turn it off to stop when the last line reaches the bottom of the window.

**Interface font** and **Code font** are separate, each with its own size from 10 to 36 px in steps of 0.5. **Interface size** applies to tab titles, the file tree, search results and every text field. Above 16 px it also enlarges the Git graph and file history, which then hide the commit hashes in a narrow sidebar. Buttons, menus and the status bar use the interface font but stay compact. **Code size** applies to the editor. If you upgrade, the interface keeps the size you had. **Line height** and project zoom affect only the code. Changes apply immediately and are saved across projects in `quack/settings.json` under the system config folder (usually `~/.config` on Linux and the BSDs, `~/Library/Application Support` on macOS and `%AppData%` on Windows). Set `XDG_CONFIG_HOME` to an absolute path to override it. If Quack can't read the file, for example after a typo in a hand edit, the next change of a setting keeps it as `settings.json.bad` and writes a new one. Code zoom is saved separately per project until the default size changes. `Ctrl+0` returns to the configured code size.

## Scaling and fonts

Quack uses the desktop's Xft DPI on X11, including GNOME text scaling. It also accounts for the ratio between SDL window units and OpenGL pixels. Glyphs are rasterized at the target resolution. Restart after changing desktop DPI.

**Settings → Appearance → Scale** makes everything larger or smaller, from 75% to 400%. It applies immediately to this window and to windows you open later, as far as the display has room. **Auto** follows the desktop and is one of the steps: at 100% on macOS and Wayland, which already scale the window themselves, otherwise at the desktop's scale. `QUACK_SCALE=1.5 ./quack .` overrides the setting for one launch and the windows opened from it.

Quack uses system fonts. Settings lists installed fonts from system font folders on macOS and Windows or via `fc-list` on Linux and the BSDs. **Code font** lists only monospace fonts. A saved font takes precedence. On Linux and the BSDs, the default code font tries `QUACK_FONT`, earlier font overrides, JetBrains Mono in your user font directory, Fira Code, DejaVu Sans Mono and finally the Fontconfig monospace match. Set `QUACK_FONT` to a monospace TTF file if your font lives elsewhere. Older Go Mono selections use an installed copy or fall back to **Default**. The default interface font is DejaVu Sans, the system sans-serif match or the code font. Titles use the bold file of the interface font. Quack thickens fonts that have none, including variable fonts.

**Code ligatures** lets fonts such as JetBrains Mono and Fira Code draw operators like `->`, `=>` and `!=` as joined symbols. You can still select and edit each character. Turn this off in Settings to see the individual characters.

Install **Noto Color Emoji** for color emoji in code, tabs, search and the file tree. In the editor, emoji and wide East Asian characters occupy two cells. A letter and its combining accents move and delete together. Quack tries installed fallback fonts for missing glyphs. Install a font covering the scripts you use, such as Noto Sans CJK or Noto Sans Hebrew.

The editor displays Hebrew words and phrases right to left within the code grid. Numbers and code punctuation keep their positions. Copying, saving and keyboard navigation follow the original text order. Lines longer than 16 KiB stay in source order so scrolling can read just the visible text. Full bidirectional paragraph layout and shaping across letters are unsupported.

## Syntax highlighting

Quack detects the language when you open or rename a file. Check the status bar to see what it picked. Quack covers the languages in the [2026 Stack Overflow Developer Survey](https://survey.stackoverflow.co/2026/technology/data) with lightweight rules for keywords, types, literals, comments and calls.

| Area | Languages and formats |
| --- | --- |
| Systems | C, C++, Go, Rust, Zig, Assembly, Odin, Ada, Objective-C |
| Applications | C#, Java, Swift, Kotlin, Dart, Scala, Groovy, F#, Visual Basic, VBA, Delphi, GDScript |
| Scripting | Python, MicroPython, Bash and other shells, PowerShell, PHP, Ruby, Lua, Perl, Nix |
| Data and science | SQL, R, MATLAB, Julia, Fortran, Mojo |
| Web | JavaScript, TypeScript, JSX, TSX, HTML, CSS, SVG, XML, Vue, Svelte, Markdown |
| Other languages | Clojure, COBOL, Elixir, Elm, Erlang, Gleam, Haskell, Lisp, OCaml, Prolog, Solidity, GLSL |
| Configuration | JSON, YAML, TOML, Dockerfile, Makefile |

Scripts without a recognized extension can use a shebang such as `#!/usr/bin/env python3`. MicroPython uses Python rules. For ambiguous extensions, Quack checks the first 512 bytes for Objective-C markers in `.m` files and Prolog rules in `.pl` files. The defaults are MATLAB and Perl.

HTML and SVG support embedded CSS and JavaScript. Markdown highlights headings, lists, emphasis, links and code. Give a fenced block a language tag such as `rust`, `go`, `python`, `cpp`, `c#`, `swift` or `tsx` to highlight the code inside.

Highlighting is approximate. Quack looks back at most 8 KiB for context, so a jump into a long comment or code block can miss its opening marker. Lines over 1 KiB are highlighted near the visible columns only. If Quack can't identify a language by filename, extension or shebang, it displays the file as plain text without syntax highlighting.

## Drafts and recovery

Project state lives under `$XDG_STATE_HOME/quack` (by default `~/.local/state/quack`). It contains tab paths, the IDs of commits you had open, search and find text, an unfinished commit message, selections, scroll positions, expanded folders and a compact record of outstanding edits. It can contain private code. Quack checkpoints edits periodically and writes the session again on normal exit.

Quack reads existing settings and reuses earlier project folders so your drafts and session locks stay available after an upgrade.

When an original changes, Quack tries to relocate each edit using the surrounding text. Ambiguous changes stay in the log and block saving that file. Review them with Ctrl+Shift+R. You can copy the inserted text, insert it at the current selection or discard that pending change.

If a file moves or disappears, its tab title turns red with a strikethrough. The draft log cannot restore an entire deleted original. Restore the file at its old path and press `Ctrl+R` to refresh the tab.

Save runs in the background. You can save again while a write is in progress. Quack queues the latest requested revision of each tab. Later edits stay in the draft until you save again. Quack waits for outstanding writes when you quit.

Quack keeps a leading UTF-8 byte order mark outside the editable text and writes it back on save. Copying the first line or editing a CSV header leaves the mark in place. Binary mode exposes the original bytes.

Quack writes and flushes a temporary file in the same directory and checks for external changes before replacing the original. This requires free space for the new contents. Local Unix saves preserve ownership and permissions. Quack copies extended attributes on Linux and macOS and user attributes on FreeBSD and NetBSD. Windows uses the system file replacement API.

On ext4, saves of files of 4 MiB or more appear before they are flushed. Quack first flushes a record of the edits, up to 4,096 changes and 256 KiB of removed and added text. If the power fails before the file is on disk, the next launch rebuilds it from the original and the record. Until then, other programs may see an incomplete file. Larger edits, and files with a UTF-8 byte order mark, return to the original instead.

**Hard-linked files** keep their shared inode so every name sees the edit. Files you may write but not recreate with the same owner and metadata, such as another user's file shared through a group, are also written in place. Quack stages a backup of the original before writing in place. Allow space for both copies. This write is not atomic. Other processes may see a partial write, and a system interruption can leave an incomplete file. If both writing and rollback fail, Quack keeps the backup and reports its location.

## Verification

Run `make test` for race-checked unit and integration tests plus Go vet. It splits the editor's tests between processes, two for each CPU core. Set `QUACK_TEST_JOBS=4` to choose their number, or leave it empty to use one process.

To measure editing with 1 to 262,144 cursors, run the following command. It reports splitting, typing, Undo, looking up cursors for 40 visible rows and reopening a draft in microseconds. The viewport measurement excludes drawing. Bytes allocated cover the entire workflow.

```sh
go test ./cmd/quack -run '^$' -bench '^BenchmarkCursorWorkflow$' -benchmem -benchtime=5x
```

The optional GPU test creates a visible fullscreen window. It needs a hardware-accelerated desktop and approximately 1 GiB of scratch space on a filesystem that supports sparse files. The project includes 10,000 small files, a normal source file, seven million lines of code, a separate single-line file and a sparse 5 GiB binary.

```sh
scratch=$(mktemp -d)
QUACK_GENERATE_FIXTURE="$scratch/project" go test ./cmd/quack -run '^TestGenerateFixture$' -count=1
QUACK_BENCH="$scratch/project" go test ./cmd/quack -run '^TestGPU$' -count=1 -v
```

The benchmark reports startup and click-to-view times through buffer swap. It scrolls, types and undoes edits during indexing, then measures 20 keystrokes and 180 scrolling frames during project search for each file. A zero overlap count means no background indexing was observed. Slow frames exceed 25 ms. Resident memory is measured on Linux. Check the renderer name to distinguish hardware from software rendering. The benchmark leaves the generated project in the scratch directory for repeat runs.

See the [word wrap measurements](word-wrap-benchmarks.md) for before-and-after results. To repeat them, reuse the fixture above. The first test measures typing, movement, selection, resizing, zoom, tab switching and Git views in an isolated project. Set `QUACK_EDITOR_BENCH` to `plain`, `wrapped` or `toggled` (on and then off). The second test measures vertical scrolling during search and exact jumps into the 500 MiB line.

```sh
QUACK_EDITOR_BENCH=wrapped go test ./cmd/quack -run '^TestEditorPerformance$' -count=1 -v
QUACK_BENCH="$scratch/project" QUACK_WRAP_BENCH=1 go test ./cmd/quack -run '^TestWrapPerformance$' -count=1 -v
```

For a fresh window, see [Linux memory measurements](linux-memory.md) for a breakdown of resident, shared and private memory and a way to repeat the measurement.

## Releases

Linux and BSD archives include a `quack/share` tree for packagers. Install it under the same prefix as `bin/quack` so the desktop can find `quack.desktop` and the hicolor SVG and PNG icons. The packaged launcher runs `quack` from the desktop’s `PATH`. Windows builds embed a multi-size icon in `quack.exe` for Explorer and shortcuts. The macOS bundle includes the layered icon and a legacy `.icns` file.

The [test workflow](../.github/workflows/tests.yml) runs the Linux test suite on x86-64 for pull requests and pushes to `main`, with the SDL3 package of Ubuntu 26.04. When they pass on `main`, [semantic-release](https://semantic-release.gitbook.io/) reads the commits since the last tag and picks the next version. A `feat` or a breaking change raises the minor version, and a `fix` or `perf` raises the patch version. Other types alone don’t start a release. It pushes the tag and drafts the notes. [Free AI Release Notes](https://github.com/pacnpal/free-ai-release-notes) then rewrites them using the `OPENROUTER_API_KEY` repository secret, which sends the commit messages, author names, file names and pull request titles to OpenRouter. If that fails, the notes from semantic-release stay. [Release Changelog Builder](https://github.com/mikepenz/release-changelog-builder-action) adds a **Contributors** section that credits the author of each merged pull request, apart from the maintainer and bots. The job then starts the [release workflow](../.github/workflows/release.yml) on that tag. You can edit the draft while it builds. This builds native archives for Linux, macOS, Windows, FreeBSD, NetBSD and OpenBSD. The [desktop tests](gui-testing.md) check the unpacked applications and report any limits on native input or capture. It also installs the Linux `.deb` and `.rpm` packages in clean Ubuntu, Debian and Fedora containers. Once every platform passes, the workflow adds all twelve archives, the Linux packages and their SHA-256 checksums to the draft and publishes it. It then points the website at the new version and opens a pull request for the [package recipes](../packaging/README.md).

If a build fails, the release stays a draft. Re-run the failed jobs to finish it. To release a version by hand, push a tag such as `v0.11.0`. That leaves a draft for you to review and publish, without updating the website or recipes. While Quack is below 1.0, breaking changes don’t start 1.0.0. To change that, remove `releaseRules` from [`.releaserc.json`](../.releaserc.json).
