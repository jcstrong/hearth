import { useEffect, useState, type ReactNode } from 'react'
import { t, useLocale } from '../i18n'
import { api } from '../lib/api'
import { copyAsyncText } from '../lib/clipboard'
import { agoText, sizeText } from '../lib/crop'
import { embedCheckKind, embedCheckText } from '../lib/embed'
import { openApp } from '../lib/open'
import type { EmbedCheck, HomeApp, WidgetCheckResponse, WidgetDecl, WidgetLintFinding, WidgetSize } from '../lib/types'
import { toastError } from '../panels/revert'
import { showToast } from '../state/store'
import { frameKey, reloadWidget, useFrame } from '../widget/CropFrame'
import { configuredCount } from './appform'
import { ChevronIcon, CodeIcon, RefreshIcon } from './icons'
import { Footnote, SectionHead } from './parts'
import {
  pageAddressBadge,
  pageCheckBadge,
  previewPageBadge,
  previewRowMeta,
  previewRows,
  refreshOptions,
  rowMeta,
  sizeList,
  sourceText,
  templateMeasuredBadge,
  templateText,
  widgetRows,
  withRefresh,
  type BadgeTone,
  type CheckBadge,
  type PreviewRow,
  type SizeRow,
} from './widgetrows'
import { CropIcon, TemplateIcon } from './widgeticons'

// 设置 › 应用 › 组件: one row per size, each opening into what serves it —
// a region of a page, a template, or a page of the app's own — and what can
// be done with it there. A declaration that covers several sizes has a row
// for each and is never split here: the rows say which sizes a change touches.
// After them come the pages an agent hosted for the preview alone: they serve
// no size, so they have no row among the sizes.

interface Props {
  app: HomeApp
  /** Why the region of a size cannot be framed now; null when it can. */
  unpickable: (size: WidgetSize) => string | null
  /** Whether 查看组件 can open the preview now. */
  canPreview: boolean
  onPick: (size: WidgetSize) => void
  onPreview: () => void
  onAskRemove: (decl: WidgetDecl) => void
  /** Shows the app as a write left it. */
  apply: (app: HomeApp) => void
}

/** The key of the row of the page hosted for the preview alone called `name`; a size's row is keyed by the size. */
const previewKey = (name: string): string => `preview:${name}`

export function WidgetsSection({ app, unpickable, canPreview, onPick, onPreview, onAskRemove, apply }: Props) {
  const rows = widgetRows(app)
  useLocale()
  const previews = previewRows(app)
  const [open, setOpen] = useState<string | null>(null)
  return (
    <section>
      <SectionHead title={t('widgetsSec.title')} meta={t('widgetsSec.meta', { configured: configuredCount(app), total: rows.length })} />
      <div className="st-card">
        {rows.map((row) => {
          const opened = open === row.size
          return (
            <div key={row.size} className={row.decl === null ? 'st-widget empty' : 'st-widget'}>
              <button type="button" className="st-widget-head" aria-expanded={opened} onClick={() => setOpen(opened ? null : row.size)}>
                <span className={row.decl === null ? 'st-sz-badge empty' : 'st-sz-badge'}>{row.size.toUpperCase()}</span>
                <span className="st-sz-info">
                  <span className="st-sz-title">
                    <b>{row.decl?.name ?? t('addr.unset')}</b>
                    <span className="st-grid-size">{row.grid}</span>
                  </span>
                  <span>{rowMeta(row)}</span>
                </span>
                <span className="st-widget-side">
                  {row.kind === null ? <span className="st-pill">{t('widgetsSec.add')}</span> : <span className="st-pill st-src">{SOURCE_ICON[row.kind]}{row.source}</span>}
                  <span className="st-chev">
                    <ChevronIcon />
                  </span>
                </span>
              </button>
              {opened &&
                (row.decl === null ? (
                  <EmptyDetail size={row.size} appId={app.id} reason={unpickable(row.size)} onPick={onPick} />
                ) : (
                  <WidgetDetail
                    app={app}
                    row={row}
                    canPreview={canPreview}
                    onPick={onPick}
                    onPreview={onPreview}
                    onAskRemove={onAskRemove}
                    apply={apply}
                  />
                ))}
            </div>
          )
        })}
        {previews.map((row) => {
          const key = previewKey(row.decl.name)
          const opened = open === key
          return (
            <div key={key} className="st-widget" data-preview-page={row.decl.name}>
              <button type="button" className="st-widget-head" aria-expanded={opened} onClick={() => setOpen(opened ? null : key)}>
                <span className="st-sz-badge">{t('previewSec.title')}</span>
                <span className="st-sz-info">
                  <span className="st-sz-title">
                    <b>{row.decl.name}</b>
                  </span>
                  <span>{previewRowMeta(row)}</span>
                </span>
                <span className="st-widget-side">
                  <span className="st-pill st-src">
                    {SOURCE_ICON.page}
                    {sourceText('page')}
                  </span>
                  <span className="st-chev">
                    <ChevronIcon />
                  </span>
                </span>
              </button>
              {opened && (
                <PreviewPageDetail
                  app={app}
                  row={row}
                  canPreview={canPreview}
                  onPreview={onPreview}
                  onAskRemove={onAskRemove}
                  apply={apply}
                />
              )}
            </div>
          )
        })}
      </div>
      <Footnote>{t('widgetsSec.footnote')}</Footnote>
    </section>
  )
}

