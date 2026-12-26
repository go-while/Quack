import { documents, views, type ViewItem } from "quack"

export function activate(): void {
  views.register("list", {
    async items({ signal }) {
      const doc = await documents.active()
      if (!doc) return []
      const { text } = await documents.read(doc.path, { signal })
      return headings(text).map(h => row(doc.path, h))
    },
    async open(ctx, item) {
      const { path, line } = JSON.parse(item) as { path: string; line: number }
      await ctx.open(path, { line, character: 0 })
    },
  })
  // These never start the extension. They only reach one that is running.
  documents.onDidChange(() => views.refresh("list"))
  documents.onDidActivate(() => views.refresh("list"))
}

interface Heading {
  readonly level: number
  readonly title: string
  readonly line: number
}

function row(path: string, { level, title, line }: Heading): ViewItem {
  return { id: JSON.stringify({ path, line }), label: "  ".repeat(level - 1) + title, note: String(line + 1), icon: "tag" }
}

export function headings(text: string): Heading[] {
  const list: Heading[] = []
  let fence = ""
  text.split(/\r?\n/).forEach((s, line) => {
    const mark = /^ {0,3}(`{3,}|~{3,})/.exec(s)?.[1]
    if (fence !== "") {
      if (mark?.startsWith(fence)) fence = ""
    } else if (mark) {
      fence = mark
    } else {
      const found = /^(#{1,6})\s+(.*?)(\s+#+)?\s*$/.exec(s)
      if (found?.[1] && found[2]) list.push({ level: found[1].length, title: found[2], line })
    }
  })
  return list.slice(0, 1000)
}
