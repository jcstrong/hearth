import { useEffect, useRef, useState, type ReactNode } from 'react'
import { resolveEmbed } from '../lib/embed'
import type { HomeApp, WidgetCrop, WidgetDecl, WidgetSize } from '../lib/types'
import { appMark, pageSecure } from '../lib/widget'
import { CropFrame, frameKey, reloadWidget, useFrame } from './CropFrame'
import { EmbedNotice, NoticeButtons, type NoticeKind } from './EmbedNotice'
import { forgetEmbedVerdict, useEmbedVerdict } from './embedCheck'
import { FrameStrip } from './FrameStrip'
import { nextRefreshDelayMs, refreshDelayMs } from './refresh'
import { useVisible } from './useVisible'
import './embed-card.css'

// A page region on the board: the crop of someone else's page that was framed
// for this size, as the picker's live view shows it (CropFrame), with the
// strip under it. The card does not answer the pointer itself — a click on
// the block opens the app — except for the buttons of a notice.
//
// What can keep the page out of the card, each said by a notice:
//  - an HTTP page inside an HTTPS one with no HTTPS address to go to (mixed
//    content, which the browser blocks);
//  - the server's look at the page saying it refuses to be framed;
//  - a page that does not arrive in time.
// The look is taken while the page already loads under a cover, so a card
// that is about to say the page refuses never shows the browser's own
// refusal page first.

/** How long a page is given to arrive; one that has not by then is taken for down. */
export const PAGE_LOAD_TIMEOUT = 15_000

export interface EmbedCardProps {
  app: HomeApp
  /** The page region the card shows. */
  decl: WidgetDecl
  /** The size the block is drawn at. */
  size: WidgetSize
  crop: WidgetCrop
  /** The block's key on the board: where the settings window opened from the card comes back to. */
  blockKey: string
  /** True while the board is edited: nothing in the card acts then. */
  editing: boolean
}

export function EmbedCard({ app, decl, size, crop, blockKey, editing }: EmbedCardProps) {
  const box = useRef<HTMLDivElement>(null)
  const { active } = useVisible(box)
  const [attempt, setAttempt] = useState(0)
  const url = decl.embed?.url ?? ''
  const target = resolveEmbed(app, url, window.location.hostname, pageSecure(), decl.embed?.remote_url, window.location.origin)
  const verdict = useEmbedVerdict(
    app.id,
    decl.name,
    target.kind === 'url' ? target.url : null,
    active,
    attempt,
  )

  // Asks for the page again: it is looked at afresh, and every frame of it loads anew.
  const retry = (): void => {
    forgetEmbedVerdict(app.id, decl.name)
    reloadWidget(app.id, decl.name)
    setAttempt((n) => n + 1)
  }

  const refusal: NoticeKind | null =
    target.kind === 'mixed' ? 'mixed' : target.kind === 'invalid' ? 'invalid' : verdict === 'blocked' ? 'blocked' : null
  // Set while the page is to be shown; `refusal` leaves only one kind of target then.
  const pageUrl = refusal === null && target.kind === 'url' ? target.url : ''

  return (
    <div className="ec" ref={box} data-embed={refusal ?? 'page'}>
      {refusal === null ? (
        <ShownPage
          key={`${pageUrl}:${attempt}`}
          app={app}
          decl={decl}
          size={size}
          crop={crop}
          src={pageUrl}
          active={active}
          // The cover stays until the look is back with anything but a refusal.
          pending={verdict === undefined}
          noticeActions={editing ? undefined : <NoticeButtons app={app} blockKey={blockKey} kind="unreachable" onRetry={retry} />}
        />
      ) : (
        <>
          <div className="ec-body">
            <EmbedNotice
              kind={refusal}
              actions={editing ? undefined : <NoticeButtons app={app} blockKey={blockKey} kind={refusal} />}
            />
          </div>
          <FrameStrip mark={appMark(app)} appName={app.name} situation="failed" active={active} />
        </>
      )}
    </div>
  )
}

/**
 * The page of a region in the card, above the strip, until it lets the card
 * down. Every load — the first one, a timed reload, or an external reload
 * (opening preview / 立即刷新) — is given its time; the one that follows a
 * timed reload gets the remaining interval plus the timeout. Once mounted,
 * scrolling off-screen keeps the frame alive without resetting load state.
 */
function ShownPage({
  app,
  decl,
  size,
  crop,
  src,
  active,
  pending,
  noticeActions,
}: {
  app: HomeApp
  decl: WidgetDecl
  size: WidgetSize
  crop: WidgetCrop
  src: string
  active: boolean
  /** The look at the page is still out. */
  pending: boolean
  /** The buttons of the notice shown when the page did not arrive. */
  noticeActions: ReactNode
}) {
  const frame = useFrame(frameKey(app.id, decl.name, size))
  const delay = refreshDelayMs(decl)
  const [failedAtReload, setFailedAtReload] = useState<number | null>(null)
  const failed = failedAtReload === frame.reloads
  const loadedAtRef = useRef<{ reloads: number; at: number } | null>(null)
  const timer = useRef(0)

  useEffect(() => {
    if (!active || failed) return
    const loadedAt = loadedAtRef.current?.reloads === frame.reloads ? loadedAtRef.current.at : undefined
    const ms =
      loadedAt !== undefined
        ? delay !== null
          ? (nextRefreshDelayMs(delay, loadedAt, Date.now()) ?? 0) + PAGE_LOAD_TIMEOUT
          : null
        : PAGE_LOAD_TIMEOUT
    if (ms === null) return
    const reloads = frame.reloads
    timer.current = window.setTimeout(() => setFailedAtReload(reloads), ms)
    return () => window.clearTimeout(timer.current)
  }, [active, failed, delay, frame.reloads])

  if (failed) {
    return (
      <>
        <div className="ec-body">
          <EmbedNotice kind="unreachable" actions={noticeActions} />
        </div>
        <FrameStrip mark={appMark(app)} appName={app.name} loadedAt={frame.loadedAt} situation="failed" active={active} />
      </>
    )
  }

  return (
    <>
      <CropFrame
        appId={app.id}
        name={decl.name}
        size={size}
        src={src}
        crop={crop}
        refresh={decl.refresh}
        appName={app.name}
        mark={appMark(app)}
        onLoaded={() => {
          const now = Date.now()
          const reloads = frame.reloads
          loadedAtRef.current = { reloads, at: now }
          window.clearTimeout(timer.current)
          // The next load is the timed one, a whole interval away: it gets the interval too.
          if (delay !== null && active) {
            timer.current = window.setTimeout(() => setFailedAtReload(reloads), delay + PAGE_LOAD_TIMEOUT)
          }
        }}
      />
      {pending && (
        <div className="ec-wait" aria-hidden="true">
          <i />
          <i />
          <i />
        </div>
      )}
    </>
  )
}
