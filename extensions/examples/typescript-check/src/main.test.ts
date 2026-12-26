import { assert, editor, run, test } from "quack/test"

test("saves, then lists the errors", async () => {
  editor.setProgram("check", {
    code: 2,
    output: "src/a.ts(3,5): error TS2322: Type 'string' is not assignable to type 'number'.\n  More about it.\nlib (old)/b.ts(1,1): error TS1005: ';' expected.\n",
  })
  await run("check")
  assert.equal(editor.ran, ["saveAll"])
  assert.equal(editor.problems, [
    { path: "src/a.ts", position: { line: 2, character: 4 }, severity: "error", message: "Type 'string' is not assignable to type 'number'.", code: "TS2322" },
    { path: "lib (old)/b.ts", position: { line: 0, character: 0 }, severity: "error", message: "';' expected.", code: "TS1005" },
  ])
  assert.equal(editor.notices, [])
})

test("clears the list when all is well", async () => {
  editor.setProgram("check", { code: 2, output: "a.ts(1,1): error TS1: No" })
  await run("check")
  editor.setProgram("check", {})
  await run("check")
  assert.equal(editor.problems, [])
  assert.equal(editor.notices[0]?.text, "No type errors")
})

test("says why the compiler didn't run", async () => {
  editor.setProgram("check", { code: 1, output: "\nerror TS5058: The specified path does not exist\n" })
  await run("check")
  assert.equal(editor.notices[0]?.level, "warning")
})