const SOURCE_ICON: Record<NonNullable<SizeRow['kind']>, ReactNode> = {
  embed: <CropIcon />,
  template: <TemplateIcon />,
  page: <CodeIcon />,
}

/**
 * Copies the server's prompt for one task and says so; what failed to fetch
 * is toasted as an error.
 */
function copyAgentPrompt(appId: string, task: 'widget' | 'preview' | 'adapt', size: string | undefined, done: string): void {
  void copyAsyncText(() => api.agentPrompt(appId, task, size))
    .then(({ ok, text }) => {
      if (ok) showToast(done)
      else showToast(t('common.copyFailedRetry'), { copyable: true, copyText: text })
    })
    .catch(toastError)
}

/** The buttons at the end of a widget's detail. */
const actions = (children: ReactNode) => <div className="st-widget-acts">{children}</div>

/** A size nothing serves: the two ways to give it a widget. */
function EmptyDetail({
  size,
  appId,
  reason,
  onPick,
}: {
  size: WidgetSize
  appId: string
  reason: string | null
  onPick: (size: WidgetSize) => void
}) {
  return (
    <div className="st-widget-detail">
      <div className="st-source-choice">
        <button type="button" className="st-source-option" disabled={reason !== null} onClick={() => onPick(size)}>
          <b>{t('widgetsSec.pickRegionTitle')}</b>
          <span>{reason ?? t('widgetsSec.pickRegionDesc')}</span>
        </button>
        <button type="button" className="st-source-option" onClick={() => copyAgentPrompt(appId, 'widget', size, t('widgetsSec.promptCopied'))}>
          <b>{t('widgetsSec.askAgentTitle')}</b>
          <span>{t('widgetsSec.askAgentDesc')}</span>
        </button>
      </div>
      <p className="st-note ap-note">{t('widgetsSec.addNote')}</p>
    </div>
  )
}

