import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { t, useLocale } from '../i18n'
import { AppIcon } from '../icon/AppIcon'
import { MenuShell, type MenuClose } from '../home/ContextMenu'
import { refocus } from '../home/keyboard'
import { CloseIcon } from '../home/icons'
import { api } from '../lib/api'
import { copyAsyncText, copyText } from '../lib/clipboard'
import { appSource, sourceLine } from '../lib/source'
import type { Candidate, DeletedApp, HomeApp } from '../lib/types'
import { shortUrl } from '../panels/format'
import { toastError } from '../panels/revert'
import {
  closeLibraryMenu,
  getState,
  loadLayout,
  openLibraryMenu,
  openSettings,
  refreshApps,
  refreshCandidates,
  refreshDeleted,
  setState,
  setUI,
  showToast,
  useStore,
} from '../state/store'
import {
  appsOnBoard,
  buildSections,
  candidateAddress,
  candidateTag,
  freshAdoptions,
  libraryAppAddress,
  markAdopted,
  newFoundCount,
  readCollapsedSections,
  toggleCollapsedSection,
  writeCollapsedSections,
  type FoundEntry,
  type LibrarySectionId,
  type UnadoptedEntry,
} from './add'
import { addFromLibrary, purgeAppFromSession } from './session'
import './edit.css'
import './add.css'

// 「添加应用」, the panel of edit mode, on the design of the settings sample:
// the two discovery groups first, then 我的应用, 官方, the two spacer sizes
// and, when something is unadopted or deleted, 发现 · 未采纳. Every entry of
// the first three says where it came from, in the same words: a tag (端口,
// Docker, 手动添加, Agent 添加, 发布) and, for what was found on this machine,
// the container or the process and port. Under 发现 an entry is a candidate
// nobody has adopted, or an app taken off the board that is back where it was
// found; under 我的应用 what was adopted just now comes first. A click adds the
// entry after the selected block, or at the end; the added block becomes the
// selected one, so several adds line up in order. A right click opens the
// entry's menu: 发现 · 端口 / Docker / 我的应用 / 官方 share「添加到主屏」
// 「应用设置…」「复制地址」and (except 官方)「删除」; 发现 · 未采纳 has
// 「采纳」and「复制地址」. The panel either stands beside the home screen, which
// then leaves room for it, or takes the whole screen (App.tsx decides and the
// stylesheet places it); nothing of the board is ever covered by it.

/** A candidate becomes an app first (a link app is created), then is placed like one. */
function useAdopt(): { adopting: string | null; adopt: (c: Candidate) => Promise<void> } {
  const [adopting, setAdopting] = useState<string | null>(null)
  const adopt = async (c: Candidate): Promise<void> => {
    setAdopting(c.id)
    try {
      const app = await api.adoptCandidate(c.id)
      // While the app list reloads the panel rebuilds its sections: the new app must already count as just adopted.
      markAdopted(app.id)
      await refreshApps()
      addFromLibrary({ kind: 'app', appId: app.id })
      void refreshCandidates()
    } catch (e) {
      toastError(e)
    } finally {
      setAdopting(null)
    }
  }
  return { adopting, adopt }
}

/** Adopts a discovery candidate, places it on the board, and copies the widget prompt. */
async function adoptAndCopyForAgent(c: Candidate): Promise<void> {
  try {
    const { ok, text } = await copyAsyncText(async () => {
      const app = await api.adoptCandidate(c.id)
      markAdopted(app.id)
      await refreshApps()
      addFromLibrary({ kind: 'app', appId: app.id })
      void refreshCandidates()
      return api.agentPrompt(app.id, 'widget')
    })
    if (ok) showToast(t('edit.lib.adoptedCopied'))
    else showToast(t('edit.lib.adoptedCopyFailed'), { copyable: true, copyText: text })
  } catch (e) {
    toastError(e)
  }
}

/** Brings a deleted app back from「发现 · 未采纳」and places it on the board. */
async function restoreDeleted(app: DeletedApp): Promise<void> {
  await api.restoreApp(app.id)
  markAdopted(app.id)
  await refreshApps()
  addFromLibrary({ kind: 'app', appId: app.id })
  void refreshDeleted()
  void refreshCandidates()
  showToast(t('edit.lib.adopted', { name: app.name }))
}

