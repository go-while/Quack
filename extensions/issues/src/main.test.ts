import type { GitStatus, Json } from "quack"
import { assert, editor, items, openItem, run, runAction, test } from "quack/test"
import { reason, retryAt } from "./api"
import { checksText, issuePage, part } from "./pages"
import type { Issue, Reply } from "./provider"

const hub = "https://api.github.com/repos/duck/pond"
const lab = "https://gitlab.com/api/v4/projects/ducks%2Fwest%2Fpond"
const origin = { name: "origin", server: "github.com", path: "duck/pond" }

const status = (change: Partial<GitStatus> = {}): GitStatus => ({
  branch: "feature", head: "a".repeat(40), subject: "Add a nest", pushed: { remote: "origin", branch: "feature", upToDate: true }, remotes: [origin], ...change,
})
const pull = (number: number, change: { [key: string]: Json } = {}): Json => ({
  number, title: `Pull ${number}`, body: "Some *text*", user: { login: "ada" }, state: "open", html_url: `https://github.com/duck/pond/pull/${number}`,
  created_at: "2026-01-01T00:00:00Z", labels: [{ name: "bug" }], draft: false, merged_at: null, base: { ref: "main" }, head: { ref: "nest", sha: "abc" }, ...change,
})
const merge = (iid: number): Json => ({
  iid, title: `Merge ${iid}`, description: null, author: { username: "ada" }, state: "opened", web_url: `https://gitlab.com/ducks/west/pond/-/merge_requests/${iid}`,
  created_at: "2026-01-01T00:00:00Z", labels: [], draft: true, source_branch: "nest", target_branch: "main", sha: "abc",
})
const next = { link: '<https://api.github.com/x?page=2>; rel="next"' }
const list = (page: number, what = "pulls") => `${hub}/${what}?state=open&per_page=50&page=${page}`
const labels = async (view: string) => (await items(view)).map(v => v.label)

test("lists pages of pull requests", async () => {
  editor.setGit(status())
  editor.respond("GET", list(1), { body: [pull(3), pull(2, { draft: true })], headers: next })
  editor.respond("GET", list(2), { body: [pull(2), pull(1)] })
  assert.equal(await labels("pulls"), ["Pull 3", "Pull 2", "Load more"])
  await openItem("pulls", "more")
  assert.equal(editor.refreshed, ["pulls"])
  assert.equal(await labels("pulls"), ["Pull 3", "Pull 2", "Pull 1"])
  assert.ok(editor.requests.every(r => r.account === ""), "reads what is public without a login")
})

test("leaves pull requests out of the issues", async () => {
  editor.setGit(status())
  editor.respond("GET", list(1, "issues"), { body: [pull(2, { pull_request: {} }), pull(1)] })
  editor.respond("GET", `${hub}/issues/1`, { body: pull(1, { title: "A *bold* [title](https://example.com)" }) })
  assert.equal(await labels("issues"), ["Pull 1"])
  await openItem("issues", "1")
  assert.ok(editor.pages[0]?.markdown.startsWith("# A \\*bold\\* \\[title\\](https://example.com)\n"), editor.pages[0]?.markdown)
  assert.ok(editor.pages[0]?.markdown.includes("Some *text*"))
})

const comment = (login: string, body: string, role = "NONE"): Json => ({
  body, user: { login }, author_association: role, html_url: "https://github.com/duck/pond/issues/1#c", created_at: "2026-01-02T00:00:00Z",
})
const rule = "\n\n---\n\n"

test("shows the whole thread", async () => {
  editor.setGit(status())
  const comments = (page: number) => `${hub}/issues/1/comments?per_page=100&page=${page}`
  editor.respond("GET", `${hub}/issues/1`, { body: pull(1, { comments: 3 }) })
  editor.respond("GET", comments(1), { body: [comment("bob_b", "```\nnever closed", "MEMBER"), comment("ada", "Mine")], headers: next })
  editor.respond("GET", comments(2), { body: [comment("eve", "")] })
  await openItem("issues", "1")
  const parts = editor.pages[0]?.markdown.split(rule) ?? []
  assert.equal(parts.length, 5)
  assert.ok(parts[0]?.includes("3 replies"), parts[0])
  assert.ok(parts[1]?.startsWith("### ada · opened this · ["), parts[1])
  assert.ok(parts[2]?.startsWith("### bob\\_b · member · [") && parts[2].endsWith("never closed\n```"), parts[2])
  assert.ok(parts[3]?.startsWith("### ada · author · [") && parts[3].endsWith("Mine"), parts[3])
  assert.ok(parts[4]?.startsWith("### eve · [") && parts[4].endsWith("No text."), parts[4])
})

