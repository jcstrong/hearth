import { useEffect, useState, type ReactNode } from 'react'
import { api } from '../lib/api'
import { copyText } from '../lib/clipboard'
import { agoText, sizeText } from '../lib/crop'
import { embedCheckKind, embedCheckText } from '../lib/embed'
import { openApp } from '../lib/open'
import type { EmbedCheck, HomeApp, Integration, WidgetCheckResponse, WidgetDecl, WidgetLintFinding, WidgetSize } from '../lib/types'
import { toastError } from '../panels/revert'
import { showToast } from '../state/store'
import { frameKey, reloadWidget, useFrame } from '../widget/CropFrame'
import { configuredCount } from './appform'
import { ChevronIcon, CodeIcon, RefreshIcon } from './icons'
import { agentPreviewRequest } from './preview'
import { Footnote, SectionHead } from './parts'
import {
  agentWidgetRequest,
  isShippedPage,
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
  integrations: readonly Integration[]
  appPrompt?: string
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

export function WidgetsSection({ app, integrations, appPrompt, unpickable, canPreview, onPick, onPreview, onAskRemove, apply }: Props) {
  const rows = widgetRows(app)
  const previews = previewRows(app)
  const [open, setOpen] = useState<string | null>(null)
  return (
    <section>
      <SectionHead title="组件" meta={`${configuredCount(app)} / ${rows.length} 个尺寸已配置`} />
      <div className="st-card">
        {rows.map((row) => {
          const opened = open === row.size
          return (
            <div key={row.size} className={row.decl === null ? 'st-widget empty' : 'st-widget'}>
              <button type="button" className="st-widget-head" aria-expanded={opened} onClick={() => setOpen(opened ? null : row.size)}>
                <span className={row.decl === null ? 'st-sz-badge empty' : 'st-sz-badge'}>{row.size.toUpperCase()}</span>
                <span className="st-sz-info">
                  <span className="st-sz-title">
                    <b>{row.decl?.name ?? '未配置'}</b>
                    <span className="st-grid-size">{row.grid}</span>
                  </span>
                  <span>{rowMeta(row)}</span>
                </span>
                <span className="st-widget-side">
                  {row.kind === null ? <span className="st-pill">添加</span> : <span className="st-pill st-src">{SOURCE_ICON[row.kind]}{row.source}</span>}
                  <span className="st-chev">
                    <ChevronIcon />
                  </span>
                </span>
              </button>
              {opened &&
                (row.decl === null ? (
                  <EmptyDetail size={row.size} appId={app.id} integrations={integrations} appPrompt={appPrompt} reason={unpickable(row.size)} onPick={onPick} />
                ) : (
                  <WidgetDetail
                    app={app}
                    integrations={integrations}
                    appPrompt={appPrompt}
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
                <span className="st-sz-badge">预览</span>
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
                  integrations={integrations}
                  appPrompt={appPrompt}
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
      <Footnote>组件与 App 类型解耦；每个尺寸独立配置。主屏可放同一 App 多份，尺寸仍在右键「显示为」切换。</Footnote>
    </section>
  )
}

const SOURCE_ICON: Record<NonNullable<SizeRow['kind']>, ReactNode> = {
  embed: <CropIcon />,
  template: <TemplateIcon />,
  page: <CodeIcon />,
}

/** Copies and says so; a copy that did not work says that too. */
function copy(text: string, done: string): void {
  void copyText(text).then((ok) => showToast(ok ? done : '复制失败，请手动复制'))
}

/** The buttons at the end of a widget's detail. */
const actions = (children: ReactNode) => <div className="st-widget-acts">{children}</div>

/** A size nothing serves: the two ways to give it a widget. */
function EmptyDetail({
  size,
  appId,
  integrations,
  appPrompt,
  reason,
  onPick,
}: {
  size: WidgetSize
  appId: string
  integrations: readonly Integration[]
  appPrompt?: string
  reason: string | null
  onPick: (size: WidgetSize) => void
}) {
  return (
    <div className="st-widget-detail">
      <div className="st-source-choice">
        <button type="button" className="st-source-option" disabled={reason !== null} onClick={() => onPick(size)}>
          <b>框选已有页面区域</b>
          <span>{reason ?? '打开预览并框选；适合低频或按天刷新的信息'}</span>
        </button>
        <button type="button" className="st-source-option" onClick={() => copy(agentWidgetRequest(appId, size, integrations, appPrompt), '已复制组件需求')}>
          <b>让 agent 制作组件</b>
          <span>复制需求；由 agent 决定结构化模板或自由组件页</span>
        </button>
      </div>
      <p className="st-note ap-note">添加后只登记组件，不改变主屏已有位置；在卡片右键「显示为」切换尺寸。</p>
    </div>
  )
}

/** What a size's widget is and what can be done with it. */
function WidgetDetail({
  app,
  integrations,
  appPrompt,
  row,
  canPreview,
  onPick,
  onPreview,
  onAskRemove,
  apply,
}: {
  app: HomeApp
  integrations: readonly Integration[]
  appPrompt?: string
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
    showToast(`已让 ${sizeList(decl.sizes)} 组件重新加载`)
  }
  const remove = (): void => onAskRemove(decl)
  // A declaration over several sizes: every row of it says so, so a change is not a surprise on the others.
  const shared =
    decl.sizes.length > 1 ? (
      <div className="st-detail-line ap-shared">这个组件同时用于 {sizeList(decl.sizes)}；改刷新或移除会一起生效</div>
    ) : null
  const copyRequest = (): void => copy(agentWidgetRequest(app.id, row.size, integrations, appPrompt), '已复制组件需求')

  if (row.kind === 'embed') {
    return (
      <div className="st-widget-detail">
        <div className="st-detail-line">
          <span className="st-lb">来源</span>
          <span className="st-val">
            {row.crop ? `已有页面区域裁剪 · 选区 ${sizeText(row.crop.w, row.crop.h)}` : '已有页面区域 · 还没有框选'}
          </span>
        </div>
        <div className="st-detail-line">
          <span className="st-lb">页面</span>
          <code className="st-code">{decl.embed?.url || '未设置'}</code>
        </div>
        <RefreshLine appId={app.id} decl={decl} label={`${row.size.toUpperCase()} 的刷新档位`} apply={apply}>
          <span>上次更新：{agoText(frame.loadedAt, now)}</span>
        </RefreshLine>
        <div className="st-detail-line">
          <span className="st-lb">适用</span>
          <span>低频或按天刷新的信息；主屏右下角显示更新时间</span>
        </div>
        <EmbedCheckLine appId={app.id} name={decl.name} app={app} />
        {shared}
        {actions(
          <>
            <button type="button" className="btn sm pri" onClick={() => onPick(row.size)}>
              <CropIcon />
              重新框选
            </button>
            <button type="button" className="btn sm" onClick={refresh}>
              <RefreshIcon />
              立即刷新
            </button>
            <button type="button" className="btn sm danger" onClick={remove}>
              移除组件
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
          <span className="st-lb">模板</span>
          <span className="st-val">
            {templateText(decl.template?.kind)} · 由 agent 按需求配置
          </span>
          <StatusPill badge={templateMeasuredBadge(check, row.size)} />
        </div>
        <div className="st-detail-line">
          <span className="st-lb">数据</span>
          {decl.template?.data_url ? <code className="st-code">{decl.template.data_url}</code> : <span>未设置数据地址</span>}
        </div>
        <RefreshLine appId={app.id} decl={decl} label={`${row.size.toUpperCase()} 的刷新档位`} apply={apply} />
        {shared}
        {actions(
          <>
            <button type="button" className="btn sm" onClick={copyRequest}>
              复制给 agent 的修改要求
            </button>
            <button type="button" className="btn sm" onClick={refresh}>
              <RefreshIcon />
              立即刷新
            </button>
            <button type="button" className="btn sm danger" onClick={remove}>
              移除组件
            </button>
          </>,
        )}
      </div>
    )
  }

  const shipped = isShippedPage(decl)
  const findings = check?.lint?.findings ?? []
  return (
    <div className="st-widget-detail">
      <div className="st-detail-line">
        <span className="st-lb">组件页</span>
        <code className="st-code">{`/w/${app.id}/${decl.name}`}</code>
        {shipped ? (
          <span>官方应用自带的组件，随 Hearth 提供，不能移除或替换</span>
        ) : (
          <StatusPill badge={pageAddressBadge(check, row.size)} />
        )}
      </div>
      <RefreshLine appId={app.id} decl={decl} label={`${row.size.toUpperCase()} 的刷新档位`} apply={apply}>
        <StatusPill badge={pageCheckBadge(check, row.size)} />
      </RefreshLine>
      {findings.length > 0 && <LintFindingsList findings={findings} />}
      {shared}
      {actions(
        <>
          {shipped ? null : (
            <button type="button" className="btn sm" onClick={copyRequest}>
              复制给 agent 的修改要求
            </button>
          )}
          <button type="button" className="btn sm" disabled={!canPreview} title={canPreview ? undefined : '当前布局的主屏上没有这个应用的块'} onClick={onPreview}>
            查看组件
          </button>
          {shipped ? null : (
            <button type="button" className="btn sm danger" onClick={remove}>
              移除组件
            </button>
          )}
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
  integrations,
  appPrompt,
  canPreview,
  onPreview,
  onAskRemove,
  apply,
}: {
  app: HomeApp
  row: PreviewRow
  integrations: readonly Integration[]
  appPrompt?: string
  canPreview: boolean
  onPreview: () => void
  onAskRemove: (decl: WidgetDecl) => void
  apply: (app: HomeApp) => void
}) {
  const decl = row.decl
  const check = useWidgetCheck(app.id, decl)
  const findings = check?.lint?.findings ?? []
  const copyRequest = (): void => copy(agentPreviewRequest(app, integrations, appPrompt), '已复制给 agent 的提示词')
  const whyNot = !row.used ? '预览地址没有指向这个页面，空格预览不会显示它' : canPreview ? null : '当前布局的主屏上没有这个应用的块'
  return (
    <div className="st-widget-detail">
      <div className="st-detail-line">
        <span className="st-lb">组件页</span>
        <code className="st-code">{row.path}</code>
        <StatusPill badge={previewPageBadge(check)} />
      </div>
      <RefreshLine appId={app.id} decl={decl} label="预览页的刷新档位" apply={apply} />
      {findings.length > 0 && <LintFindingsList findings={findings} />}
      {whyNot !== null && <div className="st-detail-line ap-shared">{whyNot}</div>}
      {actions(
        <>
          <button type="button" className="btn sm" onClick={copyRequest}>
            复制给 agent 的修改要求
          </button>
          <button type="button" className="btn sm" disabled={whyNot !== null} title={whyNot ?? undefined} onClick={onPreview}>
            查看组件
          </button>
          <button type="button" className="btn sm danger" onClick={() => onAskRemove(decl)}>
            移除组件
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
        showToast('已保存')
      })
      .catch(toastError)
      .finally(() => setBusy(false))
  }
  if (isShippedPage(decl)) return null
  return (
    <div className="st-detail-line">
      <span className="st-lb">刷新</span>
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
function EmbedCheckLine({ appId, name, app }: { appId: string; name: string; app: HomeApp }) {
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
  }, [appId, name])
  if (check === null) return null
  const kind = embedCheckKind(check)
  return (
    <div className="st-detail-line">
      <span className="st-lb">检查</span>
      <span className={kind === 'blocked' ? 'ap-refused' : undefined}>{embedCheckText(check)}</span>
      {kind === 'blocked' && (
        <button type="button" className="btn sm" onClick={() => openApp(app, (m) => void showToast(m))}>
          打开应用
        </button>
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