/** What a size's widget is and what can be done with it. */
function WidgetDetail({
  app,
  row,
  canPreview,
  onPick,
  onPreview,
  onAskRemove,
  apply,
}: {
  app: HomeApp
  row: SizeRow
  canPreview: boolean
  onPick: (size: WidgetSize) => void
  onPreview: () => void
  onAskRemove: (decl: WidgetDecl) => void
  apply: (app: HomeApp) => void
}) {
  const decl = row.decl as WidgetDecl
  const frame = useFrame(frameKey(app.id, decl.name, row.size))
  const check = useWidgetCheck(row.kind === 'template' || row.kind === 'page' ? app.id : null, decl)
  const now = Date.now()
  const refresh = (): void => {
    reloadWidget(app.id, decl.name)
    showToast(t('widgetsSec.reloaded', { sizes: sizeList(decl.sizes) }))
  }
  const remove = (): void => onAskRemove(decl)
  // A declaration over several sizes: every row of it says so, so a change is not a surprise on the others.
  const shared =
    decl.sizes.length > 1 ? (
      <div className="st-detail-line ap-shared">{t('widgetsSec.sharedNote', { sizes: sizeList(decl.sizes) })}</div>
    ) : null
  const copyRequest = (): void => copyAgentPrompt(app.id, 'widget', row.size, t('widgetsSec.promptCopied'))

  if (row.kind === 'embed') {
    return (
      <div className="st-widget-detail">
        <div className="st-detail-line">
          <span className="st-lb">{t('widgetsSec.source')}</span>
          <span className="st-val">
            {row.crop ? t('widgetsSec.embedCropped', { size: sizeText(row.crop.w, row.crop.h) }) : t('widgetsSec.embedUncropped')}
          </span>
        </div>
        <div className="st-detail-line">
          <span className="st-lb">{t('widgetsSec.page')}</span>
          <code className="st-code">{decl.embed?.url || t('addr.unset')}</code>
        </div>
        <RefreshLine appId={app.id} decl={decl} label={t('widgetsSec.refreshAria', { size: row.size.toUpperCase() })} apply={apply}>
          <span>{t('widgetsSec.lastUpdated', { ago: agoText(frame.loadedAt, now) })}</span>
        </RefreshLine>
        <div className="st-detail-line">
          <span className="st-lb">{t('widgetsSec.fitFor')}</span>
          <span>{t('widgetsSec.fitForDesc')}</span>
        </div>
        <EmbedCheckLine appId={app.id} name={decl.name} url={decl.embed?.url ?? ''} remoteUrl={decl.embed?.remote_url ?? ''} app={app} />
        {shared}
        {actions(
          <>
            <button type="button" className="btn sm pri" onClick={() => onPick(row.size)}>
              <CropIcon />
              {t('widgetsSec.repick')}
            </button>
            <button type="button" className="btn sm" onClick={refresh}>
              <RefreshIcon />
              {t('widgetsSec.refreshNow')}
            </button>
            <button type="button" className="btn sm danger" onClick={remove}>
              {t('appPage.confirm.removeWidget')}
            </button>
          </>,
        )}
      </div>
    )
  }

  if (row.kind === 'template') {
    return (
      <div className="st-widget-detail">
        <div className="st-detail-line">
          <span className="st-lb">{t('widgetsSec.template')}</span>
          <span className="st-val">
            {t('widgetsSec.templateByAgent', { kind: templateText(decl.template?.kind) })}
          </span>
          <StatusPill badge={templateMeasuredBadge(check, row.size)} />
        </div>
        <div className="st-detail-line">
          <span className="st-lb">{t('widgetsSec.data')}</span>
          {decl.template?.data_url ? <code className="st-code">{decl.template.data_url}</code> : <span>{t('widgetsSec.noDataUrl')}</span>}
        </div>
        <RefreshLine appId={app.id} decl={decl} label={t('widgetsSec.refreshAria', { size: row.size.toUpperCase() })} apply={apply} />
        {shared}
        {actions(
          <>
            <button type="button" className="btn sm" onClick={copyRequest}>
              {t('widgetsSec.copyEditReq')}
            </button>
            <button type="button" className="btn sm" onClick={refresh}>
              <RefreshIcon />
              {t('widgetsSec.refreshNow')}
            </button>
            <button type="button" className="btn sm danger" onClick={remove}>
              {t('appPage.confirm.removeWidget')}
            </button>
          </>,
        )}
      </div>
    )
  }

  const findings = check?.lint?.findings ?? []
  return (
    <div className="st-widget-detail">
      <div className="st-detail-line">
        <span className="st-lb">{t('widgetsSec.widgetPage')}</span>
        <code className="st-code">{`/w/${app.id}/${decl.name}`}</code>
        <StatusPill badge={pageAddressBadge(check, row.size)} />
      </div>
      <RefreshLine appId={app.id} decl={decl} label={t('widgetsSec.refreshAria', { size: row.size.toUpperCase() })} apply={apply}>
        <StatusPill badge={pageCheckBadge(check, row.size)} />
      </RefreshLine>
      {findings.length > 0 && <LintFindingsList findings={findings} />}
      {shared}
      {actions(
        <>
          <button type="button" className="btn sm" onClick={copyRequest}>
            {t('widgetsSec.copyEditReq')}
          </button>
          <button type="button" className="btn sm" disabled={!canPreview} title={canPreview ? undefined : t('previewSec.notOnBoard')} onClick={onPreview}>
            {t('widgetsSec.viewWidget')}
          </button>
          <button type="button" className="btn sm danger" onClick={remove}>
            {t('appPage.confirm.removeWidget')}
          </button>
        </>,
      )}
    </div>
  )
}

