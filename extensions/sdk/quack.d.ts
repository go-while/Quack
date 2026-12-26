/**
 * The API of Quack extensions, version 1.
 *
 * Quack never waits for an extension. An extension starts when the user runs
 * one of its commands or opens one of its views, every call returns a promise, and events arrive after
 * the fact. Code that runs for over a second without `await` is stopped.
 */
declare module "quack" {
  /** Why a call failed. Compare `code`, since messages can change. */
  export type ErrorCode =
    /** Any other failure. */
    | "Failed"
    /** The user cancelled the command, or its signal was aborted. */
    | "Cancelled"
    /** quack.json lacks the permission. The message says which one to add. */
    | "PermissionDenied"
    /** The document has changed since the given revision. Read it again. */
    | "StaleDocument"
    /** There is no such file or open document. */
    | "NotFound"
    /** A text, response or edit is over its limit. */
    | "TooLarge"
    | "InvalidArgument"
    /** More than 64 calls are waiting for an answer. */
    | "Busy"
    /** The user went on to something else, so this command can't take the focus. */
    | "UserMoved"
    /** The request got no response. An HTTP error status is not an error. */
    | "Network"
    /** The user hasn't signed in to the account, or the login no longer works. Offer `ctx.signIn`. */
    | "SignedOut"

  export class QuackError extends Error {
    constructor(code: ErrorCode, message: string)
    readonly name: "QuackError"
    readonly code: ErrorCode
  }

  export interface Disposable {
    /** Undoes the registration. Later calls do nothing. */
    dispose(): void
  }

  /** Lines and characters start at 0. Characters count UTF-16 units, like string indexes. */
  export interface Position {
    readonly line: number
    readonly character: number
  }

  /** `end` is not included. An empty range is a caret or a place to insert at. */
  export interface Range {
    readonly start: Position
    readonly end: Position
  }

  /** Options of calls that can take long. */
  export interface CallOptions {
    /** Stops the call with the error "Cancelled". */
    readonly signal?: AbortSignal
  }

  export interface PickItem<T> {
    readonly label: string
    /** Shown in a dimmer color at the right. */
    readonly note?: string
    /** What `pick` returns for this item. It is never shown. */
    readonly value: T
  }

  /**
   * Belongs to one run of a command. Only this object can take the focus. If
   * the user has typed, clicked or switched tabs since starting the command,
   * its methods fail with "UserMoved", and Quack shows a notice instead.
   */
  export interface CommandContext {
    /** Aborted when the user cancels the command, and once it has finished. */
    readonly signal: AbortSignal

    /**
     * Shows a list that the user can filter. At most 1,000 items.
     * @returns the value of the chosen item, or undefined if the user closed the list
     * @example
     * const n = await ctx.pick([{ label: "One", value: 1 }, { label: "Two", value: 2 }])
     */
    pick<T>(items: Iterable<PickItem<T>>, options?: { readonly title?: string }): Promise<T | undefined>

    /**
     * Asks for one line of text.
     * @returns the text, or undefined if the user closed the field
     */
    prompt(options: { readonly title: string; readonly value?: string }): Promise<string | undefined>

    /**
     * Opens a file of the project in a tab.
     * @param path relative to the project, with forward slashes
     */
    open(path: string, position?: Position): Promise<void>

    /**
     * Shows a read-only page in place of the editor, until the user closes it
     * or opens a file. It replaces an earlier page. At most 256 KiB of
     * Markdown. Images show their alternative text, and HTML is left out.
     * @example
     * await ctx.showPage({ title: "Issue 12", markdown: `# ${issue.title}\n\n${issue.body}` })
     */
    showPage(page: { readonly title: string; readonly markdown: string }): Promise<void>

    /** Opens a view of this extension in the sidebar. */
    showView(id: string): Promise<void>

    /** Opens an https link in the browser. */
    openExternal(url: string): Promise<void>

    /**
     * Lets the user choose a login for this project. Quack asks for it, checks
     * whose it is and keeps the token, which the extension never sees.
     * @param account from `"accounts"` in permissions
     * @param options.server suggested when quack.json names no server. The user can change it.
     * @returns the login, or undefined if the user gave up
     * @throws QuackError "SignedOut" if the login doesn't work
     */
    signIn(account: string, options?: { readonly server?: string }): Promise<Login | undefined>

