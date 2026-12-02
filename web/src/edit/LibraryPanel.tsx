import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { AppIcon } from '../icon/AppIcon'
import { MenuShell, type MenuClose } from '../home/ContextMenu'
import { openCandidatePreview, refocus } from '../home/keyboard'
import { CloseIcon } from '../home/icons'
import { api } from '../lib/api'
import { copyText } from '../lib/clipboard'
import { appSource, sourceLine } from '../lib/source'
import type { Candidate, DeletedApp, HomeApp } from '../lib/types'
import { toastError } from '../panels/revert'
import {
  closeLibraryMenu,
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
  freshAdoptions,
  markAdopted,
  newFoundCount,
  readCollapsedSections,
  toggleCollapsedSection,
  writeCollapsedSections,
  type FoundEntry,
  type LibrarySectionId,
} from './add'
import { addFromLibrary } from './session'
import './edit.css'
import './add.css'

// 「添加应用」, the panel of edit mode, on the design of the settings sample:
// the two discovery groups first, then 我的应用, 官方, the two spacer sizes
// and, when something was deleted, 已删除. Every entry of the first three
// says where it came from, in the same words: a tag (端口, Docker, 手动添加,
// Agent 添加, 发布) and, for what was found on this machine, the container or
// the process and port. Under 发现 an entry is a candidate nobody has adopted,
// or an app taken off the board that is back where it was found; under 我的应用
// what was adopted just now comes first. A click adds the entry after the
// selected block, or at the end; the added block becomes the selected one, so
// several adds line up in order. A right click opens the entry's menu, which
// under 发现 also has 删除应用: a candidate goes under 已删除 from there (an
// app that was adopted is asked first), and a click under 已删除 brings the
// app back and places it. The panel either stands beside the home screen,
// which then leaves room for it, or takes the whole screen (App.tsx decides
// and the stylesheet places it); nothing of the board is ever covered by it.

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

/** Brings an app back from「已删除」and places it; the app list reloads first, so the block has its app. */
async function restoreDeleted(app: DeletedApp): Promise<void> {
  await api.restoreApp(app.id)
  await refreshApps()
  addFromLibrary({ kind: 'app', appId: app.id })
  void refreshDeleted()
  void refreshCandidates()
  showToast(`已恢复「${app.name}」`)
}