test("still shows an issue without its replies", async () => {
  editor.setGit(status())
  editor.respond("GET", `${hub}/issues/1`, { body: pull(1, { comments: 1 }) })
  editor.respond("GET", `${hub}/issues/1/comments?per_page=100&page=1`, { status: 500, body: { message: "Broken" } })
  await openItem("issues", "1")
  assert.ok(editor.pages[0]?.markdown.endsWith("Some *text*" + rule + "The replies are not available: Broken"), editor.pages[0]?.markdown)
})

test("keeps a reply apart from the next one", () => {
  assert.equal(part("a\r\n~~~\nb"), "a\n~~~\nb\n~~~")
  assert.equal(part("```\n---\n```\n---\nb"), "```\n---\n```\n\n· · ·\n\nb")
  assert.equal(part("- ```js\n  x"), "- ```js\n  x\n  ```")
  assert.equal(part("````\n```\nx"), "````\n```\nx\n````")
  assert.equal(part("a <!-- b"), "a <!-- b\n-->")
  assert.equal(part("`<!--` and `<pre>`"), "`<!--` and `<pre>`")
  assert.equal(part("<pre>\nx"), "<pre>\nx\n</pre>")
  assert.equal(part("| a |\n|---|\n| b |"), "| a |\n|---|\n| b |")
})

test("fits a very long thread on the page", () => {
  const issue: Issue = { number: 1, title: "T", body: "鴨".repeat(100_000), author: "ada", state: "open", link: "https://github.com/x", created: 0, labels: [], replies: 50 }
  const replies = Array.from({ length: 50 }, (): Reply => ({ body: "é".repeat(5000), author: "bob", role: "", link: "", created: 0 }))
  const { markdown } = issuePage(issue, { replies, more: false }, 0)
  const bytes = unescape(encodeURIComponent(markdown)).length
  assert.ok(bytes > 200_000 && bytes < 256 * 1024, String(bytes))
  assert.ok(/The first \d+ replies are shown/.test(markdown))
})

test("prefers the upstream of a fork", async () => {
  editor.setGit(status({ remotes: [{ ...origin, path: "me/pond" }, { ...origin, name: "upstream" }] }))
  editor.respond("GET", list(1), { body: [pull(1)] })
  assert.equal(await labels("pulls"), ["Pull 1"])
  editor.answer("github.com/me/pond")
  editor.respond("GET", "https://api.github.com/repos/me/pond/pulls?state=open&per_page=50&page=1", { body: [pull(7)] })
  await run("choose")
  assert.equal(await labels("pulls"), ["Pull 7"])
})

test("shows failing checks first", async () => {
  editor.setGit(status())
  editor.respond("GET", `${hub}/pulls/3`, { body: pull(3) })
  editor.respond("GET", `${hub}/commits/abc/check-runs?per_page=100`, { body: { check_runs: [
    { name: "lint", status: "completed", conclusion: "success", html_url: "https://ci.example.com/1" },
    { name: "tests", status: "completed", conclusion: "failure", html_url: "https://ci.example.com/2" },
    { name: "slow", status: "in_progress", conclusion: null, html_url: null },
  ] } })
  editor.respond("GET", `${hub}/commits/abc/status?per_page=100`, { body: { statuses: [{ context: "deploy", state: "pending", target_url: null }] } })
  await openItem("pulls", "3")
  assert.ok(editor.pages[0]?.markdown.includes("1 failed, 2 running, 1 passed\n\n- **failed** · [tests](https://ci.example.com/2)\n- running · slow"), editor.pages[0]?.markdown)
})

test("still shows a pull request without its checks", async () => {
  editor.setGit(status())
  editor.signIn("github", { name: "ada", server: "api.github.com" })
  editor.respond("GET", `${hub}/pulls/3`, { body: pull(3) })
  editor.respond("GET", `${hub}/commits/abc/check-runs?per_page=100`, { status: 403, body: { message: "Resource not accessible" } })
  editor.respond("GET", `${hub}/commits/abc/status?per_page=100`, { body: { statuses: [] } })
  await openItem("pulls", "3")
  assert.ok(editor.pages[0]?.markdown.includes("Not available: Resource not accessible"), editor.pages[0]?.markdown)
})