    /**
     * Changes something on a server with the user's account. Quack shows the
     * account, the address, the body and your summary, and sends it only if the
     * user agrees. Needs `"write": true` in the account. Redirects are not followed.
     * @returns undefined if the user declined
     * @throws QuackError "SignedOut"
     * @example
     * const res = await ctx.send("https://api.example.com/items", {
     *   account: "example", summary: "Add an item", body: JSON.stringify({ title }),
     *   headers: { "Content-Type": "application/json" },
     * })
     * if (res && !res.ok) throw new Error(`The server answered ${res.status}`)
     */
    send(url: string, options: SendOptions): Promise<Response | undefined>

    /**
     * Fetches `ref` into the local branch `branch` and switches to it. Quack
     * asks what to do with drafts. An existing branch only moves forward.
     * Needs `"git": "checkout"`. Resolves once the fetch is done.
     * @throws QuackError "Failed" if the branch has other commits or is the current one, or "Busy"
     * @example
     * await ctx.checkout({ remote: "origin", ref: "refs/pull/42/head", branch: "pr/42" })
     */
    checkout(options: { readonly remote: string; readonly ref: string; readonly branch: string }): Promise<void>

    /**
     * Selects text in the current document, scrolls to it and moves the focus
     * there. Of several selections, the first is the main one. An empty range
     * is a caret. Needs `"documents": "read"`. At most 1,000 selections in a
     * document of up to 1 MiB, without overlaps.
     * @throws QuackError "NotFound" without a document, or "InvalidArgument"
     * @example
     * const doc = await documents.active()
     * if (doc) await ctx.select({ start: { line: doc.selection.start.line, character: 0 }, end: doc.selection.end })
     */
    select(selection: Range | readonly Range[]): Promise<void>

    /**
     * Runs one of Quack's own commands, as the command palette would. List it
     * in `"commands"` in permissions. Resolves once it has started: a save can
     * still be running, and after a command that opens a field, such as
     * "find", the other methods of `ctx` fail with "UserMoved".
     * @throws QuackError "PermissionDenied", or "Failed" if it isn't available here
     * @example
     * await ctx.run("save")
     */
    run(command: QuackCommand): Promise<void>

    /**
     * Runs a program in the project's folder and waits until it ends. Declare
     * it under `"programs"` in permissions, where the user approves the exact
     * command, or under `"customPrograms"`, for which the user types one. You
     * can't pass arguments, and there is no shell or input.
     *
     * It waits for saves in progress first. The user can go on typing or switch
     * tabs, and it doesn't fail with "UserMoved". Running
     * the same program again stops the earlier one, whose call fails with
     * "Cancelled". It also stops with `ctx.signal`, when the command ends, and
     * after 10 minutes. At most 4 run at once.
     * @throws QuackError "PermissionDenied", "NotFound" if it isn't installed,
     * "Cancelled", "Busy", or "Failed" if a save failed or it took too long. A
     * program that reports errors doesn't throw, so check `code`.
     * @example
     * // "programs": { "check": ["npx", "--no-install", "tsc", "--noEmit", "--pretty", "false"] }
     * const { code, output } = await ctx.exec("check")
     */
    exec(program: string): Promise<ExecResult>

    /**
     * Shows Quack's review of what a push would send. Only the user can push.
     * Needs `"git": "checkout"`. Resolves at once, so end the command after it.
     */
    reviewPush(): Promise<void>
  }

  export interface ExecResult {
    /** 0 usually means success. -1 if a signal ended the program. */
    readonly code: number
    /** What it printed to stdout and stderr, in order, with \n line ends and without colors. */
    readonly output: string
    /** Whether the output was over 1 MiB. Only its start is here. */
    readonly truncated: boolean
  }

