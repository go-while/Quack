import { commands, ui, type Problem } from "quack"

/**
 * Reads "file:line:column: message" and "file:line: message", which many
 * tools print. The message can start with "error:" or "warning:". esbuild
 * prints the message first, above the place.
 */
export function parse(output: string): Problem[] {
  const problems: Problem[] = []
  let title: { severity: "error" | "warning"; message: string } | undefined
  for (const line of output.split("\n")) {
    const head = /\[(ERROR|WARNING)\] (.+)$/.exec(line)
    if (head) {
      title = { severity: head[1] === "WARNING" ? "warning" : "error", message: head[2]! }
      continue
    }
    const m = /^\s*((?:[A-Za-z]:[\\/])?[^:\s][^:]*):(\d+)(?::(\d+))?:\s*(.*)$/.exec(line)
    if (!m) continue
    const [, path, row, column, text] = m
    const kind = /^(?:fatal )?(error|warning|note|info)\b[^:]*:\s*/i.exec(text!)
    const message = title?.message ?? text!.slice(kind?.[0].length ?? 0)
    const severity = title?.severity ?? (kind?.[1]?.toLowerCase() === "warning" ? "warning" : "error")
    const extra = /^(note|info)$/i.test(kind?.[1] ?? "")
    // esbuild counts columns from 0 and the others from 1.
    const first = title ? 0 : 1
    title = undefined
    if (message === "" || extra || Number(row) === 0) continue
    problems.push({ path: path!, position: { line: Number(row) - 1, character: Math.max(0, Number(column ?? first) - first) }, severity, message })
  }
  return problems
}

export function activate(): void {
  commands.register("build", {
    async run(ctx) {
      await ctx.run("saveAll")
      const { code, output } = await ctx.exec("build")
      const problems = parse(output)
      await ctx.publishProblems(problems)
      if (code === 0) {
        await ui.notify(problems.length > 0 ? "Built, with warnings" : "Built")
      } else if (problems.length === 0) {
        const last = output.trim().split("\n").pop()
        await ui.notify(`The build failed · ${last || `code ${code}`}`, "warning")
      }
    },
  })
}
