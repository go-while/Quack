// Globals of the extension host, besides the ECMAScript library. There is no
// DOM, no Node.js, no Intl and no fetch. Use `http` from "quack" for requests.

/** Tells work that it should stop. */
interface AbortSignal {
  readonly aborted: boolean
  /** The QuackError with the code "Cancelled", once aborted. */
  readonly reason: unknown
  /** Calls `f` once on abort, or right away if that has already happened. */
  onAbort(f: () => void): { dispose(): void }
  throwIfAborted(): void
}

/** Writes to log.txt of the extension in Quack's state folder. */
declare const console: {
  debug(...values: unknown[]): void
  log(...values: unknown[]): void
  info(...values: unknown[]): void
  warn(...values: unknown[]): void
  error(...values: unknown[]): void
}

declare function setTimeout<A extends unknown[]>(f: (...args: A) => void, ms?: number, ...args: A): number
declare function clearTimeout(id: number | undefined): void