  export interface Problem {
    /** Relative to the project, or absolute. A file outside of the project is listed but can't be opened. */
    readonly path: string
    /** Counts from 0, while most compilers count from 1. */
    readonly position: Position
    /** "error" by default. */
    readonly severity?: "error" | "warning"
    /** At most 1,000 characters. */
    readonly message: string
    /** Such as "TS2322". */
    readonly code?: string
  }

  /** The commands that `ctx.run` accepts. */
  export type QuackCommand =
    | "addCursorAbove" | "addCursorBelow" | "deleteLine" | "duplicateLineDown" | "duplicateLineUp" | "expandSelection"
    | "find" | "findInProject" | "findNext" | "findPrevious" | "goBack" | "goForward" | "goToLastEdit" | "goToLine"
    | "goToMatchingBracket" | "goToSymbol" | "indentWithSpaces" | "indentWithTabs" | "insertLineAbove"
    | "insertLineBelow" | "joinLines" | "lastTab" | "lowercase" | "moveLineDown" | "moveLineUp" | "newTab"
    | "nextChangedFile" | "nextGitChange" | "nextTab" | "previousChangedFile" | "previousGitChange" | "previousTab"
    | "quickOpen" | "redo" | "reopenTab" | "replace" | "revealFile" | "save" | "saveAll" | "selectAll"
    | "selectAllOccurrences" | "selectBrackets" | "selectLine" | "selectNextOccurrence" | "shrinkSelection"
    | "sortLinesAscending" | "sortLinesDescending" | "splitSelection" | "switchTest" | "toggleBranchPanel"
    | "toggleComment" | "toggleFileBlame" | "toggleGitView" | "toggleLineBlame" | "toggleProblems" | "toggleWordWrap"
    | "trimWhitespace" | "undo" | "uppercase"

  export interface CommandHandler {
    run(ctx: CommandContext): Promise<void> | void
  }

  export namespace commands {
    /**
     * Sets the code of a command. Call it in `activate`, once for each command
     * in quack.json, which also holds the title.
     * @throws QuackError "InvalidArgument" if quack.json doesn't declare the command
     * @example
     * export function activate(): void {
     *   commands.register("hello", { run: () => ui.notify("Hello") })
     * }
     */
    function register(id: string, handler: CommandHandler): Disposable
  }

  export type Icon =
    | "branch" | "check" | "clock" | "close" | "commit" | "dot" | "download" | "file" | "folder" | "info"
    | "merge" | "pencil" | "plus" | "search" | "tag" | "upload" | "warning"

  export type Color = "blue" | "dim" | "green" | "purple" | "red" | "yellow"

  export interface ViewItem {
    /** Identifies the item in the whole view, also after a refresh. 1 to 200 characters. */
    readonly id: string
    /** One line. */
    readonly label: string
    /** Shown in a dimmer color at the right. Keep it short. */
    readonly note?: string
    readonly icon?: Icon
    /** Of the icon. "dim" by default. */
    readonly color?: Color
    /** Whether the item has children. Quack asks `items` for them once the user expands it. */
    readonly expandable?: boolean
    /** Entries of the context menu. `action` runs them. At most 20. */
    readonly menu?: readonly { readonly id: string; readonly label: string }[]
  }

  export interface ViewProvider {
    /**
     * Returns the rows below `parent`, or the top rows without one. At most
     * 1,000. Quack calls it when the user opens the view or expands an item,
     * and after a refresh. It shows the old rows until the new ones arrive.
     */
    items(ctx: { readonly signal: AbortSignal }, parent?: string): Promise<readonly ViewItem[]> | readonly ViewItem[]
    /** Called when the user opens an item that isn't expandable. A newer one cancels it. */
    open?(ctx: CommandContext, item: string): Promise<void> | void
    /** Called with the id of the chosen entry of an item's menu. */
    action?(ctx: CommandContext, item: string, action: string): Promise<void> | void
  }

