// Runs inside every extension before its own code, as the body of a function
// that gets `native`. All of the public API is here, on top of a few native
// functions. extensions/sdk/quack.d.ts describes it.
"use strict"

class QuackError extends Error {
  constructor(code, message) {
    super(message)
    this.name = "QuackError"
    this.code = code
  }
}

class Disposable {
  constructor(dispose) { this.dispose = () => { const f = dispose; dispose = () => {}; f() } }
}

class AbortSignal {
  constructor() { this.aborted = false; this.reason = undefined; this._list = new Set() }
  onAbort(f) {
    if (this.aborted) { f(); return new Disposable(() => {}) }
    this._list.add(f)
    return new Disposable(() => this._list.delete(f))
  }
  throwIfAborted() { if (this.aborted) throw this.reason }
  _abort() {
    if (this.aborted) return
    this.aborted = true
    this.reason = new QuackError("Cancelled", "The operation was cancelled")
    for (const f of this._list) f()
    this._list.clear()
  }
}

// Everything crosses as JSON, so neither side can see the other's objects.
async function call(method, data, options) {
  const signal = options && options.signal
  if (signal) signal.throwIfAborted()
  const id = native.next()
  const stop = signal && signal.onAbort(() => native.cancel(id))
  try {
    const text = await native.call(id, method, JSON.stringify(data === undefined ? null : data))
    return text === "" ? undefined : JSON.parse(text)
  } catch (e) {
    if (e && e.quack) throw new QuackError(e.code, e.message)
    throw e
  } finally {
    if (stop) stop.dispose()
  }
}

const need = (ok, message) => { if (!ok) throw new QuackError("InvalidArgument", message) }

const handlers = new Map()
const commands = {
  register(id, handler) {
    need(typeof id === "string" && native.declared(id), `Declare the command "${id}" in quack.json`)
    need(handler && typeof handler.run === "function", `The command "${id}" needs a run function`)
    need(!handlers.has(id), `The command "${id}" already has a handler`)
    handlers.set(id, handler)
    return new Disposable(() => handlers.delete(id))
  },
}

const providers = new Map()
const views = {
  register(id, provider) {
    need(typeof id === "string" && native.declaredView(id), `Declare the view "${id}" in quack.json`)
    need(provider && typeof provider.items === "function", `The view "${id}" needs an items function`)
    need(!providers.has(id), `The view "${id}" already has a provider`)
    providers.set(id, provider)
    return new Disposable(() => providers.delete(id))
  },
  async refresh(id) {
    need(typeof id === "string" && native.declaredView(id), `Declare the view "${id}" in quack.json`)
    await call("views.refresh", { view: id })
  },
}

// Copy what the row needs, and fail here, where the message helps the author.
const icons = ["branch", "check", "clock", "close", "commit", "dot", "download", "file", "folder", "info", "merge", "pencil", "plus", "search", "tag", "upload", "warning"]
const colors = ["blue", "dim", "green", "purple", "red", "yellow"]
const rows = list => {
  need(Array.isArray(list), "items must return an array")
  if (list.length > 1000) throw new QuackError("TooLarge", "A list can have at most 1,000 items")
  const seen = new Set()
  return list.map(v => {
    need(v && typeof v.id === "string" && v.id !== "" && v.id.length <= 200, "Every item needs an id of 1 to 200 characters")
    need(!seen.has(v.id), `Two items have the id "${v.id}"`)
    seen.add(v.id)
    need(v.icon === undefined || icons.includes(v.icon), `There is no icon "${v.icon}". Use one of: ${icons.join(", ")}`)
    need(v.color === undefined || colors.includes(v.color), `There is no color "${v.color}". Use one of: ${colors.join(", ")}`)
    const menu = (v.menu || []).map(m => ({ id: String(m.id), label: String(m.label) }))
    need(menu.length <= 20, "A menu can have at most 20 entries")
    return { id: v.id, label: String(v.label), note: v.note === undefined ? "" : String(v.note), icon: v.icon, color: v.color, expandable: !!v.expandable, menu }
  })
}

const listeners = { change: new Set(), save: new Set(), activate: new Set() }
const listen = name => f => {
  need(typeof f === "function", "Pass a function")
  const denied = native.permitted("documents")
  if (denied) throw new QuackError("PermissionDenied", denied)
  listeners[name].add(f)
  return new Disposable(() => listeners[name].delete(f))
}

const documents = {
  active: () => call("documents.active"),
  read: (path, options) => call("documents.read", { path }, options),
  edit: (path, revision, edits) => call("documents.edit", { path, revision, edits }),
  onDidChange: listen("change"),
  onDidSave: listen("save"),
  onDidActivate: listen("activate"),
}

const project = {
  get name() { return native.project },
  readFile: (path, options) => call("project.readFile", { path }, options),
}

const response = r => ({
  status: r.status, ok: r.status >= 200 && r.status < 300, url: r.url, headers: r.headers,
  async text() { return r.body },
  async json() { return JSON.parse(r.body) },
})
const http = {
  async fetch(url, options = {}) {
    const { method = "GET", headers = {}, body = "", account = "", signal } = options
    if (account !== "") declaredAccount(account)
    return response(await call("http.fetch", { url: String(url), method, headers, body, account }, { signal }))
  },
}

const declaredAccount = id => {
  if (typeof id !== "string" || !native.account(id)) throw new QuackError("PermissionDenied", `Add "${id}" to permissions.accounts in quack.json`)
}
const accounts = {
  async current(id) { declaredAccount(id); return (await call("accounts.current", { account: id })) || null },
  async signOut(id) { declaredAccount(id); await call("accounts.signOut", { account: id }) },
}

const git = { status: options => call("git.status", undefined, options) }

