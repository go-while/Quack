# Quack Extensions

Extensions add commands, sidebar views and pages to Quack. They can also add [language servers](#language-servers). They are written in TypeScript and need no Node.js to build or run. **This is an early version**, and the API can still change.

Quack never waits for an extension. It reads their manifests after the first frame and starts one when you run its command or open its view. Opening, editing and saving files don't involve extensions.

## Use an extension

Open **Settings → Extensions** or choose **Extensions: Manage** in the palette.

- **Discover** searches names, IDs, authors, descriptions, repositories and categories as you type. Use **Ctrl+F** to return to the search field. **Details** shows the README, screenshots, license, API version and repository. **Install** downloads the exact registered commit. Check the source and permissions before agreeing.
- **Installed** lists local folders and Git installations. Inspect permissions, allow the extension in a project, update it or remove it.
- **Updates** shows higher registered versions for the same repository and a compatible extension API. Check the changes and approve each update individually.

Quack reads its local index when you open Extensions and refreshes it in the background. **Reload** refreshes it again. Search and previously loaded images work offline, even if a refresh fails. An offline index can be out of date. **Clear caches** in Project tools removes cached indexes and images.

**Registries** lists sources and their availability. Add up to eight HTTPS index URLs, including registries reachable on a private network. Use direct URLs without credentials, redirects, escapes, queries or fragments. They are saved in the `Registries` array in `extensions.json` beside `settings.json`. The [official registry](https://quackeditor.com/extensions/registry.json) comes first, followed by custom registries in the order added. For duplicate IDs the first entry wins. An explicit delisting reserves the ID against lower priority sources. Choose **Remove** next to a custom URL to stop using it.

The source tells you which registry listed the extension. Anyone can submit an extension to the official registry. **A listing does not guarantee safety.** Review the publisher, code and permissions. A Git URL or folder that doesn't match a listing is unlisted.

### From the website

[Browse the directory](https://quackeditor.com/extensions/) on any device. On desktop, **Install in Quack** opens a link such as `quack://extensions/install?url=https%3A%2F%2Fgithub.com%2FQuackEditor%2Fquack-ext-issues.git`. The directory includes the ID, version and full commit. Quack asks before downloading, then checks the manifest and asks before installing. If no local project is open, choose one first. Phones and tablets show a preview with no installation controls.

The packaged Linux and BSD desktop entry registers the scheme. For a local binary, use `quack -install-desktop`. The macOS application bundle declares it. On Windows run `quack.exe -install-protocol` once for the current user. If your desktop doesn’t handle links, expand **Install from Git** on the extension page, copy the Git URL and use the command below.

### From Git or a folder

Open the command palette and choose **Extensions: Install from Git**, then enter the address of a repository, such as `https://example.com/name/extension.git` or `git@example.com:name/extension.git`. Quack downloads and builds the extension, then shows where it comes from and what it can do. Nothing is installed until you agree. The commands appear in the palette under the extension's name. You can give them shortcuts in Settings. An extension can suggest some, which only work while nothing else uses the key.

The first time you use an extension in a project, Quack shows what the extension can do and asks you to allow it. It asks again if an update wants more. Extensions don't work in SSH projects.

After changing an extension's files, choose **Extensions: Reload**. To stop a command, choose **Extensions: Cancel Running Commands**.

**Settings > Extensions** lists the installed extensions and any problems. **Permissions** shows what an extension can do. You can allow or stop an extension in the current project there, after Quack shows everything it asks for.

### Install, update and uninstall

- **Install from Git** copies the latest commit of the repository's default branch. A registry install uses its recorded commit instead. The copy stays at that commit, and Quack never updates an extension by itself.
- **Update** in **Settings > Extensions** checks the registered release, or the default branch for an unlisted extension, and shows the new version and any new permissions. If you go on working during the download, Quack doesn't interrupt you. Choose **Extensions: Finish Installing** when you are ready.
- **Uninstall** removes the files, the extension's stored data and its logins.

To stop a download, choose **Extensions: Cancel Running Commands**.

You need Git. For a private repository, it uses your credential helper or SSH key, and Quack doesn't ask for a password. An extension can't contain links or submodules, and nothing in the repository runs while installing. `quack.json` must be at the top of the repository, which can have at most 2,000 files and 10 MiB. The server must support shallow clones, as the usual Git services do.

If another extension with the same ID comes from a different address, uninstall the old one first. It doesn't get its permissions or logins.

To use an extension from a folder instead, choose **Extensions: Load Folder** and pick the folder, or put it in the `extensions` folder beside `settings.json`. **Unload** keeps the files.

### Views and pages

A view takes the place of the file tree. Open it with **Show** and its name in the palette, for example **Issues: Show Open Issues**.

| Key | Does |
|---|---|
| Up, Down, Page Up, Page Down, Home, End | Select an item |
| Right, Left | Expand or fold it, or go to its parent |
| Enter | Open it |
| Shift+Enter or right click | Show its menu |
| Ctrl+R | Refresh the view |
| Escape | Close the page, then the view |

A page covers the editor until you close it or open a file. You can select and copy its text and click its links. When you reopen a project, the view comes back and loads once you pause. A page doesn't come back.

A running extension can also show a label at the right of the status bar. Clicking it runs one of the extension's commands. It is hidden in a narrow window.

### Logins

Some extensions can use your account on a service. Quack asks for the login, not the extension, and the choice counts for one project. You can paste a token, use the login that Git has for the same site, or let Quack run a program such as `gh` if the extension names one. The approval shows the whole command.

- The extension never sees the token. Quack adds it only to requests to that one server and doesn't follow redirects with it.
- Quack checks whose token it is. If the login is missing or belongs to someone else, the request fails. It never uses another login instead, and ignores `GH_TOKEN` and other variables that end in `_TOKEN`.
- Before an extension changes something with your login, Quack shows the account, the address and the content. Nothing is sent until you choose **Send**.
- Git's credential helper keeps pasted tokens, apart from the ones for Git itself. The helper `store` keeps them in a plain text file. Without a helper, the login ends with the window.

A login from Git may lack the rights that a service wants for its API. `git push` can use another account than the login, for example your SSH key.

### Issues & Pull Requests

[This extension](https://github.com/QuackEditor/quack-ext-issues) has its own repository. Install it from `https://github.com/QuackEditor/quack-ext-issues.git`. It lists issues and pull requests from GitHub and GitLab, shows checks, checks out pull requests and creates them.

**Only allow extensions you trust.** They run in a separate process and can only use what Quack offers them, but that is not a sandbox of the operating system.

## Publish an extension

Keep your public GitHub repository and put `quack.json` at its root. Set a stable `publisher.name` ID, a short description and a three-part version. Optionally add `author`, `license`, `categories`, `icon` and `screenshots`. Images are repository-relative paths to PNG or JPEG files. Run `quack-ext types .` to refresh the manifest schema.

[Submit the URL](https://github.com/QuackEditor/extensions/issues/new?template=submit.yml) or [open a registry pull request](https://github.com/QuackEditor/extensions). Maintainers review submissions before listing them. Tag subsequent releases with the manifest version, for example `v1.2.0`. The daily registry build discovers new tags.

## Write an extension

```sh
quack-ext new my-extension
quack-ext check my-extension
quack-ext test my-extension
```

`quack-ext` comes with Quack, beside `quack`. On a Mac it is in `/Applications/Quack.app/Contents/MacOS`, and the deb and rpm packages put it in `/usr/lib/quack`. `new` writes a working extension with types, a test and an `AGENTS.md` for AI agents. `check` builds it, compares it with `quack.json` and checks the types if TypeScript is installed. `test` runs `*.test.ts` files against a fake editor, without opening a window. Add `--json` for output that is easy to parse.

You can also start from the [template repository](https://github.com/QuackEditor/quack-ext-template). It has more [examples](https://github.com/QuackEditor/quack-ext-template#examples), each with tests.

The [types](../extensions/sdk/quack.d.ts) document every function with its limits, errors and an example. After an update of Quack, `quack-ext types my-extension` writes the new types.

`console.log` writes to `quack/extensions/<id>/log.txt` in the state folder, by default `~/.local/state`.

An extension declares its commands and views in `quack.json` and registers the code for them in `activate`:

```json
"commands": { "count": { "title": "Count Open Issues", "shortcut": "Ctrl+Alt+I" } },
"views": { "open": { "title": "Open Issues" } }
```

```ts
import { views } from "quack"

export function activate(): void {
  views.register("open", {
    async items({ signal }) {
      const issues = await load(signal)
      return issues.map(v => ({ id: String(v.id), label: v.title, icon: "dot", color: "green" }))
    },
    async open(ctx, id) {
      await ctx.showPage({ title: `Issue ${id}`, markdown: await describe(id, ctx.signal) })
    },
  })
}
```

Quack asks for the items when the user opens the view, expands an item or refreshes. Call `views.refresh` when they have changed. The old rows stay until the new ones arrive.

| Permission | Allows |
|---|---|
| `"documents": "read"` | Read open documents, including unsaved changes, and hear about edits and saves |
| `"documents": "edit"` | Also change the document in the current tab, as one undo step |
| `"project": "read"` | Read files of the project |
| `"hosts": ["api.example.com"]` | Send https requests to these hosts |
| `"git": "read"` | Read the names of branches and remotes |
| `"git": "checkout"` | Also fetch a ref into a local branch, switch to it and show the push review |
| `"commands": ["save", "undo"]` | Run these commands of Quack with `ctx.run` |
| `"programs": { "check": ["make", "check"] }` | Run this program, with exactly these arguments, with `ctx.exec` |
| `"customPrograms": { "build": "Build command" }` | Run a command that the user types in for each project |
| `"accounts": { … }` | Use the user's login for a service |

A command can also work with the editor. `ctx.select` sets the selection, or several of them, and `ctx.run` runs one of Quack's own commands, such as `save` or `toggleWordWrap`. The [types](../extensions/sdk/quack.d.ts) list all of them. Commands that delete or discard something, use the clipboard, push or quit aren't available. Both only work in a command that the user started, while the user is still in the same place.

### Run a program

```ts
const { code, output } = await ctx.exec("check")
await ui.setProblems(parse(output))
```

`ctx.exec` runs a program in the project's folder and returns its exit code and output. `ui.setProblems` lists errors in the Problems panel, where a click goes to the place. Each list replaces the extension's last one. Problems of language servers stay. See the [TypeScript Check](https://github.com/QuackEditor/quack-ext-template/blob/main/examples/typescript-check/src/main.ts) and [Build](https://github.com/QuackEditor/quack-ext-template/blob/main/examples/build/src/main.ts) examples.

- The extension chooses a program by name and can't change its arguments. The user sees the whole command, and Quack asks again if it changes.
- With `customPrograms`, Quack asks for the command the first time and shows what will run. It keeps the command for the project outside of the project's folder, and the extension can't read or change it. **Extensions: Change Project Commands** changes or forgets it.
- There is no shell, so `&&`, `|`, `*` and `$NAME` don't work. Put those in a script. Quotes work as usual.
- Saves in progress finish first. Editing never waits for a program.
- A program stops after 10 minutes, with **Extensions: Cancel Running Commands**, when the project closes or when the command ends. So does everything that it has started, except for daemons that detach themselves, such as Gradle's.

> A program runs with your full access to the computer, like in a terminal. A command such as `npm run build` runs whatever the project says, so allow it only in projects that you trust.

### Language servers

An extension can add a language server with `quack.json` alone. This is a whole extension:

```json
{
  "id": "example.zig",
  "name": "Zig",
  "version": "1.0.0",
  "api": 1,
  "languageServers": {
    "zls": {
      "title": "Zig Language Server",
      "command": ["zls"],
      "languages": { "zig": [".zig", ".zon"] },
      "projectFiles": ["zls.json"]
    }
  }
}
```

Files of that language then get what the server supports: problems, hover, definitions, references, rename and semantic colors. `languages` maps a [language ID](https://microsoft.github.io/language-server-protocol/specifications/lsp/3.17/specification/#textDocumentItem) to extensions or whole file names. The server hears when those files or the `projectFiles` change on disk. `initializationOptions` goes to the server when it starts, and `settings` answers its questions about configuration.

- The user installs the server and turns on [LSP](guide.md#language-servers). The language in the status bar is amber until they click it and allow the extension, which shows the whole command. Quack asks again if anything about the server changes.
- The server starts when the user opens one of its files, never earlier.
- Quack's [own language servers](guide.md#language-servers) can't be replaced yet. If two extensions want the same files, the first one gets them. `quack-ext check` and **Settings > Extensions** say so.
- Syntax colors are part of Quack. For a language that it doesn't know, there are only the colors that the server sends.
- One server runs at a time, as with Quack's own.

An extension with code can add servers too, beside its commands and views.

### Shortcuts

A `shortcut` is only a suggestion. It needs Ctrl, Alt or a function key, and can have a second stroke, such as `Ctrl+Alt+K S`. Quack's own keys, the user's choices and extensions that come earlier go first.

### Accounts

An account describes a service, so that Quack can sign in without knowing it:

```json
"accounts": {
  "example": {
    "title": "Example",
    "server": "api.example.com",
    "whoami": { "path": "/user", "name": "login" },
    "write": true
  }
}
```

Leave out `server` for a service that people host themselves. Quack then asks for it. `whoami` is a request that tells whose token it is, and `name` is the field with the name. The [schema](../extensions/sdk/manifest.schema.json) describes `auth`, `tokenCommand` and `gitServer`, which offers Git's login for the same site.

```ts
if (!await accounts.current("example")) await ctx.signIn("example")
const res = await http.fetch("https://api.example.com/items", { account: "example", signal: ctx.signal })
await ctx.send("https://api.example.com/items", { account: "example", summary: "Add an item", body })
```

`http.fetch` with an account can only read. `ctx.send` changes something and asks the user first. Services that use POST for reading, such as GraphQL, would ask every time.

Add `"refreshOnFocus": true` to a view to ask for its items again when the window gets the focus, at most once a minute.

An extension is stopped when its code runs for over a second without a break. All extensions of a window stop when they use over 256 MiB of memory together. After three crashes, an extension stays off until you reload.

### Publish an extension

Push the folder to a Git repository, with `quack.json` at its top, and share its address. Users get the latest commit of the default branch, so keep unfinished work on another branch. There is no registry.

Before you publish a change:

1. Run `quack-ext check .` and `quack-ext test .`.
2. Raise `version` in `quack.json`. Quack shows it when a user updates.
3. Leave out `node_modules`, since Quack never uses it. `.quack` only holds types for your editor.

Users have to allow the extension again if it asks for other permissions. Keep `id` and the repository's address, because an extension with another one starts without its permissions and logins.
