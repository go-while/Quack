import { assert, editor, run, test } from "quack/test"

const build = async (output: string, code = 1) => {
  editor.setProgram("build", { code, output })
  await run("build")
  return editor.problems.map(v => `${v.severity} ${v.path} ${v.position.line} ${v.position.character} ${v.message}`)
}

test("reads gcc, Go and javac", async () => {
  assert.equal(await build([
    "main.c: In function 'main':",
    "main.c:4:9: error: expected ';' before 'return'",
    "main.c:7:3: warning: unused variable 'x' [-Wunused-variable]",
    "main.c:2:1: note: declared here",
    "./cmd/a.go:12:2: undefined: foo",
    "src/App.java:9: error: cannot find symbol",
  ].join("\n")), [
    "error main.c 3 8 expected ';' before 'return'",
    "warning main.c 6 2 unused variable 'x' [-Wunused-variable]",
    "error ./cmd/a.go 11 1 undefined: foo",
    "error src/App.java 8 0 cannot find symbol",
  ])
})

test("reads esbuild", async () => {
  assert.equal(await build("\u2718 [ERROR] Expected \";\" but found \"b\"\n\n    src/a.ts:3:6:\n      3 \u2502 let a b\n        \u2575       ^\n"), [
    'error src/a.ts 2 6 Expected ";" but found "b"',
  ])
})

test("reads Windows paths", async () => {
  assert.equal(await build("C:\\work\\a.c:2:1: error: no"), ["error C:\\work\\a.c 1 0 no"])
})

test("says that it worked", async () => {
  await build("done", 0)
  assert.equal(editor.ran, ["saveAll"])
  assert.equal(editor.notices[0]?.text, "Built")
})

test("shows why it failed without a place", async () => {
  await build("starting\nmake: *** No rule to make target 'all'.  Stop.\n", 2)
  assert.equal(editor.notices[0]?.text, "The build failed \u00b7 make: *** No rule to make target 'all'.  Stop.")
})

test("does nothing when the user enters no command", async () => {
  editor.setProgram("build", undefined)
  await assert.rejects(() => run("build"), "Cancelled")
  assert.equal(editor.notices, [])
})
