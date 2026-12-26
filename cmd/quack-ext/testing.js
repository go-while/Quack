// A fake editor for `quack-ext test`. It answers the calls that quack and the
// host would answer. extensions/sdk/quack.d.ts describes the module.
"use strict"

const reject = (code, message) => { throw { quack: true, code, message } }
const tests = []
let api, state

const fresh = () => ({
  active: undefined, documents: new Map(), files: new Map(), routes: [], requests: [], answers: [],
  notices: [], opened: [], pages: [], refreshed: [], status: null, view: undefined, storage: new Map(),
  git: undefined, accounts: new Map(), links: [], checkouts: [], pushReviews: 0, ran: [], programs: new Map(), executed: [], problems: [],
})
state = fresh()

const offset = (text, p) => {
  const lines = text.split("\n")
  if (!Number.isInteger(p.line) || p.line < 0 || p.line >= lines.length || !Number.isInteger(p.character) || p.character < 0 || p.character > lines[p.line].length) {
    reject("InvalidArgument", `There is no position ${p.line}:${p.character}`)
  }
  let at = p.character
  for (let i = 0; i < p.line; i++) at += lines[i].length + 1
  return at
}
const zero = { line: 0, character: 0 }
const doc = path => state.documents.get(path) || reject("NotFound", `${path} is not open`)
const answer = (kind, title) => {
  const a = state.answers.shift()
  if (!a) throw new Error(`The command opened a ${kind} "${title}", but the test has no answer for it. Add one with editor.answer().`)
  return a.value
}

const respond = r => {
  state.requests.push(r)
  const route = state.routes.findLast(v => v.method === r.method && v.url === r.url)
  if (!route) throw new Error(`The test has no response for ${r.method} ${r.url}. Add one with editor.respond().`)
  const { status = 200, headers = {}, body = "" } = route.response
  return { status, headers, url: r.url, body: typeof body === "string" ? body : JSON.stringify(body) }
}
const checkAccount = r => {
  const login = state.accounts.get(r.account)
  if (!login) reject("SignedOut", "Sign in first")
  const denied = native.accountRequest(login.server, JSON.stringify(r))
  if (denied) reject("PermissionDenied", denied)
}

const methods = {
  "documents.active": () => {
    const d = state.documents.get(state.active)
    return d ? { path: state.active, revision: String(d.revision), selection: d.selections[0], selections: d.selections } : null
  },
  "documents.read": ({ path }) => { const d = doc(path); return { text: d.text, revision: String(d.revision) } },
  "documents.edit": ({ path, revision, edits }) => {
    const d = doc(path)
    if (String(d.revision) !== revision) reject("StaleDocument", `${path} has changed since it was read`)
    const list = edits.map(e => [offset(d.text, e.range.start), offset(d.text, e.range.end), e.text]).sort((a, b) => a[0] - b[0])
    for (let i = 0; i < list.length; i++) {
      if (list[i][0] > list[i][1] || i > 0 && list[i][0] < list[i - 1][1]) reject("InvalidArgument", "Edits must not overlap")
    }
    let text = d.text
    for (const [a, b, s] of list.reverse()) text = text.slice(0, a) + s + text.slice(b)
    d.text = text
    d.revision++
    return { text: "", revision: String(d.revision) }
  },
  "documents.select": ({ selections }) => {
    const d = state.documents.get(state.active)
    if (!d) reject("NotFound", "There is no document in the current tab")
    if (selections.length > 1000) reject("TooLarge", "There can be at most 1,000 selections")
    const list = selections.map(v => [offset(d.text, v.start), offset(d.text, v.end)]).sort((a, b) => a[0] - b[0])
    list.forEach((v, i) => {
      if (v[0] > v[1] || i > 0 && (v[0] < list[i - 1][1] || v[0] === list[i - 1][0])) reject("InvalidArgument", "Selections must not overlap or start at the same place")
    })
    d.selections = selections
    return null
  },
  "quack.run": ({ command }) => { state.ran.push(command); return null },
  "quack.exec": ({ program }) => {
    state.executed.push(program)
    const r = state.programs.get(program)
    if (r === undefined) throw new Error(`The test has no result for the program "${program}". Add one with editor.setProgram().`)
    return r === null ? null : { code: r.code || 0, output: r.output || "", truncated: !!r.truncated }
  },
  "problems.publish": ({ problems }) => {
    state.problems = problems.map(v => {
      const { code, ...rest } = v
      return code === "" ? rest : v
    })
    return null
  },
  "project.readFile": ({ path }) => state.files.has(path) ? state.files.get(path) : reject("NotFound", `There is no file ${path}`),
  "project.open": ({ path, position }) => { state.opened.push(position ? { path, position } : { path }); return null },
  "http.fetch": async r => {
    if (r.account) {
      if (r.method !== "GET" && r.method !== "HEAD") reject("InvalidArgument", "Use ctx.send to change something with an account")
      checkAccount(r)
    } else {
      const denied = native.hostPermitted(r.url)
      if (denied) reject("PermissionDenied", denied)
    }
    return respond(r)
  },
  "http.send": async ({ run, summary, ...r }) => {
    checkAccount(r)
    if (answer("confirmation", summary) !== "send") return null
    return respond(r)
  },
  "accounts.current": ({ account }) => state.accounts.get(account) || null,
  "accounts.signOut": ({ account }) => { state.accounts.delete(account); return null },
  "accounts.signIn": ({ account, server }) => {
    const name = answer("sign-in", account)
    if (name === undefined) return null
    state.accounts.set(account, { name, server: native.account(account).server || server })
    return state.accounts.get(account)
  },
  "git.status": () => state.git || reject("NotFound", "This project has no Git repository"),
  "git.checkout": ({ remote, ref, branch }) => { state.checkouts.push({ remote, ref, branch }); return null },
  "git.reviewPush": () => { state.pushReviews++; return null },
  "ui.openExternal": ({ url }) => {
    if (!url.startsWith("https://")) reject("InvalidArgument", "Only https links can be opened")
    state.links.push(url)
    return null
  },
  "storage.get": ({ key }) => state.storage.has(key) ? state.storage.get(key) : null,
  "storage.set": ({ key, value }) => { state.storage.set(key, value); return null },
  "storage.remove": ({ key }) => { state.storage.delete(key); return null },
  "ui.notify": n => { state.notices.push(n); return null },
  "ui.setStatus": s => { state.status = s.text === "" ? null : s.command ? { text: s.text, command: s.command } : { text: s.text }; return null },
  "ui.showPage": ({ title, markdown }) => {
    if (markdown.length > 256 << 10) reject("TooLarge", "A page can have at most 256 KiB")
    state.pages.push({ title, markdown })
    return null
  },
  "ui.showView": ({ view }) => { state.view = view; return null },
  "views.refresh": ({ view }) => { state.refreshed.push(view); return null },
  "ui.pick": ({ title, items }) => {
    const label = answer("picker", title)
    if (label === undefined) return null
    const i = items.findIndex(v => v.label === label)
    if (i < 0) throw new Error(`The picker has no item "${label}". It has: ${items.map(v => v.label).join(", ")}`)
    return i
  },
  "ui.prompt": ({ title }) => { const s = answer("prompt", title); return s === undefined ? null : s },
}

