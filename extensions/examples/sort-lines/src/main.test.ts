import { assert, editor, run, test } from "quack/test"

test("sorts the whole document and keeps its last line end", async () => {
  editor.setDocument("a.txt", "pear\nfig\napple\n")
  await run("sort")
  assert.equal(editor.text("a.txt"), "apple\nfig\npear\n")
})

test("sorts only the selected lines", async () => {
  const selection = { start: { line: 1, character: 2 }, end: { line: 3, character: 0 } }
  editor.setDocument("a.txt", "z\nc\nb\na", { selection })
  await run("sort")
  assert.equal(editor.text("a.txt"), "z\nb\nc\na")
})

test("keeps Windows line ends", async () => {
  editor.setDocument("a.txt", "b\r\na\r\n")
  await run("sort")
  assert.equal(editor.text("a.txt"), "a\r\nb\r\n")
})

test("leaves sorted lines alone", async () => {
  editor.setDocument("a.txt", "a\nb")
  await run("sort")
  assert.equal(editor.notices[0]?.text, "The lines are already sorted")
})

test("asks for a file when none is open", async () => {
  await run("sort")
  assert.equal(editor.notices[0]?.level, "warning")
})
