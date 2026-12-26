# Extensions

Extensions add commands to Quack. They are written in TypeScript and need no Node.js to build or run. **This is an early version**: extensions can't add views yet, and there is no installer.

Quack never waits for an extension. It reads their manifests after the first frame and starts one when you run its command. Opening, editing and saving files don't involve extensions.

## Use an extension

Open the command palette and choose **Extensions: Load Folder**, then enter the path of the extension. You can also put extensions in the `extensions` folder beside `settings.json`. Their commands appear in the palette under the extension's name.

The first time you run a command in a project, Quack shows what the extension can do and asks you to allow it. It asks again if an update wants more. Extensions don't work in SSH projects.

After changing an extension, choose **Extensions: Reload**. To stop a command, choose **Extensions: Cancel Running Commands**.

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

| Permission | Allows |
|---|---|
| `"documents": "read"` | Read open documents, including unsaved changes, and hear about edits and saves |
| `"documents": "edit"` | Also change the document in the current tab, as one undo step |
| `"project": "read"` | Read files of the project |
| `"hosts": ["api.example.com"]` | Send https requests to these hosts |

An extension is stopped when its code runs for over a second without a break. All extensions of a window stop when they use over 256 MiB of memory together. After three crashes, an extension stays off until you reload.
