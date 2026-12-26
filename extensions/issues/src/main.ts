import { accounts, commands, QuackError, ui, views, type CommandContext, type ViewItem, type ViewProvider } from "quack"
import { login, Paused, reason } from "./api"
import { age, checksText, issuePage, pullPage, type Thread } from "./pages"
import type { Issue, Page, Provider, Pull, Reply } from "./provider"
import { askRepository, chooseRepository, chooseService, repository, signIn, UnknownServer, type Repository } from "./repository"

const message = (e: unknown): string => e instanceof Error ? e.message : String(e)

const row = (v: Issue, now: number): ViewItem => ({
  id: String(v.number), label: v.title, note: `${v.number} · ${age(v.created, now)}`, icon: "dot", color: "green",
  menu: [{ id: "browser", label: "Open in Browser" }],
})
const pullRow = (v: Pull, now: number): ViewItem => ({
  ...row(v, now), icon: "branch", color: v.draft ? "dim" : "green",
  menu: [{ id: "checkout", label: "Check Out" }, { id: "browser", label: "Open in Browser" }],
})

/** What to show instead of a list, if the user can do something about it. */
function remedy(e: unknown): ViewItem | undefined {
  if (e instanceof UnknownServer) return { id: "service", label: e.message, icon: "info", color: "blue" }
  if (e instanceof QuackError && e.code === "SignedOut") return { id: "signIn", label: e.message, icon: "info", color: "blue" }
  return undefined
}

const refresh = async (): Promise<void> => { await Promise.all([views.refresh("pulls"), views.refresh("issues")]) }

function list<T extends Issue>(view: string, load: (p: Provider, page: number) => Promise<Page<T>>, show: (v: T, now: number) => ViewItem,
  open: (ctx: CommandContext, p: Provider, n: number) => Promise<void>): ViewProvider {
  let pages = 1
  let last: { readonly of: string; readonly rows: readonly ViewItem[] } | undefined
  return {
    async items({ signal }) {
      let of = ""
      try {
        const repo = await repository(signal)
        of = `${repo.remote.server}/${repo.remote.path}`
        if (last && last.of !== of) [last, pages] = [undefined, 1]
        const rows = new Map<string, ViewItem>() // one that moves to the next page meanwhile comes twice
        let more = true
        for (let page = 1; more && page <= pages; page++) {
          const got = await load(repo.provider, page)
          const now = Date.now()
          for (const v of got.list) rows.set(String(v.number), show(v, now))
          more = got.more
        }
        if (more && rows.size < 900) rows.set("more", { id: "more", label: "Load more", icon: "plus", color: "blue" })
        last = { of, rows: [...rows.values()] }
        return last.rows
      } catch (e) {
        const fix = remedy(e)
        if (fix) return [fix]
        if (e instanceof Paused && last?.of === of) return [{ id: "paused", label: e.message, icon: "clock", color: "yellow" }, ...last.rows]
        throw e
      }
    },
    async open(ctx, item) {
      switch (item) {
        case "paused": return
        case "more": pages++; return views.refresh(view)
        case "service": case "signIn": {
          let repo: Repository | undefined
          try { repo = await repository(ctx.signal) } catch (e) {
            if (!(e instanceof UnknownServer)) throw e
            if (await chooseService(ctx, e.server)) return refresh()
            return
          }
          if (await signIn(ctx, repo)) await refresh()
          return
        }
      }
      await open(ctx, (await repository(ctx.signal)).provider, Number(item))
    },
    async action(ctx, item, action) {
      const repo = await repository(ctx.signal)
      const n = Number(item)
      if (action === "checkout") return checkout(ctx, repo, n)
      await ctx.openExternal((await (view === "pulls" ? repo.provider.pull(n) : repo.provider.issue(n))).link)
    },
  }
}

const checkout = (ctx: CommandContext, { remote, provider }: Repository, n: number) =>
  ctx.checkout({ remote: remote.name, ref: provider.pullRef(n), branch: `pr/${n}` })

/** Enough for about any issue, and few requests of a small hourly limit. */
const threadPages = 10

async function thread(ctx: CommandContext, provider: Provider, issue: Issue): Promise<Thread> {
  if (issue.replies === 0) return { replies: [], more: false }
  const replies: Reply[] = []
  try {
    for (let page = 1; page <= threadPages; page++) {
      const got = await provider.replies(issue, page)
      replies.push(...got.list)
      if (!got.more) return { replies, more: false }
    }
  } catch (e) {
    if (ctx.signal.aborted) throw e
    if (replies.length === 0) {
      const signedOut = e instanceof QuackError && e.code === "SignedOut"
      return { problem: signedOut ? "Sign in to read the replies: **Issues & Pull Requests: Sign In**." : `The replies are not available: ${message(e)}` }
    }
  }
  return { replies, more: true }
}

