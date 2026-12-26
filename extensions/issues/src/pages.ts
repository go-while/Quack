import type { Check, Issue, Provider, Pull } from "./provider"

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

const limit = 200_000

function body(v: Issue): string {
  const text = v.body.trim()
  if (text === "") return "No description."
  return text.length > limit ? text.slice(0, limit) + "\n\n…" : text
}

const head = (v: Issue, mark: string, state: string): string => {
  const labels = v.labels.length > 0 ? ` · ${v.labels.map(escape).join(", ")}` : ""
  return `# ${escape(v.title)}\n\n${mark}${v.number} · ${state} · ${escape(v.author)}${labels} · [Open in browser](${v.link})`
}

export const issuePage = (v: Issue) => ({ title: `#${v.number} ${v.title}`, markdown: `${head(v, "#", v.state)}\n\n---\n\n${body(v)}` })

export const pullPage = (v: Pull, provider: Provider, checks: string) => ({
  title: `${provider.pullMark}${v.number} ${v.title}`,
  markdown: `${head(v, provider.pullMark, v.draft && v.state === "open" ? "draft" : v.state)}\n\n${escape(v.branch)} → ${escape(v.base)}\n\n## Checks\n\n${checks}\n\n## Description\n\n${body(v)}`,
})
