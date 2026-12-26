// What the screens need from a service. To add a service, write one file in
// providers/, then add it to `services` in repository.ts and to quack.json.

export interface Issue {
  readonly number: number
  readonly title: string
  /** Markdown. */
  readonly body: string
  readonly author: string
  readonly state: "open" | "closed" | "merged"
  /** The page in the browser. */
  readonly link: string
  /** In milliseconds since 1970. */
  readonly created: number
  readonly labels: readonly string[]
  /** How many replies the service counts. */
  readonly replies: number
}

export interface Reply {
  /** Markdown. */
  readonly body: string
  readonly author: string
  /** What the author is in the project, such as "member", or "". */
  readonly role: string
  readonly link: string
  readonly created: number
}

export interface Pull extends Issue {
  readonly draft: boolean
  /** The branch to merge into, and the one with the changes. */
  readonly base: string
  readonly branch: string
  /** The last commit. */
  readonly commit: string
}

export interface Check {
  readonly name: string
  readonly state: "passed" | "failed" | "running" | "skipped"
  readonly link: string
}

export interface Page<T> {
  readonly list: readonly T[]
  readonly more: boolean
}

export interface NewPull {
  readonly title: string
  readonly body: string
  readonly base: string
  /** The pushed branch, and the path of the repository that has it. */
  readonly branch: string
  readonly from: string
  readonly draft: boolean
}

export interface WriteRequest {
  readonly url: string
  readonly body: string
}

export interface Provider {
  /** How the service calls a pull request. */
  readonly pullName: string
  /** In front of the number of a pull request. */
  readonly pullMark: string
  pulls(page: number): Promise<Page<Pull>>
  issues(page: number): Promise<Page<Issue>>
  pull(number: number): Promise<Pull>
  issue(number: number): Promise<Issue>
  /** The replies to an issue, oldest first. */
  replies(issue: Issue, page: number): Promise<Page<Reply>>
  checks(pull: Pull): Promise<readonly Check[]>
  defaultBranch(): Promise<string>
  /** The ref with the commits of a pull request, also from a fork. */
  pullRef(number: number): string
  createPull(pull: NewPull): Promise<WriteRequest>
  created(answer: unknown): Pull
}

/** Reads JSON from the service, relative to the root of its API. */
export type Read = <T>(path: string) => Promise<{ readonly data: T; readonly more: boolean }>
