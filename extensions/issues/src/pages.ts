import type { Check, Issue, Provider, Pull, Reply } from "./provider"

const escape = (s: string): string => s.replace(/[\\`*_[\]<>#|~]/g, "\\$&").replace(/\s+/g, " ")

export function age(from: number, now: number): string {
  const minutes = Math.max(0, Math.floor((now - from) / 60_000))
  if (minutes < 60) return `${minutes}m`
  if (minutes < 1440) return `${Math.floor(minutes / 60)}h`
  if (minutes < 1440 * 60) return `${Math.floor(minutes / 1440)}d`
  return minutes < 525600 ? `${Math.floor(minutes / 43200)}mo` : `${Math.floor(minutes / 525600)}y`
}

const order: readonly Check["state"][] = ["failed", "running", "passed", "skipped"]

export function checksText(checks: readonly Check[]): string {
  if (checks.length === 0) return "No checks."
  const count = (state: Check["state"]) => checks.filter(c => c.state === state).length
  const total = order.filter(s => count(s) > 0).map(s => `${count(s)} ${s}`).join(", ")
  const rows = [...checks].sort((a, b) => order.indexOf(a.state) - order.indexOf(b.state)).map(c => {
    const name = c.link.startsWith("https://") ? `[${escape(c.name)}](${c.link.replace(/[()\s]/g, encodeURIComponent)})` : escape(c.name)
    return `- ${c.state === "failed" ? "**failed**" : c.state} · ${name}`
  })
  return `${total}\n\n${rows.join("\n")}`
}

// Quack shows at most 256 KiB. Leave room for the rest of the page.
const pageBytes = 240_000
const bodyBytes = 120_000

const size = (s: string): number => {
  let n = 0
  for (const c of s) n += c < "\x80" ? 1 : c < "\u0800" ? 2 : c < "\u{10000}" && c.length === 1 ? 3 : 4
  return n
}

function cut(s: string, bytes: number): string {
  if (s.length * 3 <= bytes || size(s) <= bytes) return s
  let n = 0
  let end = 0
  for (const c of s) {
    if ((n += size(c)) > bytes) break
    end += c.length
  }
  return s.slice(0, end) + "\n\n…"
}

/**
 * Text that people wrote, made safe to put between other texts. A code block,
 * comment or tag that nobody closed would hide what follows, and a line across
 * the page would look like the start of another reply.
 */
export function part(text: string): string {
  let fence: { readonly mark: string; readonly indent: string } | undefined
  const out: string[] = []
  let plain = ""
  for (const line of text.trim().split(/\r\n?|\n/)) {
    if (fence) {
      const end = /^\s*(`{3,}|~{3,})\s*$/.exec(line)?.[1]
      if (end && end.startsWith(fence.mark)) fence = undefined
      out.push(line)
      continue
    }
    const start = /^(\s*(?:(?:[-*+]|\d+[.)])\s+)*)(`{3,}(?=[^`]*$)|~{3,})/.exec(line)
    if (start) fence = { indent: " ".repeat(start[1]?.length ?? 0), mark: start[2] ?? "" }
    if (/^ {0,3}([-*_])[ \t]*(?:\1[ \t]*){2,}$/.test(line)) out.push("", "· · ·", "")
    else out.push(line)
    plain += line.replace(/`[^`]*`/g, "") + "\n"
  }
  if (fence) out.push(fence.indent + fence.mark)
  else if (plain.lastIndexOf("<!--") > plain.lastIndexOf("-->")) out.push("-->")
  else {
    const tags = [...plain.matchAll(/<(\/?)(pre|script|style|textarea)\b/gi)]
    const last = tags[tags.length - 1]
    if (last && last[1] === "") out.push(`</${last[2]}>`)
  }
  return out.join("\n")
}

const body = (v: Issue): string => v.body.trim() === "" ? "No description." : part(cut(v.body, bodyBytes))

const head = (v: Issue, mark: string, state: string): string => {
  const labels = v.labels.length > 0 ? ` · ${v.labels.map(escape).join(", ")}` : ""
  return `# ${escape(v.title)}\n\n${mark}${v.number} · ${state}${labels} · [Open in browser](${v.link})`
}

const link = (text: string, url: string): string => url.startsWith("https://") ? `[${text}](${url.replace(/[()\s]/g, encodeURIComponent)})` : text

const ago = (from: number, now: number): string => now - from < 60_000 ? "just now" : `${age(from, now)} ago`

const byline = (author: string, about: string, url: string, created: number, now: number): string =>
  `### ${[escape(author), about, link(ago(created, now), url)].filter(s => s !== "").join(" · ")}`

/** The replies that were read, or why they can't be shown. */
export type Thread = { readonly replies: readonly Reply[]; readonly more: boolean } | { readonly problem: string }

/** An issue and its replies, each under its author. */
export function issuePage(v: Issue, thread: Thread, now: number): { title: string; markdown: string } {
  const state = v.replies === 0 ? v.state : `${v.state} · ${v.replies === 1 ? "1 reply" : `${v.replies} replies`}`
  const parts = [head(v, "#", state), `${byline(v.author, "opened this", v.link, v.created, now)}\n\n${body(v)}`]
  if ("problem" in thread) parts.push(thread.problem)
  else {
    let left = pageBytes - size(parts.join())
    let shown = 0
    for (const r of thread.replies) {
      const about = [r.author === v.author ? "author" : "", r.role].filter(s => s !== "").join(", ")
      const text = `${byline(r.author, about, r.link, r.created, now)}\n\n${r.body.trim() === "" ? "No text." : part(r.body)}`
      left -= size(text) + 10
      if (left < 0) break
      parts.push(text)
      shown++
    }
    if (shown < thread.replies.length || thread.more) parts.push(`The first ${shown} replies are shown. ${link("Read the rest in the browser", v.link)}`)
  }
  return { title: `#${v.number} ${v.title}`, markdown: parts.join("\n\n---\n\n") }
}

export const pullPage = (v: Pull, provider: Provider, checks: string) => ({
  title: `${provider.pullMark}${v.number} ${v.title}`,
  markdown: `${head(v, provider.pullMark, `${v.draft && v.state === "open" ? "draft" : v.state} · ${escape(v.author)}`)}\n\n${escape(v.branch)} → ${escape(v.base)}\n\n## Checks\n\n${checks}\n\n## Description\n\n${body(v)}`,
})
