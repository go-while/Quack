import { commands, documents, ui } from "quack"
import { countWords } from "./words"

export function activate(): void {
  commands.register("count", {
    async run({ signal }) {
      const doc = await documents.active()
      if (!doc) {
        await ui.notify("Open a file first", "warning")
        return
      }
      const { text } = await documents.read(doc.path, { signal })
      await ui.notify(`${countWords(text)} words in ${doc.path}`)
    },
  })
}