/** A candidate is not an app yet: deleting it moves it under「发现 · 未采纳」, nothing of it is lost. */
async function removeCandidate(c: Candidate): Promise<void> {
  closeLibraryMenu()
  try {
    await api.deleteCandidate(c.id)
    await Promise.all([refreshCandidates(), refreshDeleted()])
    showToast(t('edit.lib.deletedCand', { name: c.name }))
  } catch (e) {
    toastError(e)
  }
}

/**
 * Opens「应用设置」for an unadopted candidate: adopts it without placing it on
 * the board, so edits persist across rescans while it stays under「发现」.
 */
async function openCandidateSettings(c: Candidate): Promise<void> {
  closeLibraryMenu()
  try {
    const app = await api.adoptCandidate(c.id)
    await Promise.all([refreshApps(), refreshCandidates()])
    openSettings({ page: 'app', appId: app.id }, { selector: `.add-it[data-add="${CSS.escape(app.id)}"]` })
  } catch (e) {
    toastError(e)
  }
}

/**
 * 「采纳」from「发现 · 未采纳」context menu: moves a candidate into「发现 · 端口」
 * or「发现 · Docker」, or restores a deleted app into its corresponding group
 * (「发现 · 端口 / Docker」for discovered apps,「我的应用」for manual/published)
 * without placing it on the board.
 */
async function adoptUnadopted(target: { kind: 'candidate'; c: Candidate } | { kind: 'deleted'; app: DeletedApp }): Promise<void> {
  closeLibraryMenu()
  try {
    if (target.kind === 'candidate') {
      await api.restoreCandidate(target.c.id)
      await refreshCandidates()
      showToast(t('edit.lib.adoptedInto', { name: target.c.name, dest: t('edit.lib.foundSection', { tag: candidateTag(target.c) }) }))
      return
    }
    const { app } = target
    await api.restoreApp(app.id)
    if (app.source !== 'discovered') markAdopted(app.id)
    await Promise.all([refreshApps(), refreshDeleted()])
    void refreshCandidates()
    const dest = app.source === 'discovered' ? t('edit.lib.foundSection', { tag: appSource(app).tag }) : t('edit.lib.mine')
    showToast(t('edit.lib.adoptedInto', { name: app.name, dest }))
  } catch (e) {
    toastError(e)
  }
}

export function LibraryPanel() {
  useLocale()
  const open = useStore((s) => s.ui.panel === 'library')
  const editing = useStore((s) => s.edit !== null)

  useEffect(() => {
    if (open && !editing) setUI({ panel: null, libraryMenu: null })
  }, [open, editing])

  if (!open || !editing) return null
  return <Library />
}

/** Copies the server's publish_prompt for creating a new app via an AI agent. */
function copyAgentCreatePrompt(): void {
  void copyAsyncText(() => api.agentConnect().then((info) => info.publish_prompt))
    .then(({ ok, text }) => {
      if (ok) showToast(t('edit.lib.promptCopied'))
      else showToast(t('common.copyFailedRetry'), { copyable: true, copyText: text })
    })
    .catch(toastError)
}

/** A cell of the grid: the icon, the name, and a line for the tag and the detail. */
function Cell({
  id,
  icon,
  name,
  tag,
  meta,
  busy,
  onPick,
}: {
  id: string
  icon: HomeApp['icon']
  name: string
  /** Where the entry came from (`Docker` is drawn in the neutral tone); absent or empty for no tag. */
  tag?: string
  meta?: string | null
  busy?: boolean
  onPick: () => void
}) {
  return (
    <button
      type="button"
      className="add-it"
      data-add={id}
      aria-busy={busy || undefined}
      onClick={onPick}
      onContextMenu={(e) => {
        e.preventDefault()
        openLibraryMenu({ id, x: e.clientX, y: e.clientY })
      }}
    >
      <span className="add-ic">
        <span className="ic s44">
          <AppIcon icon={icon} />
        </span>
      </span>
      <span className="nm">{name}</span>
      <span className="mt">
        {tag && <span className={tag === 'Docker' ? 'tag dk' : 'tag'}>{tag}</span>}
        {meta}
      </span>
    </button>
  )
}

/** A cell of a discovery section: a candidate, or an app that is back where it was found. */
function FoundCell({ entry, busy, onPick }: { entry: FoundEntry; busy: boolean; onPick: () => void }) {
  return (
    <Cell
      id={entry.id}
      icon={entry.kind === 'candidate' ? entry.candidate.icon : entry.app.icon}
      name={entry.name}
      tag={entry.tag}
      meta={entry.meta}
      busy={busy}
      onPick={onPick}
    />
  )
}

