import { commands, documents, QuackError, ui } from "quack"

export function activate(): void {
  commands.register("sort", {
    async run({ signal }) {
      const doc = await documents.active()
      if (!doc) {
        await ui.notify("Open a file first", "warning")
        return
      }
      const { text, revision } = await documents.read(doc.path, { signal })
      const lines = text.split(/\r?\n/)
      const { start, end } = doc.selection
      const all = start.line === end.line && start.character === end.character
      const first = all ? 0 : start.line
      // A selection that ends at the start of a line, or the empty line after
      // the last line end, leaves that line out.
      let last = all ? lines.length - 1 : end.line
      if (last > first && (all ? lines[last] === "" : end.character === 0)) last--

      const old = lines.slice(first, last + 1)
      const sorted = [...old].sort((a, b) => (a < b ? -1 : a > b ? 1 : 0))
      if (sorted.every((line, i) => line === old[i])) {
        await ui.notify("The lines are already sorted")
        return
      }
      const range = { start: { line: first, character: 0 }, end: { line: last, character: old[old.length - 1]!.length } }
      try {
        await documents.edit(doc.path, revision, [{ range, text: sorted.join(text.includes("\r\n") ? "\r\n" : "\n") }])
      } catch (err) {
        // The user typed meanwhile. Their text wins.
        if (!(err instanceof QuackError) || err.code !== "StaleDocument") throw err
        await ui.notify("The document has changed. Try again", "warning")
      }
    },
  })
}
