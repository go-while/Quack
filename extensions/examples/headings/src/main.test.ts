import { assert, editor, items, openItem, test } from "quack/test"
import { headings } from "./main"

test("lists the headings and opens one", async () => {
  editor.setDocument("README.md", "# Duck\n\ntext\n\n## Pond ##\n")
  const rows = await items("list")
  assert.equal(rows.map(row => row.label), ["Duck", "  Pond"])
  await openItem("list", rows[1]!.id)
  assert.equal(editor.opened[0], { path: "README.md", position: { line: 4, character: 0 } })
})

test("skips code blocks", () => {
  assert.equal(headings("```sh\n# comment\n```\n# Title").map(h => h.title), ["Title"])
})

test("follows the current document", async () => {
  editor.setDocument("a.md", "# A")
  await items("list")
  await editor.emit("activate", { path: "a.md" })
  assert.equal(editor.refreshed, ["list"])
})

test("is empty without a document", async () => {
  assert.equal(await items("list"), [])
})