test("offers to sign in for a private repository", async () => {
  editor.setGit(status())
  editor.respond("GET", list(1), { status: 404, body: { message: "Not Found" } })
  assert.equal(await labels("pulls"), ["Sign in to see private projects"])
  editor.answer(undefined)
  await openItem("pulls", "signIn")
  assert.equal(editor.refreshed, [])
  editor.answer("ada")
  await openItem("pulls", "signIn")
  assert.equal(editor.refreshed, ["pulls", "issues"])
  editor.respond("GET", list(1), { body: [pull(1)] })
  assert.equal(await labels("pulls"), ["Pull 1"])
  assert.equal(editor.requests.at(-1)?.account, "github")
  await run("signOut")
  await labels("pulls")
  assert.equal(editor.requests.at(-1)?.account, "")
})

test("waits when a limit is reached and keeps the rows", async () => {
  editor.setGit(status())
  editor.respond("GET", list(1), { body: [pull(1)] })
  await labels("pulls")
  editor.respond("GET", list(1), { status: 403, headers: { "x-ratelimit-remaining": "0", "x-ratelimit-reset": String(Math.floor(Date.now() / 1000) + 600) } })
  const rows = await labels("pulls")
  assert.ok(rows[0]?.startsWith("api.github.com asks to wait until "), rows[0])
  assert.equal(rows.slice(1), ["Pull 1"])
  const count = editor.requests.length
  await labels("pulls")
  assert.equal(editor.requests.length, count) // no request while it waits
  await assert.rejects(() => items("issues"))
})

test("reads limits of every kind", () => {
  const at = (status: number, headers: Record<string, string>) => retryAt({ status, headers }, 1_000_000)
  assert.equal(at(429, { "retry-after": "30" }), 1_030_000)
  assert.equal(at(429, { "ratelimit-remaining": "0", "ratelimit-reset": "1200" }), 1_200_000)
  assert.equal(at(429, {}), 1_060_000)
  assert.equal(at(403, { "x-ratelimit-remaining": "12", "x-ratelimit-reset": "1200" }), undefined)
  assert.equal(at(200, { "x-ratelimit-remaining": "0", "x-ratelimit-reset": "1200" }), undefined)
  assert.equal(reason(422, '{"message":"Validation Failed","errors":[{"message":"A pull request already exists"}]}'), "Validation Failed · A pull request already exists")
  assert.equal(reason(409, '{"message":["Another open merge request exists"]}'), "Another open merge request exists")
  assert.equal(reason(502, "<html>"), "The server answered 502")
  assert.equal(checksText([]), "No checks.")
})

test("checks out", async () => {
  editor.setGit(status())
  await runAction("pulls", "3", "checkout")
  editor.respond("GET", list(1), { body: [pull(4)] })
  editor.answer("#4 Pull 4")
  await run("checkout")
  assert.equal(editor.checkouts, [{ remote: "origin", ref: "refs/pull/3/head", branch: "pr/3" }, { remote: "origin", ref: "refs/pull/4/head", branch: "pr/4" }])
  editor.respond("GET", `${hub}/pulls/3`, { body: pull(3) })
  await runAction("pulls", "3", "browser")
  assert.equal(editor.links, ["https://github.com/duck/pond/pull/3"])
})

const fill = (...answers: (string | undefined)[]) => { for (const a of answers) editor.answer(a) }

test("creates a pull request from a fork", async () => {
  editor.setGit(status({ remotes: [{ ...origin, path: "me/pond" }, { ...origin, name: "upstream" }] }))
  editor.respond("GET", hub, { body: { default_branch: "main" } })
  editor.respond("POST", `${hub}/pulls`, { status: 201, body: pull(9) })
  fill("me", "A nest", "main", "Why", "Draft", undefined)
  await run("create") // declined
  assert.ok(editor.requests.every(r => r.method === "GET"))
  fill("A nest", "main", "Why", "Draft", "send")
  await run("create")
  const sent = editor.requests.at(-1)
  assert.equal(JSON.parse(sent?.body ?? ""), { title: "A nest", body: "Why", base: "main", head: "me:feature", draft: true })
  assert.equal(sent?.account, "github")
  assert.equal(editor.notices.map(n => n.text), ["Created #9"])
})

test("asks for a push first", async () => {
  editor.setGit(status({ pushed: null }))
  editor.answer("Review the push")
  await run("create")
  assert.equal(editor.pushReviews, 1)
  editor.setGit(status({ branch: "" }))
  await assert.rejects(() => run("create"))
  assert.equal(editor.requests.length, 0)
})