const storage = {
  get: key => call("storage.get", { key }),
  set: (key, value) => call("storage.set", { key, value: value === undefined ? null : value }),
  remove: key => call("storage.remove", { key }),
}

const ui = {
  notify: (text, level = "info") => call("ui.notify", { text: String(text), level }),
  async setStatus(status) {
    if (!status) return call("ui.setStatus", { text: "" })
    const { text, command = "" } = status
    need(command === "" || native.declared(command), `Declare the command "${command}" in quack.json`)
    return call("ui.setStatus", { text: String(text), command })
  },
}

const show = v => {
  if (typeof v === "string") return v
  if (v instanceof Error) return v.stack || String(v)
  try { const s = JSON.stringify(v); return s === undefined ? String(v) : s } catch (_) { return String(v) }
}
const console = {}
for (const level of ["debug", "log", "info", "warn", "error"]) {
  console[level] = (...list) => native.log(level, list.map(show).join(" "))
}

const globals = {
  console, AbortSignal,
  setTimeout: (f, ms = 0, ...args) => { need(typeof f === "function", "Pass a function"); return native.setTimeout(() => f(...args), Math.max(0, Number(ms) || 0)) },
  clearTimeout: id => native.clearTimeout(Number(id) || 0),
}

const running = new Map()

// The only object that can take the focus. It belongs to one run of a command.
function context(id, signal) {
  const own = (method, data) => call(method, Object.assign({ run: id }, data), { signal })
  return {
    signal,
    async pick(items, options = {}) {
      const list = Array.from(items)
      const i = await own("ui.pick", {
        title: options.title || "", items: list.map(v => ({ label: String(v.label), note: v.note || "" })),
      })
      return i === null || i === undefined ? undefined : list[i].value
    },
    async prompt(options) {
      const s = await own("ui.prompt", { title: options.title, value: options.value || "" })
      return s === null ? undefined : s
    },
    open: (path, position) => own("project.open", { path, position }),
    showPage: page => own("ui.showPage", { title: String(page.title), markdown: String(page.markdown) }),
    async showView(id) {
      need(typeof id === "string" && native.declaredView(id), `Declare the view "${id}" in quack.json`)
      await own("ui.showView", { view: id })
    },
    openExternal: url => own("ui.openExternal", { url: String(url) }),
    async signIn(id, options = {}) {
      declaredAccount(id)
      return (await own("accounts.signIn", { account: id, server: options.server || "" })) || undefined
    },
    async send(url, options) {
      const { method = "POST", headers = {}, body = "", account, summary = "" } = options
      declaredAccount(account)
      const r = await own("http.send", { url: String(url), method, headers, body, account, summary: String(summary) })
      return r ? response(r) : undefined
    },
    async checkout({ remote, ref, branch }) { await own("git.checkout", { remote, ref, branch }) },
    async select(selection) {
      const list = Array.isArray(selection) ? selection : [selection]
      need(list.length > 0 && list.every(v => v && v.start && v.end), "Pass a range or a list of ranges")
      const at = p => ({ line: p.line, character: p.character })
      await own("documents.select", { selections: list.map(v => ({ start: at(v.start), end: at(v.end) })) })
    },
    async run(command) {
      const denied = native.quackCommand(String(command))
      if (denied) throw new QuackError(denied.code, denied.message)
      await own("quack.run", { command })
    },
    async exec(program) {
      const denied = native.program(String(program))
      if (denied) throw new QuackError(denied.code, denied.message)
      const r = await own("quack.exec", { program })
      if (!r) throw new QuackError("Cancelled", "The user didn't enter a command")
      return r
    },
    async publishProblems(problems) {
      const list = []
      for (const v of problems) {
        if (list.length === 2000) break
        need(v && typeof v.path === "string" && v.path !== "", "Every problem needs a path")
        const { line, character } = v.position || {}
        need(Number.isInteger(line) && line >= 0 && Number.isInteger(character) && character >= 0, "Every problem needs a position, with line and character from 0")
        need(v.severity === undefined || v.severity === "error" || v.severity === "warning", 'severity must be "error" or "warning"')
        list.push({
          path: v.path, position: { line, character }, severity: v.severity || "error",
          message: String(v.message).slice(0, 1000), code: v.code === undefined ? "" : String(v.code).slice(0, 40),
        })
      }
      await own("problems.publish", { problems: list })
    },
    async reviewPush() { await own("git.reviewPush", {}) },
  }
}

return {
  modules: { quack: { commands, views, accounts, documents, git, project, http, storage, ui, QuackError } },
  globals,
  missing: (kind, ids) => ids.filter(id => !(kind === "command" ? handlers : providers).has(id)),
  abort(id) { const s = running.get(id); if (s) s._abort() },
  async run(id, method, text) {
    const q = JSON.parse(text)
    const handler = method === "run" ? handlers.get(q.command) : providers.get(q.view)
    if (!handler) throw new QuackError("NotFound", `The extension has no handler for "${q.command || q.view}"`)
    const signal = new AbortSignal()
    running.set(id, signal)
    try {
      switch (method) {
        case "run": await handler.run(context(id, signal)); break
        case "items": return JSON.stringify(rows(await handler.items({ signal }, q.item)))
        case "open": if (handler.open) await handler.open(context(id, signal), q.item); break
        case "action":
          if (!handler.action) throw new QuackError("NotFound", `The view "${q.view}" has no action function`)
          await handler.action(context(id, signal), q.item, q.action)
      }
      return ""
    } finally { running.delete(id); signal._abort() }
  },
  event(name, data) {
    for (const f of listeners[name]) {
      try {
        const p = f(data)
        if (p && typeof p.then === "function") p.then(undefined, e => console.error(e))
      } catch (e) { console.error(e) }
    }
  },
}