const editor = {
  setDocument(path, text, options = {}) {
    const old = state.documents.get(path)
    state.documents.set(path, { text, revision: old ? old.revision + 1 : 1, selections: options.selections || [options.selection || { start: zero, end: zero }] })
    if (options.active !== false) state.active = path
  },
  text: path => doc(path).text,
  selections: path => doc(path).selections,
  setFile(path, text) { state.files.set(path, text) },
  respond(method, url, response) { state.routes.push({ method, url, response }) },
  answer(value) { state.answers.push({ value }) },
  async emit(name, event) { api.event(name, event); await null },
  setGit(status) { state.git = status },
  signIn(account, login) { state.accounts.set(account, login) },
  get links() { return state.links },
  get checkouts() { return state.checkouts },
  setProgram(name, result) { state.programs.set(name, result === undefined ? null : result) },
  get executed() { return state.executed },
  get problems() { return state.problems },
  get ran() { return state.ran },
  get pushReviews() { return state.pushReviews },
  get requests() { return state.requests },
  get notices() { return state.notices },
  get opened() { return state.opened },
  get pages() { return state.pages },
  get refreshed() { return state.refreshed },
  get status() { return state.status },
  get view() { return state.view },
}

const show = v => { const s = JSON.stringify(v); return s === undefined ? String(v) : s }
const same = (a, b) => {
  if (Object.is(a, b)) return true
  if (typeof a !== "object" || typeof b !== "object" || !a || !b || Array.isArray(a) !== Array.isArray(b)) return false
  const ka = Object.keys(a), kb = Object.keys(b)
  return ka.length === kb.length && ka.every(k => Object.prototype.hasOwnProperty.call(b, k) && same(a[k], b[k]))
}
const assert = {
  ok(v, message) { if (!v) throw new Error(message || `Expected a true value, got ${show(v)}`) },
  equal(got, want) { if (!same(got, want)) throw new Error(`Got  ${show(got)}\nWant ${show(want)}`) },
  async rejects(f, code) {
    try { await f() } catch (e) {
      if (code !== undefined && e.code !== code) throw new Error(`Expected the error ${code}, got ${e.code || e}`)
      return
    }
    throw new Error("Expected an error")
  },
}

let runs = 0
const start = (method, q) => api.run(--runs, method, JSON.stringify(q))
return {
  native: Object.assign({}, native, {
    async call(id, method, data) {
      const denied = native.permitted(method)
      if (denied) reject("PermissionDenied", denied)
      await null
      const v = await methods[method](JSON.parse(data))
      return v === undefined ? "" : JSON.stringify(v)
    },
    cancel() {},
  }),
  module: {
    editor, assert,
    test(name, run) { tests.push({ name, run }) },
    run: async command => { await start("run", { command }) },
    items: async (view, parent) => JSON.parse(await start("items", { view, item: parent })),
    openItem: async (view, item) => { await start("open", { view, item }) },
    runAction: async (view, item, action) => { await start("action", { view, item, action }) },
  },
  connect(v) { api = v },
  names: () => tests.map(t => t.name).join("\n"),
  count: () => tests.length,
  start: async i => { await tests[i].run() },
}
