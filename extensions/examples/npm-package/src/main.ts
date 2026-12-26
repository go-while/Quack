import { commands, http, ui } from "quack"

const names = /^(@[a-z0-9~-][a-z0-9._~-]*\/)?[a-z0-9~-][a-z0-9._~-]*$/

export function activate(): void {
  commands.register("show", {
    async run(ctx) {
      const name = (await ctx.prompt({ title: "Name of the package" }))?.trim()
      if (!name) return
      if (!names.test(name)) {
        await ui.notify(`${name} is not the name of a package`, "warning")
        return
      }
      const url = `https://registry.npmjs.org/${name.replace("/", "%2F")}/latest`
      const res = await http.fetch(url, { signal: ctx.signal })
      if (res.status === 404) {
        await ui.notify(`There is no package ${name}`, "warning")
        return
      }
      if (!res.ok) throw new Error(`The registry answered ${res.status}`)
      await ctx.showPage({ title: name, markdown: describe(name, await res.json()) })
    },
  })
}

// Anything can come from a server, so check what it sent.
function describe(name: string, data: unknown): string {
  const info = (typeof data === "object" && data !== null ? data : {}) as Record<string, unknown>
  const text = (key: string) => (typeof info[key] === "string" ? info[key] : "unknown")
  const needs = Object.keys(typeof info.dependencies === "object" && info.dependencies !== null ? info.dependencies : {})
  return [
    `# ${name} ${text("version")}`,
    text("description"),
    `**License:** ${text("license")}`,
    `**Dependencies:** ${needs.length === 0 ? "none" : needs.map(s => `\`${s}\``).join(", ")}`,
  ].join("\n\n")
}