/**
 * A page an agent hosted for the preview alone: where it is served, what the
 * lint found, and what can be done with it. It has no size, so it has no
 * measurement; it is seen through the app's preview, which loads the app's
 * preview address.
 */
function PreviewPageDetail({
  app,
  row,
  canPreview,
  onPreview,
  onAskRemove,
  apply,
}: {
  app: HomeApp
  row: PreviewRow
  canPreview: boolean
  onPreview: () => void
  onAskRemove: (decl: WidgetDecl) => void
  apply: (app: HomeApp) => void
}) {
  const decl = row.decl
  const check = useWidgetCheck(app.id, decl)
  const findings = check?.lint?.findings ?? []
  const copyRequest = (): void => copyAgentPrompt(app.id, 'preview', undefined, t('home.empty.promptCopied'))
  const whyNot = !row.used ? t('widgetsSec.previewUnused') : canPreview ? null : t('previewSec.notOnBoard')
  return (
    <div className="st-widget-detail">
      <div className="st-detail-line">
        <span className="st-lb">{t('widgetsSec.widgetPage')}</span>
        <code className="st-code">{row.path}</code>
        <StatusPill badge={previewPageBadge(check)} />
      </div>
      <RefreshLine appId={app.id} decl={decl} label={t('widgetsSec.previewRefreshAria')} apply={apply} />
      {findings.length > 0 && <LintFindingsList findings={findings} />}
      {whyNot !== null && <div className="st-detail-line ap-shared">{whyNot}</div>}
      {actions(
        <>
          <button type="button" className="btn sm" onClick={copyRequest}>
            {t('widgetsSec.copyEditReq')}
          </button>
          <button type="button" className="btn sm" disabled={whyNot !== null} title={whyNot ?? undefined} onClick={onPreview}>
            {t('widgetsSec.viewWidget')}
          </button>
          <button type="button" className="btn sm danger" onClick={() => onAskRemove(decl)}>
            {t('appPage.confirm.removeWidget')}
          </button>
        </>,
      )}
    </div>
  )
}

