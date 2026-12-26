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

const http = {
  async fetch(url, options = {}) {
    const { method = "GET", headers = {}, body = "", signal } = options
    const r = await call("http.fetch", { url: String(url), method, headers, body }, { signal })
    return {
      status: r.status, ok: r.status >= 200 && r.status < 300, url: r.url, headers: r.headers,
      async text() { return r.body },
      async json() { return JSON.parse(r.body) },
    }
  },
}

const storage = {
  get: key => call("storage.get", { key }),
  set: (key, value) => call("storage.set", { key, value: value === undefined ? null : value }),
  remove: key => call("storage.remove", { key }),
}

const ui = { notify: (text, level = "info") => call("ui.notify", { text: String(text), level }) }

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
  }
}

return {
  modules: { quack: { commands, documents, project, http, storage, ui, QuackError } },
  globals,
  missing: ids => ids.filter(id => !handlers.has(id)),
  abort(id) { const s = running.get(id); if (s) s._abort() },
  async run(id, command) {
    const handler = handlers.get(command)
    if (!handler) throw new QuackError("NotFound", `The extension has no handler for "${command}"`)
    const signal = new AbortSignal()
    running.set(id, signal)
    try { await handler.run(context(id, signal)) } finally { running.delete(id); signal._abort() }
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