function Library() {
  const items = useStore((s) => s.edit?.draft.items)
  const focusKey = useStore((s) => s.ui.focusKey)
  const apps = useStore((s) => s.apps)
  const candidates = useStore((s) => s.candidates)
  const deleted = useStore((s) => s.deleted)
  const ref = useRef<HTMLElement>(null)
  const [scanning, setScanning] = useState(false)
  const [restoring, setRestoring] = useState<string | null>(null)
  const [collapsed, setCollapsed] = useState<Set<LibrarySectionId>>(() => readCollapsedSections())
  const { adopting, adopt } = useAdopt()

  useEffect(() => {
    void refreshCandidates()
    void refreshDeleted()
  }, [])

  // The board being edited decides what is on it: an app taken off it while
  // the panel is open goes back under 发现 at once, and returns to 我的应用
  // when the removal is undone.
  const onBoard = useMemo(() => appsOnBoard(items ?? []), [items])
  // The adoptions are not store state: the app list changes right after one,
  // and that is what makes this run again with the app on top of 我的应用.
  const sections = useMemo(
    () => buildSections(apps, candidates ?? [], freshAdoptions(), onBoard, deleted ?? []),
    [apps, candidates, deleted, onBoard],
  )

  const anchor = useMemo(() => {
    const it = focusKey ? items?.find((x) => x.key === focusKey) : undefined
    if (!it) return null
    if (it.kind === 'spacer') return t('edit.lib.selectedSpacer')
    return t('edit.lib.anchorName', { name: apps.find((a) => a.id === it.app_id)?.name ?? it.app_id ?? '' })
  }, [focusKey, items, apps])

  useEffect(() => {
    const el = ref.current
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
    el?.querySelector<HTMLElement>('.add-it, .dr-close')?.focus({ preventScroll: true })
    return () => {
      const now = document.activeElement
      const lost = !now || now === document.body || el?.contains(now)
      if (lost && opener?.isConnected) opener.focus({ preventScroll: true })
    }
  }, [])

  const rescan = async (): Promise<void> => {
    if (scanning) return
    setScanning(true)
    try {
      const res = await api.scan()
      setState({ candidates: res.candidates })
      showToast(t('edit.lib.scanDone', { count: newFoundCount(res.candidates) }))
    } catch (e) {
      toastError(e)
    } finally {
      setScanning(false)
    }
  }

  const toggleSection = (id: LibrarySectionId) => {
    setCollapsed((prev) => {
      const next = toggleCollapsedSection(prev, id)
      writeCollapsedSections(next)
      return next
    })
  }

  /** A click on a discovery entry: a candidate is adopted and placed, an app that is back there only goes on the board again. */
  const pick = (entry: FoundEntry): void => {
    if (entry.kind === 'candidate') void adopt(entry.candidate)
    else addFromLibrary({ kind: 'app', appId: entry.app.id })
  }

  /** A click under 发现 · 未采纳: adopts and places on the board. */
  const pickUnadopted = async (entry: UnadoptedEntry): Promise<void> => {
    if (entry.kind === 'candidate') {
      void adopt(entry.candidate)
      return
    }
    setRestoring(entry.app.id)
    try {
      await restoreDeleted(entry.app)
    } catch (e) {
      toastError(e)
    } finally {
      setRestoring(null)
    }
  }

  const section = (id: LibrarySectionId, title: string, count: number | null, right: ReactNode, body: ReactNode) => {
    const isCollapsed = collapsed.has(id)
    const bodyId = `add-sec-${id}`
    return (
      <section className={isCollapsed ? 'add-sec is-collapsed' : 'add-sec'}>
        <h3 className="add-h">
          <button
            type="button"
            className="add-toggle"
            aria-expanded={!isCollapsed}
            aria-controls={bodyId}
            onClick={() => toggleSection(id)}
          >
            <svg className="add-chev" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="m4 6 4 4 4-4" />
            </svg>
            <span>{title}</span>
            {count !== null && <span className="cnt">{count}</span>}
          </button>
          <span className="sp" />
          {right}
        </h3>
        {!isCollapsed && <div id={bodyId}>{body}</div>}
      </section>
    )
  }

  return (
    <aside ref={ref} className="drawer lib" role="dialog" aria-label={t('edit.toolbar.addApp')}>
      <header className="dr-head">
        <div className="lib-head">
          <h2 className="lib-title">{t('edit.toolbar.addApp')}</h2>
          <p className="lib-where">{anchor ? t('edit.lib.addAfter', { anchor }) : t('edit.lib.addEnd')}</p>
        </div>
        <button
          type="button"
          className="dr-close"
          aria-label={t('common.close')}
          onClick={() => {
            setUI({ panel: null, libraryMenu: null })
          }}
        >
          <CloseIcon />
        </button>
      </header>
      <div className="dr-body">
        {section(
          'ports',
          t('edit.lib.foundPorts'),
          sections.ports.length,
          <button type="button" className="add-action" disabled={scanning} onClick={() => void rescan()}>
            {scanning ? t('edit.lib.scanning') : t('edit.lib.rescan')}
          </button>,
          sections.ports.length > 0 ? (
            <div className="add-grid">
              {sections.ports.map((entry) => (
                <FoundCell key={entry.id} entry={entry} busy={adopting === entry.id} onPick={() => pick(entry)} />
              ))}
            </div>
          ) : (
            <p className="add-empty">{t('edit.lib.noNewFound')}</p>
          ),
        )}

        {sections.docker.length > 0 &&
          section(
            'docker',
            t('edit.lib.foundDocker'),
            sections.docker.length,
            null,
            <div className="add-grid">
              {sections.docker.map((entry) => (
                <FoundCell key={entry.id} entry={entry} busy={adopting === entry.id} onPick={() => pick(entry)} />
              ))}
            </div>,
          )}

        {section(
          'mine',
          t('edit.lib.mine'),
          sections.mine.length,
          null,
          <div className="add-grid">
            <button
              type="button"
              className="add-it"
              data-add-manual=""
              onClick={() => openSettings({ page: 'manual' }, { selector: '.add-it[data-add-manual]' })}
            >
              <span className="add-ic">
                <i className="add-sp" aria-hidden="true">
                  ＋
                </i>
              </span>
              <span className="nm">{t('edit.lib.manualAdd')}</span>
              <span className="mt" aria-hidden="true" />
            </button>
            <button
              type="button"
              className="add-it"
              data-add-agent-create=""
              onClick={copyAgentCreatePrompt}
            >
              <span className="add-ic">
                <i className="add-sp" aria-hidden="true">
                  ✦
                </i>
              </span>
              <span className="nm">{t('edit.lib.agentCreate')}</span>
              <span className="mt">{t('edit.lib.agentCreateMeta')}</span>
            </button>
            {sections.mine.map(({ app, source }) => (
              <Cell
                key={app.id}
                id={app.id}
                icon={app.icon}
                name={app.name}
                tag={source.tag}
                meta={source.meta}
                onPick={() => addFromLibrary({ kind: 'app', appId: app.id })}
              />
            ))}
          </div>,
        )}

        {sections.official.length > 0 &&
          section(
            'official',
            t('edit.lib.official'),
            sections.official.length,
            null,
            <div className="add-grid">
              {sections.official.map((a) => (
                <Cell key={a.id} id={a.id} icon={a.icon} name={a.name} onPick={() => addFromLibrary({ kind: 'app', appId: a.id })} />
              ))}
            </div>,
          )}

        {section(
          'spacer',
          t('edit.lib.spacer'),
          2,
          null,
          <div className="add-grid">
            <button type="button" className="add-it" onClick={() => addFromLibrary({ kind: 'spacer', size: 'icon' })}>
              <span className="add-ic">
                <i className="add-sp" aria-hidden="true">
                  ＋
                </i>
              </span>
              <span className="nm">{t('edit.lib.spacer1x1')}</span>
              <span className="mt" aria-hidden="true" />
            </button>
            <button type="button" className="add-it" onClick={() => addFromLibrary({ kind: 'spacer', size: 's' })}>
              <span className="add-ic">
                <i className="add-sp s2" aria-hidden="true">
                  ＋
                </i>
              </span>
              <span className="nm">{t('edit.lib.spacer2x2')}</span>
              <span className="mt" aria-hidden="true" />
            </button>
          </div>,
        )}

        {sections.unadopted.length > 0 &&
          section(
            'unadopted',
            t('edit.lib.foundUnadopted'),
            sections.unadopted.length,
            null,
            <div className="add-grid">
              {sections.unadopted.map((entry) => (
                <Cell
                  key={entry.id}
                  id={entry.id}
                  icon={entry.kind === 'candidate' ? entry.candidate.icon : entry.app.icon}
                  name={entry.name}
                  tag={entry.tag}
                  meta={entry.meta}
                  busy={entry.kind === 'candidate' ? adopting === entry.id : restoring === entry.id}
                  onPick={() => void pickUnadopted(entry)}
                />
              ))}
            </div>,
          )}
      </div>
    </aside>
  )
}