/** The refresh levels of a declaration; a change is saved at once. Whatever follows on the line is its business. */
function RefreshLine({
  appId,
  decl,
  label,
  apply,
  children,
}: {
  appId: string
  decl: WidgetDecl
  /** What the select is called to screen readers: the size's, or the preview page's. */
  label: string
  apply: (app: HomeApp) => void
  children?: ReactNode
}) {
  // A page that ships with Hearth has no refresh of its own to set.
  const [busy, setBusy] = useState(false)
  const change = (refresh: number): void => {
    setBusy(true)
    api
      .putWidget(appId, decl.name, withRefresh(decl, refresh))
      .then((res) => {
        apply(res.result)
        showToast(t('common.saved'))
      })
      .catch(toastError)
      .finally(() => setBusy(false))
  }
  return (
    <div className="st-detail-line">
      <span className="st-lb">{t('widgetsSec.refreshLabel')}</span>
      <select
        className="st-inp st-sel"
        aria-label={label}
        value={decl.refresh}
        disabled={busy}
        onChange={(e) => change(Number(e.target.value))}
      >
        {refreshOptions(decl.refresh).map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
      {children}
    </div>
  )
}

/**
 * What the server saw when it looked at the page. A page it saw refuse is
 * said so, and the app can still be opened from here; one it could not reach
 * is a hint, not a verdict. A server without the look, or a look that failed,
 * says nothing.
 */
function EmbedCheckLine({ appId, name, url, remoteUrl, app }: { appId: string; name: string; url: string; remoteUrl: string; app: HomeApp }) {
  const [check, setCheck] = useState<EmbedCheck | null>(null)
  useEffect(() => {
    let live = true
    api
      .embedCheck(appId, name)
      .then((c) => {
        if (live) setCheck(c)
      })
      .catch(() => {})
    return () => {
      live = false
    }
  }, [appId, name, url, remoteUrl])
  if (check === null) return null
  const kind = embedCheckKind(check)
  return (
    <div className="st-detail-line">
      <span className="st-lb">{t('widgetsSec.checkLabel')}</span>
      <span className={kind === 'blocked' ? 'ap-refused' : undefined}>{embedCheckText(check)}</span>
      {kind === 'blocked' && (
        <>
          <button
            type="button"
            className="btn sm pri"
            onClick={() => copyAgentPrompt(appId, 'preview', undefined, t('home.empty.promptCopied'))}
          >
            {t('widgetsSec.askSameOriginPreview')}
          </button>
          <button type="button" className="btn sm" onClick={() => openApp(app, (m) => void showToast(m))}>
            {t('embed.notice.openApp')}
          </button>
        </>
      )}
    </div>
  )
}

const PILL_CLASS: Record<BadgeTone, string> = {
  ok: 'st-pill ok',
  warn: 'st-pill st warn',
  bad: 'st-pill st bad',
  neutral: 'st-pill st',
  wait: 'st-pill ap-wait',
}

function StatusPill({ badge }: { badge: CheckBadge }) {
  return (
    <span className={PILL_CLASS[badge.tone]} title={badge.hint}>
      {badge.label}
    </span>
  )
}

function LintFindingsList({ findings }: { findings: readonly WidgetLintFinding[] }) {
  return (
    <ul className="ap-findings">
      {findings.map((f, i) => (
        <li key={`${f.file}:${f.line}:${f.code}:${i}`}>
          <div className="ap-finding-head">
            <code className="st-code">{`${f.file}:${f.line}`}</code>
            <span>{f.message}</span>
          </div>
          {f.fix_hint && <div className="ap-finding-hint">{f.fix_hint}</div>}
        </li>
      ))}
    </ul>
  )
}

function useWidgetCheck(appId: string | null, decl: WidgetDecl): WidgetCheckResponse | null {
  const key = appId ? `${appId}\0${decl.name}\0${decl.page?.version ?? 0}\0${decl.sizes.join(',')}\0${decl.template?.kind ?? ''}` : ''
  const [state, setState] = useState<{ key: string; data: WidgetCheckResponse } | null>(null)
  const name = decl.name
  useEffect(() => {
    if (!appId) return
    let live = true
    api
      .getWidgetCheck(appId, name)
      .then((data) => {
        if (live) setState({ key, data })
      })
      .catch(() => {})
    return () => {
      live = false
    }
  }, [appId, name, key])
  return state?.key === key ? state.data : null
}
