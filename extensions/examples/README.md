# Example extensions

Each folder is a complete extension with tests. To try one, choose **Extensions: Load Folder** in the command palette and pick its folder.

| Example | Shows |
|---|---|
| [Template](../sdk/template) | A command that reads the current document. `quack-ext new` writes it |
| [Sort Lines](sort-lines/src/main.ts) | Changing a document as one undo step, giving way when the user types, setting the selection, saving, and suggesting a shortcut |
| [Headings](headings/src/main.ts) | A sidebar view that follows the current document and opens a place in it |
| [npm Package](npm-package/src/main.ts) | A prompt, an HTTP request and a page |
| [TypeScript Check](typescript-check/src/main.ts) | Saving, running a program that `quack.json` names and listing its errors in the Problems panel |
| [Build](build/src/main.ts) | The same with a command that the user types in, such as `make` or `./gradlew build` |
| [Issues & Pull Requests](../issues) | Accounts, Git and several services behind one interface |

They take their types from `../../sdk`. To start your own from one, run `quack-ext new my-extension` and copy its `src` and what you need from its `quack.json`.
