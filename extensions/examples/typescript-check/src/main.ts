import { commands, ui, type Problem } from "quack"

/** Reads lines such as "src/a.ts(3,5): error TS2322: Not a string." */
export function parse(output: string): Problem[] {
  const problems: Problem[] = []
  for (const line of output.split("\n")) {
    const m = /^(.+)\((\d+),(\d+)\): (error|warning) (TS\d+): (.*)$/.exec(line)
    if (m) {
      const [, path, row, column, severity, code, message] = m as unknown as string[]
      problems.push({
        path: path!, position: { line: Number(row) - 1, character: Number(column) - 1 },
        severity: severity === "warning" ? "warning" : "error", message: message!, code: code!,
      })
    }
  }
  return problems
}

export function activate(): void {
  commands.register("check", {
    async run(ctx) {
      await ctx.run("saveAll")
      const { code, output } = await ctx.exec("check")
      const problems = parse(output)
      await ctx.publishProblems(problems)
      if (problems.length > 0) return
      if (code === 0) {
        await ui.notify("No type errors")
      } else {
        // Not an error in the code, such as a missing tsconfig.json.
        await ui.notify(output.split("\n").find(line => line.trim() !== "") ?? `tsc ended with code ${code}`, "warning")
      }
    },
  })
}
