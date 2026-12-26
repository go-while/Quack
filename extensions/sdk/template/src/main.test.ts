import { assert, editor, run, test } from "quack/test"
import { countWords } from "./words"

test("counts the words of the current document", async () => {
  editor.setDocument("notes.txt", "one two\nthree")
  await run("count")
  assert.equal(editor.notices[0]?.text, "3 words in notes.txt")
})

test("asks for a file when none is open", async () => {
  await run("count")
  assert.equal(editor.notices[0]?.level, "warning")
})

test("ignores extra spaces", () => {
  assert.equal(countWords("  a   b "), 2)
})
