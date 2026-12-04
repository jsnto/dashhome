/**
 * Vitest setup: rebind the web Storage globals to jsdom's own instances.
 *
 * Node >= 22 defines `localStorage`/`sessionStorage` properties on globalThis
 * (usable only with --localstorage-file; otherwise undefined). vitest's jsdom
 * environment (getWindowKeys) skips any key that already exists on the Node
 * global, so jsdom's real in-memory storage is never bound and tests that use
 * localStorage read the Node stub (undefined) instead. The jsdom instance the
 * environment created is exposed as `globalThis.jsdom`; bind its window's
 * storage. A no-op on Node versions without the stub.
 */
const jsdom = (globalThis as { jsdom?: { window: unknown } }).jsdom
const jsdomWindow = jsdom?.window as Record<string, unknown> | undefined
if (jsdomWindow) {
  for (const name of ['localStorage', 'sessionStorage'] as const) {
    const storage = jsdomWindow[name]
    if (
      storage &&
      typeof (globalThis as Record<string, unknown>)[name] === 'undefined'
    ) {
      Object.defineProperty(globalThis, name, {
        get: () => storage,
        configurable: true,
      })
    }
  }
}