  /** Lists in the sidebar. The user opens them from the command palette. */
  export namespace views {
    /**
     * Sets the code of a view. Call it in `activate`, once for each view in
     * quack.json, which also holds the title.
     * @throws QuackError "InvalidArgument" if quack.json doesn't declare the view
     * @example
     * let count = 50
     * views.register("issues", {
     *   async items({ signal }) {
     *     const issues = await load(count, signal)
     *     const rows: ViewItem[] = issues.map(v => ({ id: `issue-${v.id}`, label: v.title, icon: "dot", color: "green" }))
     *     return issues.length < count ? rows : [...rows, { id: "more", label: "Load more" }]
     *   },
     *   async open(ctx, item) {
     *     if (item === "more") { count += 50; return views.refresh("issues") }
     *     await ctx.showPage(await describe(item, ctx.signal))
     *   },
     * })
     */
    function register(id: string, provider: ViewProvider): Disposable

    /** Asks for the rows again if the view is open. Selected and expanded items stay. At most 4 times a second. */
    function refresh(id: string): Promise<void>
  }

  export interface ActiveDocument {
    /** Relative to the project, with forward slashes. */
    readonly path: string
    readonly revision: string
    /** The main selection. */
    readonly selection: Range
    /** All selections, with the main one first. At most 1,000. */
    readonly selections: readonly Range[]
  }

  export interface DocumentText {
    /** Lines end in "\n", or "\r\n" if the file has those. */
    readonly text: string
    /** Pass it to `edit`. */
    readonly revision: string
  }

  export interface TextEdit {
    readonly range: Range
    readonly text: string
  }

  /** Open documents, including unsaved changes. Needs `"documents": "read"` in permissions. */
  export namespace documents {
    /** The document in the current tab, or null, for example in a comparison or a binary file. */
    function active(): Promise<ActiveDocument | null>

    /**
     * Reads an open document of at most 1 MiB.
     * @throws QuackError "NotFound" if it isn't open, or "TooLarge"
     */
    function read(path: string, options?: CallOptions): Promise<DocumentText>

    /**
     * Changes the document in the current tab as one undo step, without saving
     * it. Needs `"documents": "edit"`. All ranges refer to the text of
     * `revision` and must not overlap. At most 1,000 edits and 1 MiB of text.
     * @returns the new revision
     * @throws QuackError "StaleDocument" if the user has typed since. Read the
     * document again and compute new edits, or give up.
     * @example
     * const doc = await documents.active()
     * if (doc) {
     *   const { text, revision } = await documents.read(doc.path)
     *   const start = { line: 0, character: 0 }
     *   if (!text.startsWith("//")) await documents.edit(doc.path, revision, [{ range: { start, end: start }, text: "// Title\n" }])
     * }
     */
    function edit(path: string, revision: string, edits: readonly TextEdit[]): Promise<{ readonly revision: string }>

    /**
     * Called after the user pauses typing. Several changes arrive as one event,
     * and a busy extension can miss some.
     */
    function onDidChange(f: (event: { readonly path: string }) => void | Promise<void>): Disposable
    /** Called after a file was saved. It can't change or delay the save. */
    function onDidSave(f: (event: { readonly path: string }) => void | Promise<void>): Disposable
    /** Called after another document came into view. */
    function onDidActivate(f: (event: { readonly path: string }) => void | Promise<void>): Disposable
  }

  export namespace project {
    /** The name of the project's folder. */
    const name: string

    /**
     * Reads a UTF-8 file of at most 1 MiB from disk, without unsaved changes.
     * Needs `"project": "read"`.
     * @param path relative to the project, with forward slashes
     * @throws QuackError "NotFound", "TooLarge" or "InvalidArgument"
     */
    function readFile(path: string, options?: CallOptions): Promise<string>
  }

  export interface Login {
    readonly name: string
    /** With the port, if it isn't 443. */
    readonly server: string
  }

  /**
   * Logins that the user chose for this project. quack.json describes each
   * account, see `"accounts"` in its schema. Extensions never see a token.
   */
  export namespace accounts {
    /** The chosen login, or null. It isn't checked before the first request. */
    function current(account: string): Promise<Login | null>
    /** Forgets the login in this project. */
    function signOut(account: string): Promise<void>
  }

  export interface GitRemote {
    readonly name: string
    /** In lowercase. For SSH this can be an alias from the user's SSH settings. */
    readonly server: string
    /** Without slashes around it and without ".git", such as "owner/name". */
    readonly path: string
  }

