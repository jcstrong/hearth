import type { MouseEvent, ReactNode } from 'react'
import { t } from '../i18n'
import { noAddressMessage, openApp } from '../lib/open'
import type { HomeApp } from '../lib/types'
import { openSettings, showToast } from '../state/store'

// What a block says when the page it should show cannot be had: why, and
// what can be done about it. The buttons are the caller's; NoticeButtons is
// what a block on the board gives it. The notice lays itself out by how much
// room it is given (embed-card.css): an icon and a line on a small card, the
// reason as well on a larger one, and the buttons beside the text on a wide
// one.

export type NoticeKind = 'blocked' | 'unreachable' | 'mixed' | 'invalid' | 'no-address'

/** The words of each notice, as the samples propose. */
export const NOTICE_TEXT: Record<NoticeKind, { title: string; desc: string }> = {
  blocked: {
    get title() {
      return t('embed.notice.blockedTitle')
    },
    get desc() {
      return t('embed.notice.blockedDesc')
    },
  },
  unreachable: {
    get title() {
      return t('embed.notice.unreachableTitle')
    },
    get desc() {
      return t('embed.notice.unreachableDesc')
    },
  },
  mixed: {
    get title() {
      return t('embed.notice.mixedTitle')
    },
    get desc() {
      return t('embed.notice.mixedDesc')
    },
  },
  invalid: {
    get title() {
      return t('embed.notice.invalidTitle')
    },
    get desc() {
      return t('embed.notice.invalidDesc')
    },
  },
  'no-address': {
    get title() {
      return t('embed.notice.invalidTitle')
    },
    get desc() {
      return t('embed.notice.noAddressDesc', { msg: noAddressMessage() })
    },
  },
}

const ICON = {
  blocked: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <rect x="4" y="5" width="16" height="14" rx="2.5" />
      <path d="M9.5 9.5l5 5M14.5 9.5l-5 5" />
    </svg>
  ),
  unreachable: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <path d="M4 12a8 8 0 0 1 14.5-4.6" />
      <path d="M18.5 4v4.5H14" />
      <path d="M20 12a8 8 0 0 1-14.5 4.6" />
      <path d="M5.5 20v-4.5H10" />
    </svg>
  ),
  mixed: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <rect x="5" y="10.5" width="14" height="9.5" rx="2" />
      <path d="M8.5 10.5V8a3.5 3.5 0 0 1 6.8-1.2" />
      <path d="M12 14.5v2.5" />
    </svg>
  ),
  invalid: (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <path d="M10 7H8a5 5 0 0 0 0 10h2" />
      <path d="M14 7h2a5 5 0 0 1 0 10h-2" />
      <path d="M4 4l16 16" />
    </svg>
  ),
  'no-address': (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <path d="M10 7H8a5 5 0 0 0 0 10h2" />
      <path d="M14 7h2a5 5 0 0 1 0 10h-2" />
      <path d="M4 4l16 16" />
    </svg>
  ),
} satisfies Record<NoticeKind, ReactNode>

export interface EmbedNoticeProps {
  kind: NoticeKind
  /** The buttons; the first is the one that matters where there is only room for one. */
  actions?: ReactNode
}

export function EmbedNotice({ kind, actions }: EmbedNoticeProps) {
  const text = NOTICE_TEXT[kind]
  return (
    <div className="ec-notice" data-kind={kind}>
      <span className="ec-ic" aria-hidden="true">
        {ICON[kind]}
      </span>
      <span className="ec-tx">
        <b className="ec-t">{text.title}</b>
        <span className="ec-d">{text.desc}</span>
      </span>
      {actions != null && <span className="ec-ac">{actions}</span>}
    </div>
  )
}

/** What a button of a notice does. */
export type NoticeAct = 'retry' | 'open' | 'https'

export interface NoticeButton {
  act: NoticeAct
  label: string
  /** The one the eye goes to. */
  primary: boolean
}

/**
 * The buttons of a notice, the one that matters first — it is the one kept
 * where there is room for one: 重试 for a page that did not arrive, 打开应用
 * for one that refuses or is blocked. Mixed content has a second way out,
 * 填 HTTPS 地址, which opens the app's page (where its tailnet address is
 * made); a page that did not arrive keeps the way out after 重试.
 */
export function noticeActions(kind: NoticeKind, canRetry: boolean): NoticeButton[] {
  const wayOut: NoticeButton = { act: 'open', label: t('embed.notice.openApp'), primary: false }
  switch (kind) {
    case 'unreachable':
      return canRetry ? [{ act: 'retry', label: t('common.retry'), primary: true }, wayOut] : [wayOut]
    case 'mixed':
      return [{ ...wayOut, primary: true }, { act: 'https', label: t('embed.notice.fillHttps'), primary: false }]
    case 'blocked':
      return [{ ...wayOut, primary: true }]
    default:
      return [wayOut]
  }
}

/** The buttons of a notice on a block of the board, as noticeActions lists them. */
export function NoticeButtons({ app, blockKey, kind, onRetry }: { app: HomeApp; blockKey: string; kind: NoticeKind; onRetry?: () => void }) {
  const open = (): void => openApp(app, (m) => void showToast(m))
  const act: Record<NoticeAct, () => void> = {
    retry: () => onRetry?.(),
    open,
    https: () => openSettings({ page: 'app', appId: app.id }, { key: blockKey }),
  }
  // A press on a button is the button's own; the block around it opens the app.
  const own =
    (run: () => void) =>
    (e: MouseEvent<HTMLButtonElement>): void => {
      e.stopPropagation()
      run()
    }
  return (
    <>
      {noticeActions(kind, onRetry !== undefined).map((b) => (
        <button key={b.act} type="button" className={b.primary ? 'btn pri' : 'btn'} onClick={own(act[b.act])}>
          {b.label}
        </button>
      ))}
    </>
  )
}
