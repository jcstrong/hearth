import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { embedCheckKind, type EmbedCheckKind } from '../lib/embed'

// The server's look at an embedded page (GET …/embed-check), kept for as long
// as it can be trusted. A browser cannot tell that a page was refused — the
// frame's load fires all the same — so the server reads the page's headers
// once for every frame of the page, and the answer is shared by them.

/**
 * What the look came to. Only `blocked` is a verdict: the page said it refuses
 * to be framed. `unreachable` is what the machine Hearth runs on saw, which is
 * not what this device may reach (and covers a jump to another address), and
 * `unknown` is no answer at all (a server without the route, a failed call):
 * the page is loaded either way, and a page that never arrives is caught by
 * the load timeout instead.
 */
export type EmbedVerdict = EmbedCheckKind | 'unknown'

/** How long a look stands; it is taken again the next time the page is needed after that. */
export const EMBED_CHECK_TTL = 10 * 60_000

interface Look {
  at: number
  promise: Promise<EmbedVerdict>
  /** Set once the look is back. */
  value?: EmbedVerdict
}

const looks = new Map<string, Look>()
const keyOf = (appId: string, name: string, url: string): string => `${appId}/${name}@${url}`

/** The look at this page, taken now unless a fresh one is kept. */
export function embedVerdict(appId: string, name: string, url: string): Promise<EmbedVerdict> {
  const key = keyOf(appId, name, url)
  const kept = looks.get(key)
  if (kept && Date.now() - kept.at < EMBED_CHECK_TTL) return kept.promise
  const look: Look = { at: Date.now(), promise: Promise.resolve('unknown') }
  look.promise = api.embedCheck(appId, name).then(
    (check) => {
      look.value = embedCheckKind(check)
      return look.value
    },
    () => 'unknown',
  )
  looks.set(key, look)
  return look.promise
}

/** What a fresh look at this page said, while the answer is already in; undefined else. */
export function cachedVerdict(appId: string, name: string, url: string): EmbedVerdict | undefined {
  const kept = looks.get(keyOf(appId, name, url))
  return kept && Date.now() - kept.at < EMBED_CHECK_TTL ? kept.value : undefined
}

/** Drops what was seen of a widget's page, so that it is looked at again. */
export function forgetEmbedVerdict(appId: string, name: string): void {
  const prefix = `${appId}/${name}@`
  for (const key of [...looks.keys()]) if (key.startsWith(prefix)) looks.delete(key)
}

/**
 * The server's look at a page, or undefined while it is out (and for no page
 * at all). While `active` the look is taken again when the one kept grows old,
 * so a page that refused is given another chance without a reload. `again`
 * changes when the page is asked for afresh (重试), after forgetEmbedVerdict
 * dropped what was seen of it: the look is taken again then too.
 */
export function useEmbedVerdict(appId: string, name: string, url: string | null, active: boolean, again = 0): EmbedVerdict | undefined {
  // Kept with the page it is about: when the page changes under the frame, the old answer is not shown for it.
  const [seen, setSeen] = useState<{ url: string | null; verdict?: EmbedVerdict }>(() => ({ url: null }))
  const verdict = seen.url === url ? seen.verdict : url === null ? undefined : cachedVerdict(appId, name, url)

  useEffect(() => {
    if (url === null) return
    let alive = true
    const look = (): void => {
      void embedVerdict(appId, name, url).then((next) => {
        if (alive) setSeen({ url, verdict: next })
      })
    }
    look()
    const id = active ? window.setInterval(look, EMBED_CHECK_TTL) : 0
    return () => {
      alive = false
      if (id !== 0) window.clearInterval(id)
    }
  }, [appId, name, url, active, again])

  return verdict
}