/** The menu of one entry of the panel: unified across groups, with 发现 · 未采纳 offering 采纳 + 复制地址. */
export function LibraryMenu() {
  const menu = useStore((s) => s.ui.libraryMenu)
  const apps = useStore((s) => s.apps)
  const candidates = useStore((s) => s.candidates)
  const deleted = useStore((s) => s.deleted)
  const editing = useStore((s) => s.edit !== null)
  const [confirmDelete, setConfirmDelete] = useState(false)

  const candidate = menu ? candidates?.find((c) => c.id === menu.id) : undefined
  const app = menu && !candidate ? apps.find((a) => a.id === menu.id) : undefined
  const trashed = menu && !candidate && !app ? deleted?.find((d) => d.id === menu.id) : undefined
  // The entry is gone (adopted elsewhere, deleted) or editing ended: nothing to act on.
  const missing = menu !== null && (!editing || (!candidate && !app && !trashed))
  useEffect(() => {
    if (missing) closeLibraryMenu()
  }, [missing])
  // The question to delete is about one entry: it is not carried over to the next.
  const menuId = menu?.id
  useEffect(() => {
    setConfirmDelete(false)
  }, [menuId])

  if (!menu || missing) return null
  const close: MenuClose = (restoreFocus, opener) => {
    closeLibraryMenu()
    if (restoreFocus) refocus(opener)
  }
  if (confirmDelete && app) {
    return (
      <MenuShell x={menu.x} y={menu.y} label={app.name} close={close}>
        <MenuHead icon={app.icon} name={app.name} detail={sourceLine(appSource(app))} />
        <hr />
        <p className="note">{t('edit.lib.deleteNote')}</p>
        <button type="button" role="menuitem" className="mi" onClick={() => setConfirmDelete(false)}>
          {t('common.cancel')}
        </button>
        <button type="button" role="menuitem" className="mi danger" onClick={() => void deleteLiveApp(app)}>
          {t('common.delete')}
        </button>
      </MenuShell>
    )
  }
  const unadoptedCandidate = candidate?.other ? candidate : undefined
  return (
    <MenuShell x={menu.x} y={menu.y} label={candidate?.name ?? app?.name ?? trashed?.name ?? ''} close={close}>
      {unadoptedCandidate ? (
        <UnadoptedEntries target={{ kind: 'candidate', c: unadoptedCandidate }} />
      ) : candidate ? (
        <CandidateEntries c={candidate} />
      ) : app ? (
        <AppEntries app={app} onAskDelete={app.kind !== 'builtin' ? () => setConfirmDelete(true) : undefined} />
      ) : trashed ? (
        <UnadoptedEntries target={{ kind: 'deleted', app: trashed }} />
      ) : null}
    </MenuShell>
  )
}

