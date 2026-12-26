import { accounts, git, QuackError, storage, type CommandContext, type GitRemote, type GitStatus } from "quack"
import { reader, type Service } from "./api"
import type { Provider, Read } from "./provider"
import { github } from "./providers/github"
import { gitlab } from "./providers/gitlab"

interface Kind extends Service {
  readonly title: string
  readonly make: (path: string, root: string, read: Read) => Provider
}

const services = {
  github: { title: "GitHub", account: "github", server: "api.github.com", root: "", make: github },
  gitlab: { title: "GitLab", account: "gitlab", server: "gitlab.com", root: "/api/v4", make: gitlab },
  githubServer: { title: "GitHub Enterprise", account: "githubServer", server: "", root: "/api/v3", make: github },
  gitlabServer: { title: "Self-managed GitLab", account: "gitlabServer", server: "", root: "/api/v4", make: gitlab },
} satisfies Record<string, Kind>
type ServiceName = keyof typeof services

const known: Readonly<Record<string, ServiceName>> = { "github.com": "github", "ssh.github.com": "github", "gitlab.com": "gitlab", "altssh.gitlab.com": "gitlab" }

/** A server that the user has to describe first, since its name doesn't tell. */
export class UnknownServer extends Error {
  constructor(readonly server: string) { super(`Choose the service of ${server}`) }
}

export interface Repository {
  readonly status: GitStatus
  readonly remote: GitRemote
  readonly service: Kind
  readonly provider: Provider
}

const signature = (status: GitStatus): string => "repository:" + status.remotes.map(r => `${r.server}/${r.path}`).sort().join(" ")

async function serviceOf(server: string): Promise<Kind> {
  const name = known[server] ?? await storage.get<string>(`service:${server}`)
  if (typeof name === "string" && name in services) return services[name as ServiceName]
  throw new UnknownServer(server)
}

/** The repository with the issues. A fork usually has it as "upstream". */
export async function repository(signal: AbortSignal): Promise<Repository> {
  const status = await git.status({ signal })
  const chosen = await storage.get<string>(signature(status))
  const by = (name: string | null) => status.remotes.find(r => r.name === name)
  const remote = by(chosen) ?? by("upstream") ?? by("origin") ?? status.remotes[0]
  if (!remote) throw new QuackError("NotFound", "This repository has no remote")
  const service = await serviceOf(remote.server)
  const login = await accounts.current(service.account)
  const server = service.server || login?.server || ""
  return { status, remote, service, provider: service.make(remote.path, `https://${server}${service.root}`, reader(service, signal)) }
}

export async function chooseService(ctx: CommandContext, server: string): Promise<boolean> {
  const list = (Object.keys(services) as ServiceName[]).map(value => ({ label: services[value].title, note: services[value].server, value }))
  const name = await ctx.pick(list, { title: `What runs on ${server}?` })
  if (name) await storage.set(`service:${server}`, name)
  return name !== undefined
}

/** Asks which remote to use. False if the user gave up. */
export async function chooseRepository(ctx: CommandContext): Promise<boolean> {
  const status = await git.status({ signal: ctx.signal })
  if (status.remotes.length === 0) throw new QuackError("NotFound", "This repository has no remote")
  const remote = await ctx.pick(status.remotes.map(r => ({ label: `${r.server}/${r.path}`, note: r.name, value: r })), { title: "Issues and pull requests from" })
  if (!remote) return false
  if (!known[remote.server] && !await chooseService(ctx, remote.server)) return false
  await storage.set(signature(status), remote.name)
  return true
}

/** The repository, after asking what is missing. */
export async function askRepository(ctx: CommandContext): Promise<Repository | undefined> {
  try {
    return await repository(ctx.signal)
  } catch (e) {
    if (!(e instanceof UnknownServer)) throw e
    return await chooseService(ctx, e.server) ? repository(ctx.signal) : undefined
  }
}

export const signIn = (ctx: CommandContext, { service, remote }: Repository) => ctx.signIn(service.account, { server: remote.server })
