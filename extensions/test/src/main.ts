// Uses all of the public API, to check the types, the runtime and the fake
// editor against each other. It is not an example. Those are in
// https://github.com/QuackEditor/quack-ext-template.
import { accounts, commands, documents, git, http, project, QuackError, storage, ui, views, type CommandContext, type Range, type ViewItem } from "quack"

const line = (n: number, from: number, to: number): Range => ({ start: { line: n, character: from }, end: { line: n, character: to } })

async function useEditor(ctx: CommandContext): Promise<void> {
  const doc = await documents.active()
  if (!doc) throw new QuackError("NotFound", "Open a file")
  const { text, revision } = await documents.read(doc.path, { signal: ctx.signal })
  const edited = await documents.edit(doc.path, revision, [{ range: line(0, 0, 0), text: `${project.name} ${text.length} ${doc.selections.length} ` }])
  if (edited.revision === revision) throw new Error("The revision stays")
  await ctx.select(line(0, 0, 1))
  await ctx.select([line(0, 2, 3), line(0, 0, 1)])
  await ctx.run("save")
  const choice = await ctx.pick([{ label: "One", value: 1, note: "first" }, { label: "Two", value: 2 }], { title: "Pick" })
  const name = await ctx.prompt({ title: "Name", value: "x" })
  await ui.notify(`${choice?.toFixed(1)} ${name?.toUpperCase()}`)
  await ui.setStatus({ text: "Done", command: "editor" })
  await ctx.showPage({ title: "Page", markdown: await project.readFile("a.md", { signal: ctx.signal }) })
  await ctx.open("b.txt", { line: 1, character: 2 })
  await ctx.showView("list")
  await views.refresh("list")
}

async function runPrograms(ctx: CommandContext): Promise<void> {
  const check = await ctx.exec("check")
  const build = await ctx.exec("build")
  await ui.setProblems([
    { path: "a.c", position: { line: check.code, character: 0 }, message: check.output, code: "E1" },
    { path: "b.c", position: { line: 0, character: 0 }, message: build.output, severity: build.truncated ? "error" : "warning" },
  ])
}

async function useServices(ctx: CommandContext): Promise<void> {
  const login = await accounts.current("example") ?? await ctx.signIn("example", { server: "api.example.com" })
  if (!login) return
  const open = await http.fetch("https://example.com/a", { signal: ctx.signal })
  const mine = await http.fetch("https://api.example.com/b", { account: "example" })
  const { n } = await mine.json<{ n: number }>()
  const sent = await ctx.send("https://api.example.com/c", { account: "example", summary: "Add", body: "{}", headers: { "Content-Type": "application/json" } })
  await storage.set("last", { login: login.name, text: await open.text(), n, sent: sent?.status ?? null })
  const last = await storage.get<{ n: number }>("last")
  await storage.remove("last")
  const status = await git.status()
  await ui.notify(`${status.branch} ${status.remotes[0]?.path} ${last?.n} ${await storage.get("last")}`, "warning")
  await ctx.checkout({ remote: "origin", ref: "refs/pull/1/head", branch: "pull-1" })
  await ctx.reviewPush()
  await ctx.openExternal("https://example.com/")
  await accounts.signOut("example")
}

// Each of these is a type error, and tsc fails if one isn't.
async function useWrongly(ctx: CommandContext): Promise<void> {
  const code = async (f: () => Promise<unknown>): Promise<string> => {
    try { await f() } catch (err) { return err instanceof QuackError ? err.code : String(err) }
    return "none"
  }
  const codes = [
    // @ts-expect-error unknown command
    await code(() => ctx.run("quit")),
    // @ts-expect-error no arguments
    await code(() => ctx.exec("other", ["x"])),
    // @ts-expect-error no position
    await code(() => ui.setProblems([{ path: "a", message: "b" }])),
    // @ts-expect-error unknown severity
    await code(() => ui.setProblems([{ path: "a", message: "b", position: { line: 0, character: 0 }, severity: "hint" }])),
    // @ts-expect-error a command, not text
    await code(() => ctx.select("all")),
  ]
  // @ts-expect-error there is no DOM
  codes.push(typeof document)
  // @ts-expect-error there is no Node.js
  codes.push(typeof process)
  await ui.notify(codes.join(" "))
}

export function activate(): void {
  commands.register("editor", { run: useEditor })
  commands.register("programs", { run: runPrograms })
  commands.register("services", { run: useServices })
  commands.register("wrong", { run: useWrongly })
  views.register("list", {
    items(_, parent): ViewItem[] {
      return parent === undefined
        ? [{ id: "a", label: "A", icon: "dot", color: "green", note: "1", expandable: true }]
        : [{ id: `${parent}/b`, label: "B", menu: [{ id: "tell", label: "Tell" }] }]
    },
    async open(ctx, id) { await ctx.open(id) },
    async action(_, id, action) { await ui.notify(`${action} ${id}`) },
  })
  const seen = (kind: string) => ({ path }: { readonly path: string }) => ui.notify(`${kind} ${path}`)
  documents.onDidChange(seen("change"))
  documents.onDidSave(seen("save"))
  documents.onDidActivate(seen("activate")).dispose()
}