/** Deletes a live non-builtin app after confirmation, purging any blocks in the current edit session. */
async function deleteLiveApp(app: HomeApp): Promise<void> {
  closeLibraryMenu()
  try {
    await api.deleteApp(app.id)
    purgeAppFromSession(app.id)
    await Promise.all([refreshApps(), refreshDeleted()])
    void refreshCandidates()
    const layout = getState().layout
    if (layout) void loadLayout(layout.id)
    showToast(t('edit.lib.deletedApp', { name: app.name }))
  } catch (e) {
    toastError(e)
  }
}

function MenuHead({ icon, name, detail }: { icon: HomeApp['icon']; name: string; detail: string }) {
  return (
    <div className="hd" role="presentation">
      <div className="hd-logo">
        <AppIcon icon={icon} />
      </div>
      <div className="hd-text">
        <b>{name}</b>
        <span>{detail}</span>
      </div>
    </div>
  )
}

/** Copies from a menu entry: the menu closes, and the toast says what was copied. */
async function copyFromMenu(text: string, what: string): Promise<void> {
  closeLibraryMenu()
  showToast((await copyText(text)) ? t('edit.lib.copiedWhat', { what }) : t('menu.copyFailed'))
}

function CopyAddressItem({ address }: { address: string }) {
  return (
    <button
      type="button"
      role="menuitem"
      className="mi"
      aria-disabled={!address || undefined}
      onClick={address ? () => void copyFromMenu(address, t('edit.lib.address')) : undefined}
    >
      {t('edit.lib.copyAddress')}{address && <span className="r">{shortUrl(address)}</span>}
    </button>
  )
}

