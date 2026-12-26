# Working on this Quack extension

Quack is a code editor. This folder is an extension for it, written in TypeScript. You can build and test it without opening the editor.

## Workflow

1. Read `.quack/quack.d.ts`. It is the whole API, with limits, errors and examples.
2. Declare each command, view and permission in `quack.json`. Ask for as few permissions as you can, since the user has to approve them.
3. Write the code in `src/` and a test for each command and view in `src/*.test.ts`.
4. Run `quack-ext check . --json`, then `quack-ext test . --json`, and fix what they report. Both must exit with 0.

`check` builds the extension and compares it with `quack.json`. It checks types only if TypeScript is installed, in `node_modules` or on `PATH`. If it reports `"types": "skipped"`, the types have not been checked. Install TypeScript to be sure.

## Rules

- Quack never waits for an extension. Start work only in a command or view, and `await` every call.
- `activate` only registers commands, views and listeners. It must not be async.
- Code that runs for a second without `await` stops the extension. Split long loops with `await new Promise<void>(done => setTimeout(done))`.
- Pass `ctx.signal` to calls that can take long, so that the user can cancel them.
- Expect `documents.edit` to fail with `StaleDocument` when the user types meanwhile. Read again or give up. Never retry in an endless loop.
- The methods of `ctx` fail with `UserMoved` when the user went on to something else. Let that error end the command.
- `ctx.run` runs only the commands of Quack listed under `commands` in permissions. After one that opens a field, end the command.
- `ctx.exec` runs only what `programs` lists, exactly as written there. For a command that differs between projects, use `customPrograms`, and Quack asks the user for it. Never build a command from text. A compiler that finds errors ends with another code than 0 and doesn't throw.
- Lines and characters count from 0 in Quack and from 1 in most compilers.
- A `shortcut` in `quack.json` is a suggestion. It does nothing if another command has the key, so never rely on it.
- `items` of a view should only read and return data. Return the ids that `open` needs, instead of keeping state per row.
- Never ask for a password or token. Describe the service under `accounts` in `quack.json` and use `ctx.signIn`, `http.fetch` with `account`, and `ctx.send`. Expect the error `SignedOut`.
- There is no DOM, Node.js, `fetch`, `Intl` or npm. To use a library without dependencies, copy its source into `src/`.
- Don't edit `.quack/`. `quack-ext types .` writes it again after an update of Quack.
