import type { Check, Issue, Provider, Pull, Read, Reply } from "../provider"

interface IssueData {
  number: number
  title: string
  body: string | null
  user: { login: string } | null
  state: string
  html_url: string
  created_at: string
  labels: ({ name?: string } | string)[]
  pull_request?: unknown
  comments?: number
}
interface CommentData { body: string | null; user: { login: string } | null; author_association: string; html_url: string; created_at: string }
interface PullData extends IssueData {
  draft?: boolean
  merged_at: string | null
  base: { ref: string }
  head: { ref: string; sha: string }
}
interface RunData { name: string; status: string; conclusion: string | null; html_url: string | null }
interface StatusData { context: string; state: string; target_url: string | null }

const issue = (v: IssueData): Issue => ({
  number: v.number, title: v.title, body: v.body ?? "", author: v.user?.login ?? "ghost", state: v.state === "open" ? "open" : "closed",
  link: v.html_url, created: Date.parse(v.created_at), labels: v.labels.map(l => typeof l === "string" ? l : l.name ?? ""),
  replies: v.comments ?? 0,
})
const roles: Readonly<Record<string, string>> = { OWNER: "owner", MEMBER: "member", COLLABORATOR: "collaborator" }
const reply = (v: CommentData): Reply => ({
  body: v.body ?? "", author: v.user?.login ?? "ghost", role: roles[v.author_association] ?? "", link: v.html_url, created: Date.parse(v.created_at),
})
const pull = (v: PullData): Pull => ({
  ...issue(v), state: v.merged_at ? "merged" : v.state === "open" ? "open" : "closed",
  draft: v.draft ?? false, base: v.base.ref, branch: v.head.ref, commit: v.head.sha,
})
const result = (state: string | null): Check["state"] => {
  switch (state) {
    case "success": return "passed"
    case "neutral": case "skipped": return "skipped"
    case null: case "pending": return "running"
  }
  return "failed"
}

export function github(path: string, root: string, read: Read): Provider {
  const repo = `/repos/${path}`
  return {
    pullName: "pull request",
    pullMark: "#",
    async pulls(page) {
      const { data, more } = await read<PullData[]>(`${repo}/pulls?state=open&per_page=50&page=${page}`)
      return { list: data.map(pull), more }
    },
    async issues(page) {
      const { data, more } = await read<IssueData[]>(`${repo}/issues?state=open&per_page=50&page=${page}`)
      return { list: data.filter(v => !v.pull_request).map(issue), more } // GitHub counts pull requests as issues
    },
    pull: async n => pull((await read<PullData>(`${repo}/pulls/${n}`)).data),
    issue: async n => issue((await read<IssueData>(`${repo}/issues/${n}`)).data),
    async replies({ number }, page) {
      const { data, more } = await read<CommentData[]>(`${repo}/issues/${number}/comments?per_page=100&page=${page}`)
      return { list: data.map(reply), more }
    },
    async checks({ commit }) {
      const [runs, status] = await Promise.all([
        read<{ check_runs: RunData[] }>(`${repo}/commits/${commit}/check-runs?per_page=100`),
        read<{ statuses: StatusData[] }>(`${repo}/commits/${commit}/status?per_page=100`),
      ])
      return [
        ...runs.data.check_runs.map((v): Check => ({ name: v.name, state: v.status === "completed" ? result(v.conclusion ?? "") : "running", link: v.html_url ?? "" })),
        ...status.data.statuses.map((v): Check => ({ name: v.context, state: result(v.state), link: v.target_url ?? "" })),
      ]
    },
    defaultBranch: async () => (await read<{ default_branch: string }>(repo)).data.default_branch,
    pullRef: n => `refs/pull/${n}/head`,
    createPull: async v => ({
      url: `${root}${repo}/pulls`,
      body: JSON.stringify({ title: v.title, body: v.body, base: v.base, head: v.from === path ? v.branch : `${v.from.split("/")[0]}:${v.branch}`, draft: v.draft }),
    }),
    created: answer => pull(answer as PullData),
  }
}