/** "127.0.0.1:8123" from the candidate's local address; ":8123" if it does not parse. */
function localHost(c: Pick<Candidate, 'local_url' | 'port'>): string {
  try {
    return new URL(c.local_url).host
  } catch {
    return `:${c.port}`
  }
}

/** An entry under「发现 · 未采纳」: 采纳 (move to 发现 · 端口/Docker or 我的应用) and 复制地址. */
function UnadoptedEntries({ target }: { target: { kind: 'candidate'; c: Candidate } | { kind: 'deleted'; app: DeletedApp } }) {
  const isCand = target.kind === 'candidate'
  const icon = isCand ? target.c.icon : target.app.icon
  const name = isCand ? target.c.name : target.app.name
  const detail = isCand
    ? target.c.source === 'docker'
      ? `Docker · ${target.c.container ?? ''}`
      : `${t('source.port')} · ${localHost(target.c)}`
    : sourceLine(appSource(target.app))
  const address = isCand
    ? candidateAddress(target.c)
    : libraryAppAddress(target.app, window.location.hostname, window.location.protocol === 'https:', window.location.origin)
  return (
    <>
      <MenuHead icon={icon} name={name} detail={detail} />
      <hr />
      <button type="button" role="menuitem" className="mi" onClick={() => void adoptUnadopted(target)}>
        {t('edit.lib.adopt')}
      </button>
      <CopyAddressItem address={address} />
    </>
  )
}

/** A candidate under「发现 · 端口」or「发现 · Docker」: 添加到主屏, 应用设置…, 复制地址, 删除. */
function CandidateEntries({ c }: { c: Candidate }) {
  const { adopting, adopt } = useAdopt()
  const address = candidateAddress(c)
  const detail = c.source === 'docker' ? `Docker · ${c.container ?? ''}` : `${t('source.port')} · ${localHost(c)}`
  return (
    <>
      <MenuHead icon={c.icon} name={c.name} detail={detail} />
      <hr />
      <button
        type="button"
        role="menuitem"
        className="mi"
        aria-busy={adopting === c.id || undefined}
        onClick={() => {
          closeLibraryMenu()
          void adopt(c)
        }}
      >
        {t('edit.lib.addToHome')}
      </button>
      <button
        type="button"
        role="menuitem"
        className="mi"
        aria-busy={adopting === c.id || undefined}
        onClick={() => {
          closeLibraryMenu()
          void adoptAndCopyForAgent(c)
        }}
      >
        {t('edit.lib.adoptAndCopy')}
      </button>
      <button type="button" role="menuitem" className="mi" onClick={() => void openCandidateSettings(c)}>
        {t('menu.appSettings')}
      </button>
      <CopyAddressItem address={address} />
      <hr />
      <button type="button" role="menuitem" className="mi danger" onClick={() => void removeCandidate(c)}>
        {t('common.delete')}
      </button>
    </>
  )
}

/**
 * An app (under「发现 · 端口 / Docker」「我的应用」or「官方」): 添加到主屏,
 * 应用设置…, 复制地址, and 删除 (for non-builtin apps, after confirmation).
 */
function AppEntries({ app, onAskDelete }: { app: HomeApp; onAskDelete?: () => void }) {
  const address = libraryAppAddress(app, window.location.hostname, window.location.protocol === 'https:', window.location.origin)
  return (
    <>
      <MenuHead icon={app.icon} name={app.name} detail={app.kind === 'builtin' ? t('edit.lib.officialApp') : sourceLine(appSource(app))} />
      <hr />
      <button
        type="button"
        role="menuitem"
        className="mi"
        onClick={() => {
          closeLibraryMenu()
          addFromLibrary({ kind: 'app', appId: app.id })
        }}
      >
        {t('edit.lib.addToHome')}
      </button>
      <button
        type="button"
        role="menuitem"
        className="mi"
        onClick={() => {
          // The menu entry is gone when the window closes; the cell it was opened on gets the focus back.
          closeLibraryMenu()
          openSettings({ page: 'app', appId: app.id }, { selector: `.add-it[data-add="${CSS.escape(app.id)}"]` })
        }}
      >
        {t('menu.appSettings')}
      </button>
      <CopyAddressItem address={address} />
      {onAskDelete && (
        <>
          <hr />
          <button type="button" role="menuitem" className="mi danger" onClick={onAskDelete}>
            {t('common.delete')}
          </button>
        </>
      )}
    </>
  )
}
