import type { Check, Issue, Provider, Pull, Read } from "../provider"

interface IssueData {
  iid: number
  title: string
  description: string | null
  author: { username: string } | null
  state: string
  web_url: string
  created_at: string
  labels: string[]
  user_notes_count?: number
}
interface NoteData { id: number; body: string; author: { username: string } | null; created_at: string; system: boolean; internal?: boolean }
interface PullData extends IssueData { draft?: boolean; source_branch: string; target_branch: string; sha: string | null }
interface PipelineData { id: number; project_id: number }
interface JobData { name: string; status: string; web_url: string; allow_failure?: boolean }

const issue = (v: IssueData): Issue => ({
  number: v.iid, title: v.title, body: v.description ?? "", author: v.author?.username ?? "ghost",
  state: v.state === "opened" ? "open" : v.state === "merged" ? "merged" : "closed", link: v.web_url, created: Date.parse(v.created_at), labels: v.labels,
  replies: v.user_notes_count ?? 0,
})
const pull = (v: PullData): Pull => ({ ...issue(v), draft: v.draft ?? false, base: v.target_branch, branch: v.source_branch, commit: v.sha ?? "" })
const result = (v: JobData): Check["state"] => {
  switch (v.status) {
    case "success": return "passed"
    case "failed": return v.allow_failure ? "skipped" : "failed"
    case "canceled": return "failed"
    case "skipped": case "manual": return "skipped"
  }
  return "running"
}

export function gitlab(path: string, root: string, read: Read): Provider {
  const project = `/projects/${encodeURIComponent(path)}`
  return {
    pullName: "merge request",
    pullMark: "!",
    async pulls(page) {
      const { data, more } = await read<PullData[]>(`${project}/merge_requests?state=opened&per_page=50&page=${page}`)
      return { list: data.map(pull), more }
    },
    async issues(page) {
      const { data, more } = await read<IssueData[]>(`${project}/issues?state=opened&per_page=50&page=${page}`)
      return { list: data.map(issue), more }
    },
    pull: async n => pull((await read<PullData>(`${project}/merge_requests/${n}`)).data),
    issue: async n => issue((await read<IssueData>(`${project}/issues/${n}`)).data),
    async replies({ number, link }, page) {
      const { data, more } = await read<NoteData[]>(`${project}/issues/${number}/notes?sort=asc&order_by=created_at&per_page=100&page=${page}`)
      const list = data.filter(v => !v.system).map(v => ({ // the others say what changed, such as a label
        body: v.body, author: v.author?.username ?? "ghost", role: v.internal ? "internal" : "", link: `${link}#note_${v.id}`, created: Date.parse(v.created_at),
      }))
      return { list, more }
    },
    async checks({ number }) {
      const pipeline = (await read<PipelineData[]>(`${project}/merge_requests/${number}/pipelines?per_page=1`)).data[0]
      if (!pipeline) return []
      // The pipeline of a fork belongs to the fork.
      const jobs = await read<JobData[]>(`/projects/${pipeline.project_id}/pipelines/${pipeline.id}/jobs?per_page=100`)
      return jobs.data.map((v): Check => ({ name: v.name, state: result(v), link: v.web_url }))
    },
    defaultBranch: async () => (await read<{ default_branch: string }>(project)).data.default_branch,
    pullRef: n => `refs/merge-requests/${n}/head`,
    async createPull(v) {
      const fields: Record<string, unknown> = { title: v.draft ? `Draft: ${v.title}` : v.title, description: v.body, target_branch: v.base, source_branch: v.branch }
      // The project with the branch sends the request.
      if (v.from !== path) fields["target_project_id"] = (await read<{ id: number }>(project)).data.id
      return { url: `${root}/projects/${encodeURIComponent(v.from)}/merge_requests`, body: JSON.stringify(fields) }
    },
    created: answer => pull(answer as PullData),
  }
}
