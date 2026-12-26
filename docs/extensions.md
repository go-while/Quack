# Extensions

Extensions add commands, sidebar views and pages to Quack. They are written in TypeScript and need no Node.js to build or run. **This is an early version**, and there is no installer.

Quack never waits for an extension. It reads their manifests after the first frame and starts one when you run its command or open its view. Opening, editing and saving files don't involve extensions.

## Use an extension

Open the command palette and choose **Extensions: Load Folder**, then enter the path of the extension. You can also put extensions in the `extensions` folder beside `settings.json`. Their commands appear in the palette under the extension's name. You can give them shortcuts in Settings.

The first time you use an extension in a project, Quack shows what the extension can do and asks you to allow it. It asks again if an update wants more. Extensions don't work in SSH projects.

After changing an extension, choose **Extensions: Reload**. To stop a command, choose **Extensions: Cancel Running Commands**.

**Settings > Extensions** lists the installed extensions with their permissions and any problems. You can allow or stop an extension in the current project there, and unload a folder. Unloading keeps the files.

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

**Only allow extensions you trust.** They run in a separate process and can only use what Quack offers them, but that is not a sandbox of the operating system.

## Write an extension

```sh
quack-ext new my-extension
quack-ext check my-extension
quack-ext test my-extension
```

`new` writes a working extension with types, a test and an `AGENTS.md` for AI agents. `check` builds it, compares it with `quack.json` and checks the types if TypeScript is installed. `test` runs `*.test.ts` files against a fake editor, without opening a window. Add `--json` for output that is easy to parse.

The [types](../extensions/sdk/quack.d.ts) document every function with its limits, errors and an example. After an update of Quack, `quack-ext types my-extension` writes the new types.

`console.log` writes to `quack/extensions/<id>/log.txt` in the state folder, by default `~/.local/state`.

An extension declares its commands and views in `quack.json` and registers the code for them in `activate`:

```json
"commands": { "count": { "title": "Count Open Issues" } },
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

An extension is stopped when its code runs for over a second without a break. All extensions of a window stop when they use over 256 MiB of memory together. After three crashes, an extension stays off until you reload.