async function openIssue(ctx: CommandContext, provider: Provider, n: number): Promise<void> {
  const issue = await provider.issue(n)
  await ctx.showPage(issuePage(issue, await thread(ctx, provider, issue), Date.now()))
}

async function openPull(ctx: CommandContext, provider: Provider, n: number): Promise<void> {
  const pull = await provider.pull(n)
  const checks = await provider.checks(pull).then(checksText, e => {
    if (ctx.signal.aborted) throw e
    return `Not available: ${message(e)}`
  })
  await ctx.showPage(pullPage(pull, provider, checks))
}

async function pickPull(ctx: CommandContext): Promise<void> {
  const repo = await askRepository(ctx)
  if (!repo) return
  const { list } = await repo.provider.pulls(1)
  if (list.length === 0) return ui.notify(`There are no open ${repo.provider.pullName}s`)
  const n = await ctx.pick(list.map(v => ({ label: `${repo.provider.pullMark}${v.number} ${v.title}`, note: v.author, value: v.number })), { title: "Check out" })
  if (n !== undefined) await checkout(ctx, repo, n)
}

async function create(ctx: CommandContext): Promise<void> {
  const repo = await askRepository(ctx)
  if (!repo) return
  const { status, service, provider, remote } = repo
  if (!status.branch) throw new Error("Switch to a branch first")
  const { pushed } = status
  if (!pushed?.upToDate) {
    const review = await ctx.pick([
      { label: "Review the push", value: true },
      ...(pushed ? [{ label: "Continue with what is on the server", value: false }] : []),
    ], { title: pushed ? `${status.branch} differs from ${pushed.remote}/${pushed.branch}` : `${status.branch} is not on a server yet` })
    if (review === undefined) return
    if (review) return ctx.reviewPush()
  }
  const from = status.remotes.find(r => r.name === pushed?.remote)
  if (!pushed || !from) throw new Error(`${status.branch} is not on a server yet`)
  if (from.server !== remote.server) throw new Error(`${status.branch} is on ${from.server}, but the ${provider.pullName} would be on ${remote.server}`)

  // Reading may work without a login, but writing doesn't.
  const { repo: ready, user } = await login(service).then(user => ({ repo, user }), async e => {
    if (!(e instanceof QuackError) || e.code !== "SignedOut") throw e
    const user = await signIn(ctx, repo)
    return { repo: user && await repository(ctx.signal), user }
  })
  if (!ready || !user) return

  const target = await ready.provider.defaultBranch()
  const title = (await ctx.prompt({ title: `Title of the ${provider.pullName}`, value: status.subject }))?.trim()
  if (!title) return
  const base = (await ctx.prompt({ title: `Merge ${pushed.branch} into`, value: target }))?.trim()
  if (!base) return
  if (from.path === remote.path && base === pushed.branch) throw new Error("Choose another branch than the one with the changes")
  const body = await ctx.prompt({ title: "Description, or nothing" })
  if (body === undefined) return
  const draft = await ctx.pick([{ label: "Ready for review", value: false }, { label: "Draft", value: true }], { title: `${user.name} opens this as` })
  if (draft === undefined) return

  const request = await ready.provider.createPull({ title, body, base, branch: pushed.branch, from: from.path, draft })
  const res = await ctx.send(request.url, {
    account: service.account, body: request.body, headers: { "Accept": "application/json", "Content-Type": "application/json" },
    summary: `Open a ${provider.pullName} on ${remote.path} from ${from.path === remote.path ? "" : `${from.path} `}${pushed.branch}, pushed to ${pushed.remote}`,
  })
  if (!res) return
  if (!res.ok) throw new Error(reason(res.status, await res.text()))
  const pull = provider.created(await res.json())
  await ui.notify(`Created ${provider.pullMark}${pull.number}`)
  await views.refresh("pulls")
  await ctx.showPage(pullPage(pull, provider, "They start soon. Open it again to see them."))
}

export function activate(): void {
  views.register("pulls", list("pulls", (p, page) => p.pulls(page), pullRow, openPull))
  views.register("issues", list("issues", (p, page) => p.issues(page), row, openIssue))
  commands.register("checkout", { run: pickPull })
  commands.register("create", { run: create })
  commands.register("choose", { async run(ctx) { if (await chooseRepository(ctx)) await refresh() } })
  commands.register("signIn", {
    async run(ctx) {
      const repo = await askRepository(ctx)
      const user = repo && await signIn(ctx, repo)
      if (!user) return
      await ui.notify(`Signed in to ${user.server} as ${user.name} in this project`)
      await refresh()
    },
  })
  commands.register("signOut", {
    async run(ctx) {
      const { service } = await repository(ctx.signal)
      await accounts.signOut(service.account)
      await ui.notify(`Signed out of ${service.title} in this project`)
      await refresh()
    },
  })
}