/** A candidate is not an app yet: deleting it only moves it under「已删除」, nothing of it is lost. */
async function removeCandidate(c: Candidate): Promise<void> {
  closeLibraryMenu()
  try {
    await api.deleteCandidate(c.id)
    await Promise.all([refreshCandidates(), refreshDeleted()])
    showToast(`已删除「${c.name}」，可在「已删除」里恢复`)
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

/** Moves a discovered entry into「发现 · 其他」("禁止发现"). */
async function suppressDiscovery(candidateId: string, name: string): Promise<void> {
  closeLibraryMenu()
  try {
    await api.suppressCandidate(candidateId)
    await refreshCandidates()
    showToast(`已将「${name}」移入「发现 · 其他」`)
  } catch (e) {
    toastError(e)
  }
}

/** Moves an entry from「发现 · 其他」back into「发现」. */
async function restoreDiscovery(candidateId: string, name: string): Promise<void> {
  closeLibraryMenu()
  try {
    await api.restoreCandidate(candidateId)
    await refreshCandidates()
    showToast(`已将「${name}」恢复到「发现」`)
  } catch (e) {
    toastError(e)
  }
}

export function LibraryPanel() {
  const open = useStore((s) => s.ui.panel === 'library')
  const editing = useStore((s) => s.edit !== null)

  useEffect(() => {
    if (open && !editing) setUI({ panel: null, libraryMenu: null })
  }, [open, editing])

  if (!open || !editing) return null
  return <Library />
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
    if (it.kind === 'spacer') return '所选留白块'
    return `「${apps.find((a) => a.id === it.app_id)?.name ?? it.app_id}」`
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
      showToast(`扫描完成，发现 ${newFoundCount(res.candidates)} 个新应用`)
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

  /** A click under 已删除: the app comes back and goes on the board. */
  const pickDeleted = async (app: DeletedApp): Promise<void> => {
    setRestoring(app.id)
    try {
      await restoreDeleted(app)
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
    <aside ref={ref} className="drawer lib" role="dialog" aria-label="添加应用">
      <header className="dr-head">
        <div className="lib-head">
          <h2 className="lib-title">添加应用</h2>
          <p className="lib-where">{anchor ? `添加到${anchor}之后` : '添加到末尾'}</p>
        </div>
        <button
          type="button"
          className="dr-close"
          aria-label="关闭"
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
          '发现 · 端口',
          sections.ports.length,
          <button type="button" className="add-action" disabled={scanning} onClick={() => void rescan()}>
            {scanning ? '扫描中…' : '重新扫描'}
          </button>,
          sections.ports.length > 0 ? (
            <div className="add-grid">
              {sections.ports.map((entry) => (
                <FoundCell key={entry.id} entry={entry} busy={adopting === entry.id} onPick={() => pick(entry)} />
              ))}
            </div>
          ) : (
            <p className="add-empty">没有新发现。</p>
          ),
        )}

        {sections.docker.length > 0 &&
          section(
            'docker',
            '发现 · Docker',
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
          '我的应用',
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
              <span className="nm">手动添加</span>
              <span className="mt" aria-hidden="true" />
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
            '官方',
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
          '留白',
          2,
          null,
          <div className="add-grid">
            <button type="button" className="add-it" onClick={() => addFromLibrary({ kind: 'spacer', size: 'icon' })}>
              <span className="add-ic">
                <i className="add-sp" aria-hidden="true">
                  ＋
                </i>
              </span>
              <span className="nm">1×1 留白</span>
              <span className="mt" aria-hidden="true" />
            </button>
            <button type="button" className="add-it" onClick={() => addFromLibrary({ kind: 'spacer', size: 's' })}>
              <span className="add-ic">
                <i className="add-sp s2" aria-hidden="true">
                  ＋
                </i>
              </span>
              <span className="nm">2×2 留白</span>
              <span className="mt" aria-hidden="true" />
            </button>
          </div>,
        )}

        {sections.other.length > 0 &&
          section(
            'other',
            '发现 · 其他',
            sections.other.length,
            null,
            <div className="add-grid">
              {sections.other.map((entry) => (
                <FoundCell key={entry.id} entry={entry} busy={adopting === entry.id} onPick={() => pick(entry)} />
              ))}
            </div>,
          )}

        {sections.deleted.length > 0 &&
          section(
            'deleted',
            '已删除',
            sections.deleted.length,
            null,
            <div className="add-grid">
              {sections.deleted.map(({ app, source }) => (
                <Cell
                  key={app.id}
                  id={app.id}
                  icon={app.icon}
                  name={app.name}
                  tag={source.tag}
                  meta={source.meta}
                  busy={restoring === app.id}
                  onPick={() => void pickDeleted(app)}
                />
              ))}
            </div>,
          )}
      </div>
    </aside>
  )
}

/** The menu of one entry of the panel: different entries for a candidate, an app and a deleted app. */
export function LibraryMenu() {
  const menu = useStore((s) => s.ui.libraryMenu)
  const apps = useStore((s) => s.apps)
  const candidates = useStore((s) => s.candidates)
  const deleted = useStore((s) => s.deleted)
  const items = useStore((s) => s.edit?.draft.items)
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

  // An adopted app is under 发现, and not under 我的应用, while it has no block on the board being edited.
  const onBoard = useMemo(() => appsOnBoard(items ?? []), [items])
  const found = app !== undefined && app.source === 'discovered' && !onBoard.has(app.id)
  const linkedCandidate = found ? candidates?.find((c) => c.app_id === app.id) : undefined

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
        <p className="note">移除主屏上的所有位置与 Hearth 配置，不影响应用自己的程序和文件。之后可在「已删除」里恢复，组件与集成的密钥不会一起恢复。</p>
        <button type="button" role="menuitem" className="mi" onClick={() => setConfirmDelete(false)}>
          取消
        </button>
        <button type="button" role="menuitem" className="mi danger" onClick={() => void deleteFoundApp(app)}>
          删除
        </button>
      </MenuShell>
    )
  }
  return (
    <MenuShell x={menu.x} y={menu.y} label={candidate?.name ?? app?.name ?? trashed?.name ?? ''} close={close}>
      {candidate ? (
        <CandidateEntries c={candidate} />
      ) : app ? (
        <AppEntries app={app} onAskDelete={found ? () => setConfirmDelete(true) : undefined} candidate={linkedCandidate} />
      ) : trashed ? (
        <DeletedEntries app={trashed} />
      ) : null}
    </MenuShell>
  )
}