  export interface GitStatus {
    /** Empty if no branch is checked out. */
    readonly branch: string
    /** The full commit ID, or empty before the first commit. */
    readonly head: string
    /** The first line of the last commit message. */
    readonly subject: string
    /** Where the branch was pushed to, as of the last fetch or push, or null. */
    readonly pushed: { readonly remote: string; readonly branch: string; /** Whether nothing is left to push or pull. */ readonly upToDate: boolean } | null
    readonly remotes: readonly GitRemote[]
  }

  export namespace git {
    /**
     * Needs `"git": "read"`.
     * @throws QuackError "NotFound" if the project has no repository
     */
    function status(options?: CallOptions): Promise<GitStatus>
  }

  export interface SendOptions {
    /** From `"accounts"` in permissions. */
    readonly account: string
    /** "POST" by default. */
    readonly method?: "POST" | "PUT" | "PATCH" | "DELETE"
    /** Accept, Accept-Language, Content-Type, If-None-Match, If-Modified-Since, User-Agent and names that end in -Version. */
    readonly headers?: Readonly<Record<string, string>>
    /** At most 1 MiB. */
    readonly body?: string
    /** Tells the user what this does, in one line. */
    readonly summary: string
  }

  export interface FetchOptions extends CallOptions {
    /**
     * Adds the user's login for this account. The URL must be on its server,
     * the method GET or HEAD, and the headers those that `ctx.send` allows.
     * Redirects are not followed. Use `ctx.send` to change something.
     */
    readonly account?: string
    /** "GET" by default. */
    readonly method?: "GET" | "HEAD" | "POST" | "PUT" | "PATCH" | "DELETE"
    readonly headers?: Readonly<Record<string, string>>
    /** At most 1 MiB. */
    readonly body?: string
  }

  export interface Response {
    readonly status: number
    /** Whether the status is 200 to 299. */
    readonly ok: boolean
    /** After redirects. */
    readonly url: string
    /** Names are in lowercase. */
    readonly headers: Readonly<Record<string, string>>
    text(): Promise<string>
    /** Parses the body. The type is not checked, so validate what matters. */
    json<T = unknown>(): Promise<T>
  }

  export namespace http {
    /**
     * Sends an https request to a host listed in `"hosts"` in permissions, with
     * a limit of 30 seconds and a 3 MiB response. Redirects can only lead to
     * listed hosts. A request with an account needs no entry in `"hosts"`.
     * @throws QuackError "PermissionDenied", "Network", "TooLarge" or "SignedOut"
     * @example
     * const res = await http.fetch("https://api.example.com/items", { signal: ctx.signal })
     * if (!res.ok) throw new Error(`The server answered ${res.status}`)
     * const items = await res.json<{ name: string }[]>()
     */
    function fetch(url: string, options?: FetchOptions): Promise<Response>
  }

  /** What JSON can hold. */
  export type Json = null | boolean | number | string | readonly Json[] | { readonly [key: string]: Json }

  /** Values that stay after a restart. All windows share them. At most 1 MiB. Not for secrets. */
  export namespace storage {
    /** @returns null if there is no value */
    function get<T extends Json = Json>(key: string): Promise<T | null>
    function set(key: string, value: Json): Promise<void>
    function remove(key: string): Promise<void>
  }

  export namespace ui {
    /** Shows a short message for four seconds, without taking the focus. */
    function notify(text: string, level?: "info" | "warning"): Promise<void>

    /**
     * Shows a label in the status bar while the extension runs, or removes it
     * with null. An extension has one label, and it is hidden in a narrow window.
     * @example
     * await ui.setStatus({ text: "3 reviews", command: "reviews" })
     */
    function setStatus(status: { /** At most 40 characters. */ readonly text: string; /** Runs on a click. */ readonly command?: string } | null): Promise<void>

