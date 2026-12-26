/**
 * The API of Quack extensions, version 1.
 *
 * Quack never waits for an extension. An extension starts when the user runs
 * one of its commands, every call returns a promise, and events arrive after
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
  }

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

  export interface ActiveDocument {
    /** Relative to the project, with forward slashes. */
    readonly path: string
    readonly revision: string
    /** The main selection. */
    readonly selection: Range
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

  export interface FetchOptions extends CallOptions {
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
     * listed hosts.
     * @throws QuackError "PermissionDenied", "Network" or "TooLarge"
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
  }
}

/** Only in *.test.ts, run by `quack-ext test`. */
declare module "quack/test" {
  import type { Json, Position, Range } from "quack"

  /** Adds a test. Each one gets a new extension and an empty fake editor. */
  export function test(name: string, run: () => void | Promise<void>): void

  /** Runs a command like the user would, and fails if the command fails. */
  export function run(command: string): Promise<void>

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
    setDocument(path: string, text: string, options?: { readonly selection?: Range; readonly active?: boolean }): void
    /** The text of an open document. */
    text(path: string): string
    /** Adds a file for `project.readFile`. */
    setFile(path: string, text: string): void
    /** Sets the response to a request. A request without one fails the test. */
    respond(method: string, url: string, response: FakeResponse): void
    /** Answers the next `pick` with the label of an item, or the next `prompt` with a text. Undefined closes it. */
    answer(value: string | undefined): void
    /** Sends an event to the listeners. */
    emit(name: "change" | "save" | "activate", event: { readonly path: string }): Promise<void>
    readonly requests: readonly { readonly url: string; readonly method: string; readonly headers: Readonly<Record<string, string>>; readonly body: string }[]
    readonly notices: readonly { readonly text: string; readonly level: "info" | "warning" }[]
    readonly opened: readonly { readonly path: string; readonly position?: Position }[]
  }
}