/** An adopted app under 发现 is deleted like one in settings, after its question was answered: it goes under 已删除. */
async function deleteFoundApp(app: HomeApp): Promise<void> {
  closeLibraryMenu()
  try {
    await api.deleteApp(app.id)
    await Promise.all([refreshApps(), refreshDeleted()])
    void refreshCandidates()
    showToast(`已删除「${app.name}」，可在「已删除」里恢复`)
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
  showToast((await copyText(text)) ? `已复制${what}` : '复制失败，请手动复制')
}

/** "127.0.0.1:8123" from the candidate's local address; ":8123" if it does not parse. */
function localHost(c: Pick<Candidate, 'local_url' | 'port'>): string {
  try {
    return new URL(c.local_url).host
  } catch {
    return `:${c.port}`
  }
}

/** A candidate is not an app yet: it can be looked at, adopted, configured, suppressed/restored, have its address copied, or be put under 已删除. */
function CandidateEntries({ c }: { c: Candidate }) {
  const { adopting, adopt } = useAdopt()
  const address = candidateAddress(c)
  const detail = c.source === 'docker' ? `Docker · ${c.container ?? ''}` : `端口 · ${localHost(c)}`
  return (
    <>
      <MenuHead icon={c.icon} name={c.name} detail={detail} />
      <hr />
      <button
        type="button"
        role="menuitem"
        className="mi"
        onClick={() => {
          closeLibraryMenu()
          openCandidatePreview(c.id)
        }}
      >
        预览
      </button>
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
        采纳并添加到主屏
      </button>
      <button type="button" role="menuitem" className="mi" onClick={() => void openCandidateSettings(c)}>
        应用设置…
      </button>
      {c.other && (
        <button type="button" role="menuitem" className="mi" onClick={() => void restoreDiscovery(c.id, c.name)}>
          恢复
        </button>
      )}
      {address && (
        <button type="button" role="menuitem" className="mi" onClick={() => void copyFromMenu(address, '地址')}>
          复制地址<span className="r">:{c.port}</span>
        </button>
      )}
      <hr />
      {!c.other && (
        <button type="button" role="menuitem" className="mi" onClick={() => void suppressDiscovery(c.id, c.name)}>
          禁止发现
        </button>
      )}
      <button type="button" role="menuitem" className="mi danger" onClick={() => void removeCandidate(c)}>
        删除应用
      </button>
    </>
  )
}

/** A deleted app comes back onto the board, or has its id copied. */
function DeletedEntries({ app }: { app: DeletedApp }) {
  return (
    <>
      <MenuHead icon={app.icon} name={app.name} detail={sourceLine(appSource(app))} />
      <hr />
      <button
        type="button"
        role="menuitem"
        className="mi"
        onClick={() => {
          closeLibraryMenu()
          void restoreDeleted(app).catch(toastError)
        }}
      >
        恢复并添加到主屏
      </button>
      <button type="button" role="menuitem" className="mi" onClick={() => void copyFromMenu(app.id, ' App ID')}>
        复制 App ID<span className="r">{app.id}</span>
      </button>
    </>
  )
}

/**
 * An app (one of mine, an official one, or one back under 发现) is placed,
 * opened in settings, or has its id copied. Under 发现 it can also be
 * deleted, after the question `onAskDelete` opens; an official app never.
 */
function AppEntries({ app, onAskDelete, candidate }: { app: HomeApp; onAskDelete?: () => void; candidate?: Candidate }) {
  const canSuppress = candidate !== undefined && !candidate.other
  const canRestore = candidate !== undefined && Boolean(candidate.other)
  return (
    <>
      <MenuHead icon={app.icon} name={app.name} detail={app.kind === 'builtin' ? '官方应用' : sourceLine(appSource(app))} />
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
        添加到主屏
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
        应用设置…
      </button>
      {canRestore && (
        <button type="button" role="menuitem" className="mi" onClick={() => void restoreDiscovery(candidate.id, app.name)}>
          恢复
        </button>
      )}
      <button type="button" role="menuitem" className="mi" onClick={() => void copyFromMenu(app.id, ' App ID')}>
        复制 App ID<span className="r">{app.id}</span>
      </button>
      {(canSuppress || onAskDelete) && (
        <>
          <hr />
          {canSuppress && (
            <button type="button" role="menuitem" className="mi" onClick={() => void suppressDiscovery(candidate.id, app.name)}>
              禁止发现
            </button>
          )}
          {onAskDelete && (
            <button type="button" role="menuitem" className="mi danger" onClick={onAskDelete}>
              删除应用
            </button>
          )}
        </>
      )}
    </>
  )
}