    /**
     * Shows problems in the Problems panel, where the user can click one to go
     * there. Each call replaces the whole list of this extension, and an empty
     * one clears it. It leaves the problems of language servers alone, and
     * keeps the first 2,000. Works while the user goes on typing. The panel
     * opens by itself only while a command of this extension runs.
     * @example
     * await ui.setProblems([{ path: "src/a.ts", position: { line: 2, character: 4 }, message: "Missing name" }])
     */
    function setProblems(problems: Iterable<Problem>): Promise<void>
  }
}

/** Only in *.test.ts, run by `quack-ext test`. */
declare module "quack/test" {
  import type { ExecResult, GitStatus, Json, Login, Position, Problem, QuackCommand, Range, ViewItem } from "quack"

  /** Adds a test. Each one gets a new extension and an empty fake editor. */
  export function test(name: string, run: () => void | Promise<void>): void

  /** Runs a command like the user would, and fails if the command fails. */
  export function run(command: string): Promise<void>

  /** Asks a view for its rows, like opening it or expanding `parent` would. */
  export function items(view: string, parent?: string): Promise<ViewItem[]>
  /** Opens an item of a view, like a click. */
  export function openItem(view: string, item: string): Promise<void>
  /** Runs an entry of the menu of an item. */
  export function runAction(view: string, item: string, action: string): Promise<void>

  export const assert: {
    ok(value: unknown, message?: string): asserts value
    /** Compares objects and arrays by their content. */
    equal<T>(got: T, want: T): void
    /** Expects an error, with this `code` if given. */
    rejects(f: () => Promise<unknown>, code?: string): Promise<void>
  }

  export interface FakeResponse {
    /** 200 by default. */
    readonly status?: number
    readonly headers?: Readonly<Record<string, string>>
    /** Anything but a string is sent as JSON. */
    readonly body?: Json
  }

  export const editor: {
    /** Opens a document or replaces its text, like typing would. It becomes the current tab by default. */
    setDocument(path: string, text: string, options?: { readonly selection?: Range; readonly selections?: readonly Range[]; readonly active?: boolean }): void
    /** The text of an open document. */
    text(path: string): string
    /** The selections of an open document, with the main one first. */
    selections(path: string): readonly Range[]
    /** Sets what `ctx.exec` returns for a program, with code 0 and no output by default. Undefined closes the field in which the user types the command. */
    setProgram(name: string, result: Partial<ExecResult> | undefined): void
    /** The programs that `ctx.exec` was asked to run, in order. */
    readonly executed: readonly string[]
    /** What `ui.setProblems` set last. */
    readonly problems: readonly Problem[]
    /** What `ctx.run` ran, in order. The fake editor only records it. */
    readonly ran: readonly QuackCommand[]
    /** Adds a file for `project.readFile`. */
    setFile(path: string, text: string): void
    /** Sets the response to a request, in place of an earlier one. A request without one fails the test. */
    respond(method: string, url: string, response: FakeResponse): void
    /** Answers the next `pick` with the label of an item, or the next `prompt` with a text. The answer to `signIn` is the account name, and to `send` it is "send". Undefined closes any of them. */
    answer(value: string | undefined): void
    /** Sends an event to the listeners. */
    emit(name: "change" | "save" | "activate", event: { readonly path: string }): Promise<void>
    /** Sets what `git.status` returns. */
    setGit(status: GitStatus): void
    /** Signs in without asking. */
    signIn(account: string, login: Login): void
    /** What `ctx.openExternal` opened. */
    readonly links: readonly string[]
    readonly checkouts: readonly { readonly remote: string; readonly ref: string; readonly branch: string }[]
    /** How often `ctx.reviewPush` was called. */
    readonly pushReviews: number
    readonly requests: readonly { readonly account: string; readonly url: string; readonly method: string; readonly headers: Readonly<Record<string, string>>; readonly body: string }[]
    readonly notices: readonly { readonly text: string; readonly level: "info" | "warning" }[]
    readonly opened: readonly { readonly path: string; readonly position?: Position }[]
    readonly pages: readonly { readonly title: string; readonly markdown: string }[]
    /** The views that were refreshed, in order. */
    readonly refreshed: readonly string[]
    readonly status: { readonly text: string; readonly command?: string } | null
    /** The last view opened with `ctx.showView`. */
    readonly view: string | undefined
  }
}
