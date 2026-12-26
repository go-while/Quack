import { assert, editor, run, test } from "quack/test"

const url = "https://registry.npmjs.org/"

test("shows the latest version", async () => {
  editor.answer("@duck/pond")
  editor.respond("GET", url + "@duck%2Fpond/latest", { body: { version: "2.1.0", description: "Water", license: "MIT", dependencies: { reed: "1" } } })
  await run("show")
  assert.equal(editor.pages[0], { title: "@duck/pond", markdown: "# @duck/pond 2.1.0\n\nWater\n\n**License:** MIT\n\n**Dependencies:** `reed`" })
})

test("copes with missing fields", async () => {
  editor.answer("reed")
  editor.respond("GET", url + "reed/latest", { body: [] })
  await run("show")
  assert.ok(editor.pages[0]?.markdown.includes("reed unknown"))
})

test("says when there is no such package", async () => {
  editor.answer("goose")
  editor.respond("GET", url + "goose/latest", { status: 404 })
  await run("show")
  assert.equal(editor.notices[0]?.text, "There is no package goose")
})

test("refuses other text without a request", async () => {
  editor.answer("../secret")
  await run("show")
  assert.equal(editor.notices[0]?.level, "warning")
})

test("does nothing when the user closes the prompt", async () => {
  editor.answer(undefined)
  await run("show")
  assert.equal(editor.pages.length, 0)
})