test("explains why it wasn't created", async () => {
  editor.setGit(status())
  editor.signIn("github", { name: "ada", server: "api.github.com" })
  editor.respond("GET", hub, { body: { default_branch: "main" } })
  editor.respond("POST", `${hub}/pulls`, { status: 422, body: { message: "Validation Failed", errors: [{ message: "It exists" }] } })
  fill("T", "main", "", "Ready for review", "send")
  try { await run("create") } catch (e) { return assert.equal((e as Error).message, "Validation Failed · It exists") }
  throw new Error("no error")
})

test("reads GitLab", async () => {
  editor.setGit(status({ remotes: [{ name: "origin", server: "gitlab.com", path: "ducks/west/pond" }] }))
  editor.respond("GET", `${lab}/merge_requests?state=opened&per_page=50&page=1`, { body: [merge(5)], headers: next })
  assert.equal(await labels("pulls"), ["Merge 5", "Load more"])
  editor.respond("GET", `${lab}/merge_requests/5`, { body: merge(5) })
  editor.respond("GET", `${lab}/merge_requests/5/pipelines?per_page=1`, { body: [{ id: 8, project_id: 77 }] })
  editor.respond("GET", "https://gitlab.com/api/v4/projects/77/pipelines/8/jobs?per_page=100", { body: [{ name: "build", status: "failed", web_url: "https://gitlab.com/j/1" }] })
  await openItem("pulls", "5")
  assert.ok(editor.pages[0]?.markdown.includes("!5 · draft"), editor.pages[0]?.markdown)
  assert.ok(editor.pages[0]?.markdown.includes("- **failed** · [build](https://gitlab.com/j/1)"))
  await runAction("pulls", "5", "checkout")
  assert.equal(editor.checkouts, [{ remote: "origin", ref: "refs/merge-requests/5/head", branch: "pr/5" }])
})

test("reads the replies on GitLab", async () => {
  editor.setGit(status({ remotes: [{ name: "origin", server: "gitlab.com", path: "ducks/west/pond" }] }))
  const notes = `${lab}/issues/5/notes?sort=asc&order_by=created_at&per_page=100&page=1`
  editor.respond("GET", `${lab}/issues/5`, { body: { ...(merge(5) as { [key: string]: Json }), user_notes_count: 1 } })
  editor.respond("GET", notes, { status: 401, body: { message: "401 Unauthorized" } })
  await openItem("issues", "5")
  assert.ok(editor.pages[0]?.markdown.includes("Sign in to read the replies"), editor.pages[0]?.markdown)
  editor.respond("GET", notes, { body: [
    { id: 1, body: "added a label", author: { username: "ada" }, created_at: "2026-01-02T00:00:00Z", system: true },
    { id: 2, body: "Hello", author: { username: "bob" }, created_at: "2026-01-02T00:00:00Z", system: false, internal: true },
  ] })
  await openItem("issues", "5")
  const text = editor.pages.at(-1)?.markdown ?? ""
  assert.ok(text.includes("### bob · internal · [") && text.includes("#note_2") && !text.includes("added a label"), text)
})

test("uses a self-managed GitLab after asking", async () => {
  const mine = "https://git.example.org:8443/api/v4/projects"
  const server = "git.example.org:8443"
  editor.setGit(status({ remotes: [{ name: "origin", server, path: "me/pond" }, { name: "upstream", server, path: "ducks/pond" }] }))
  assert.equal(await labels("pulls"), [`Choose the service of ${server}`])
  editor.answer("Self-managed GitLab")
  await openItem("pulls", "service")
  assert.equal(await labels("pulls"), ["Sign in first"])
  editor.answer("ada")
  await openItem("pulls", "signIn")
  editor.respond("GET", `${mine}/ducks%2Fpond/merge_requests?state=opened&per_page=50&page=1`, { body: [merge(5)] })
  assert.equal(await labels("pulls"), ["Merge 5"])
  editor.respond("GET", `${mine}/ducks%2Fpond`, { body: { id: 42, default_branch: "main" } })
  editor.respond("POST", `${mine}/me%2Fpond/merge_requests`, { status: 201, body: merge(6) })
  fill("A nest", "main", "", "Draft", "send")
  await run("create")
  assert.equal(JSON.parse(editor.requests.at(-1)?.body ?? ""), { title: "Draft: A nest", description: "", target_branch: "main", source_branch: "feature", target_project_id: 42 })
})
