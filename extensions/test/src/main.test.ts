import type { Range } from "quack"
import { assert, editor, items, openItem, run, runAction, test } from "quack/test"

const line = (n: number, from: number, to: number): Range => ({ start: { line: n, character: from }, end: { line: n, character: to } })

test("editor", async () => {
  editor.setDocument("a.txt", "one\n", { selection: line(0, 0, 3) })
  editor.setFile("a.md", "# A")
  editor.answer("Two")
  editor.answer("me")
  await run("editor")
  assert.ok(editor.text("a.txt").endsWith(" 4 1 one\n"), editor.text("a.txt"))
  assert.equal(editor.selections("a.txt"), [line(0, 2, 3), line(0, 0, 1)])
  assert.equal(editor.ran, ["save"])
  assert.equal(editor.notices, [{ text: "2.0 ME", level: "info" }])
  assert.equal(editor.status, { text: "Done", command: "editor" })
  assert.equal(editor.pages, [{ title: "Page", markdown: "# A" }])
  assert.equal(editor.opened, [{ path: "b.txt", position: { line: 1, character: 2 } }])
  assert.equal(editor.view, "list")
  assert.equal(editor.refreshed, ["list"])
})

test("editor without a document", async () => {
  await assert.rejects(() => run("editor"), "NotFound")
})

test("programs", async () => {
  editor.setProgram("check", { code: 2, output: "no" })
  editor.setProgram("build", { output: "hm" })
  await run("programs")
  assert.equal(editor.executed, ["check", "build"])
  assert.equal(editor.problems, [
    { path: "a.c", position: { line: 2, character: 0 }, severity: "error", message: "no", code: "E1" },
    { path: "b.c", position: { line: 0, character: 0 }, severity: "warning", message: "hm" },
  ])
  editor.setProgram("build", undefined)
  await assert.rejects(() => run("programs"), "Cancelled")
})

test("services", async () => {
  editor.answer("ada")
  editor.respond("GET", "https://example.com/a", { body: "text" })
  editor.respond("GET", "https://api.example.com/b", { body: { n: 7 } })
  editor.respond("POST", "https://api.example.com/c", { status: 201 })
  editor.answer("send")
  editor.setGit({ branch: "main", head: "1", subject: "x", pushed: null, remotes: [{ name: "origin", server: "example.com", path: "o/n" }] })
  await run("services")
  assert.equal(editor.notices, [{ text: "main o/n 7 null", level: "warning" }])
  assert.equal(editor.requests.map(r => `${r.method} ${r.url} ${r.account}`), ["GET https://example.com/a ", "GET https://api.example.com/b example", "POST https://api.example.com/c example"])
  assert.equal(editor.checkouts, [{ remote: "origin", ref: "refs/pull/1/head", branch: "pull-1" }])
  assert.equal(editor.pushReviews, 1)
  assert.equal(editor.links, ["https://example.com/"])
  // It signed out, and gives up without a new login.
  editor.answer(undefined)
  await run("services")
  assert.equal(editor.requests.length, 3)
  editor.signIn("example", { name: "bob", server: "api.example.com" })
  editor.answer(undefined)
  await run("services")
  assert.equal(editor.requests.length, 5)
})

test("view and events", async () => {
  assert.equal((await items("list")).map(v => v.id), ["a"])
  assert.equal((await items("list", "a")).map(v => v.id), ["a/b"])
  await openItem("list", "a/b")
  assert.equal(editor.opened.map(v => v.path), ["a/b"])
  await runAction("list", "a/b", "tell")
  await editor.emit("change", { path: "c" })
  await editor.emit("save", { path: "s" })
  await editor.emit("activate", { path: "x" })
  assert.equal(editor.notices.map(v => v.text), ["tell a/b", "change c", "save s"])
})

test("wrong", async () => {
  await run("wrong")
  assert.equal(editor.notices[0]?.text, "InvalidArgument PermissionDenied InvalidArgument InvalidArgument InvalidArgument undefined undefined")
})
