import { accounts, http, QuackError, type Login, type Response } from "quack"
import type { Read } from "./provider"

export interface Service {
  /** In "accounts" of quack.json. */
  readonly account: string
  /** The API's server, or "" to use the one of the login. */
  readonly server: string
  /** In front of every path. */
  readonly root: string
}

export class Paused extends Error {}

/** Servers that asked us to wait, and until when. */
const paused = new Map<string, number>()

const clock = (at: number): string => {
  const d = new Date(at)
  return `${d.getHours()}:${String(d.getMinutes()).padStart(2, "0")}`
}

/** When a refused request can be tried again, if a limit was the reason. */
export function retryAt(res: Pick<Response, "status" | "headers">, now: number): number | undefined {
  if (res.status !== 403 && res.status !== 429) return undefined
  const h = res.headers
  const after = Number(h["retry-after"])
  if (after > 0) return now + Math.min(after, 86400) * 1000
  const left = h["x-ratelimit-remaining"] ?? h["ratelimit-remaining"]
  const reset = Number(h["x-ratelimit-reset"] ?? h["ratelimit-reset"]) * 1000
  if (left === "0" && reset > now) return Math.min(reset, now + 86400_000)
  return res.status === 429 ? now + 60_000 : undefined
}

export async function login(service: Service): Promise<Login> {
  const found = await accounts.current(service.account)
  if (!found) throw new QuackError("SignedOut", "Sign in first")
  return found
}

/** The message in the error of a service, which has many forms. */
export function reason(status: number, body: string): string {
  try {
    const v = JSON.parse(body) as { message?: unknown; error?: unknown; errors?: unknown }
    const parts: string[] = []
    const add = (x: unknown): void => {
      if (typeof x === "string") parts.push(x)
      else if (Array.isArray(x)) x.forEach(add)
      else if (x && typeof x === "object") "message" in x ? add(x.message) : Object.values(x).forEach(add)
    }
    add(v.message ?? v.error)
    add(v.errors)
    if (parts.length > 0) return parts.join(" · ")
  } catch { /* not JSON */ }
  return `The server answered ${status}`
}

/** Signed in, requests use that login only. Otherwise they read what is public. */
export function reader(service: Service, signal: AbortSignal): Read {
  return async <T>(path: string) => {
    const user = await accounts.current(service.account)
    const server = user?.server ?? service.server
    if (server === "") throw new QuackError("SignedOut", "Sign in first")
    const until = paused.get(server) ?? 0
    if (Date.now() < until) throw new Paused(`${server} asks to wait until ${clock(until)}`)

    let url = `https://${server}${service.root}${path}`
    const options = { headers: { Accept: "application/json" }, signal, ...(user ? { account: service.account } : {}) }
    let res = await http.fetch(url, options)
    // A renamed repository. Quack doesn't follow redirects with an account.
    for (let i = 0; user && i < 3 && res.status >= 300 && res.status < 400 && res.headers["location"]; i++) {
      url = res.headers["location"]
      res = await http.fetch(url, options)
    }
    if (!res.ok) {
      const at = retryAt(res, Date.now())
      if (at !== undefined) {
        paused.set(server, at)
        throw new Paused(`${server} asks to wait until ${clock(at)}`)
      }
      // Services hide private projects instead of refusing.
      if (!user && (res.status === 401 || res.status === 403 || res.status === 404)) throw new QuackError("SignedOut", "Sign in to see private projects")
      throw new Error(reason(res.status, await res.text()))
    }
    return { data: await res.json<T>(), more: /rel="?next"?/.test(res.headers["link"] ?? "") }
  }
}
