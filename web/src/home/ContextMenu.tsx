import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { removeBlock } from '../edit/session'
import { SIZES } from '../grid/sizes'
import { removeFromDraft, resize } from '../grid/order'
import { AppIcon } from '../icon/AppIcon'
import { api } from '../lib/api'
import { copyAsyncText, copyText } from '../lib/clipboard'
import type { HomeApp, LayoutItem, Size } from '../lib/types'
import { NO_ADDRESS_MESSAGE, resolveOpenTarget } from '../lib/open'
import { widgetFor } from '../lib/widget'
import { revertAndRefresh, toastError } from '../panels/revert'
import { shortUrl } from '../panels/format'
import { getState, openSettings, setLayout, setUI, showToast, updateDraft, useStore } from '../state/store'
import { closeMenu, openPreview } from './keyboard'
import { placeMenu, wrapIndex } from './nav'
import './overlay.css'

/** How long the undo toast of a removal stays (visual direction §10.3: 10 s). */
const UNDO_MS = 10_000

const SIZE_LABEL: Record<Size, string> = { icon: '图标', s: 'S', m: 'M', l: 'L', xl: 'XL' }

/** How long after the menu opened (and after the last scroll seen meanwhile) a scroll counts as one that closes the menu. */
const SCROLL_SETTLE_MS = 100

/**
 * Right-click menu, and on a touch screen a tap on the block in edit mode
 * (visual direction §10.1, batch plan §3.8): for an app block preview, copy
 * App ID, copy the agent prompt, "显示为" sizes (solid when the app declares
 * them) and 应用设置…; for a spacer block (edit mode only) 应用设置… and
 * remove. The block comes from `ui.menu.key`; the menu closes itself when that
 * block is gone.
 *
 * MenuShell, the positioning and the closing, is shared with the menu of the
 * board's empty spot (BoardMenu) and of the「添加应用」panel's entries
 * (LibraryMenu): each passes the function that closes its own menu.
 */
export function ContextMenu() {
  const menu = useStore((s) => s.ui.menu)
  const items = useStore((s) => s.edit?.draft.items ?? s.layout?.items)
  const apps = useStore((s) => s.apps)

  const item = menu ? items?.find((i) => i.key === menu.key) : undefined
  const app = item?.app_id ? apps.find((a) => a.id === item.app_id) : undefined
  const missing = menu !== null && (!item || (item.kind === 'app' && !app))
  useEffect(() => {
    if (missing) setUI({ menu: null })
  }, [missing])

  if (!menu || !item) return null
  const at = `${menu.key}@${menu.x},${menu.y}`
  if (item.kind === 'spacer') return <SpacerMenu key={at} x={menu.x} y={menu.y} item={item} />
  if (!app) return null
  return <AppMenu key={at} x={menu.x} y={menu.y} item={item} app={app} />
}

/**
 * Closes the menu. `opener` is the element that had the focus when the menu
 * opened; a menu whose entries unmount with it gives the focus back to it
 * when `restoreFocus` is set.
 */
export type MenuClose = (restoreFocus: boolean, opener: HTMLElement | null) => void

export interface MenuShellProps {
  x: number
  y: number
  label: string
  close?: MenuClose
  children: ReactNode
}

/** Positioning, focus, closing on outside input and keyboard handling, shared by the menus. */
export function MenuShell({ x, y, label, close = closeMenuFromShell, children }: MenuShellProps) {
  const ref = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null)

  // Measure, then place; this runs before the first paint, so the menu never shows at the wrong spot.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    setPos(
      placeMenu(
        { x, y },
        { width: el.offsetWidth, height: el.offsetHeight },
        { width: window.innerWidth, height: window.innerHeight },
      ),
    )
  }, [x, y])

  // Keyboard users land on the first entry; so does a mouse user (it is the "hover" row of the sandbox).
  const opener = useRef<HTMLElement | null>(null)
  useEffect(() => {
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    entries(ref.current)[0]?.focus({ preventScroll: true })
  }, [])
  // The latest `close` is read through a ref, so the listeners below are installed once.
  const closeRef = useRef(close)
  closeRef.current = close

  // Clicking outside and resizing close the menu at once. So does a scroll, but not one that was
  // already under way when the menu opened: a right-click often follows the scroll that brought
  // its entry into view, or a flick on a trackpad whose glide is still going, and neither may
  // close the menu the moment it appears. Nothing counts as a scroll until everything has been
  // still for a moment; from then on any scroll closes the menu.
  useEffect(() => {
    const shut = () => closeRef.current(false, opener.current)
    const outside = (e: Event) => {
      if (e.target instanceof Node && ref.current?.contains(e.target)) return
      shut()
    }
    let still: ReturnType<typeof setTimeout> | undefined
    let settled = false
    const settle = () => {
      settled = true
    }
    const onScroll = (e: Event) => {
      if (e.target instanceof Node && ref.current?.contains(e.target)) return
      if (settled) {
        shut()
        return
      }
      clearTimeout(still)
      still = setTimeout(settle, SCROLL_SETTLE_MS)
    }
    const onResize = shut
    document.addEventListener('pointerdown', outside, true)
    still = setTimeout(settle, SCROLL_SETTLE_MS)
    window.addEventListener('scroll', onScroll, { capture: true, passive: true })
    window.addEventListener('resize', onResize)
    return () => {
      document.removeEventListener('pointerdown', outside, true)
      clearTimeout(still)
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', onResize)
    }
  }, [])

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const list = entries(ref.current)
    const at = list.indexOf(document.activeElement as HTMLElement)
    switch (e.key) {
      case 'ArrowDown':
      case 'ArrowUp': {
        e.preventDefault()
        const delta = e.key === 'ArrowDown' ? 1 : -1
        const next = at < 0 ? (delta > 0 ? 0 : list.length - 1) : wrapIndex(at, delta, list.length)
        list[next]?.focus({ preventScroll: true })
        break
      }
      case 'Home':
      case 'End':
        e.preventDefault()
        list[e.key === 'Home' ? 0 : list.length - 1]?.focus({ preventScroll: true })
        break
      case 'ArrowLeft':
      case 'ArrowRight': {
        // Inside the row of sizes the horizontal arrows step between the buttons.
        const cur = document.activeElement as HTMLElement | null
        if (!cur || cur.getAttribute('role') !== 'menuitemradio') break
        e.preventDefault()
        const row = list.filter((el) => el.getAttribute('role') === 'menuitemradio')
        const i = row.indexOf(cur) + (e.key === 'ArrowRight' ? 1 : -1)
        row[Math.min(row.length - 1, Math.max(0, i))]?.focus({ preventScroll: true })
        break
      }
      case 'Escape':
        e.preventDefault()
        closeRef.current(true, opener.current)
        break
      case 'Tab':
        e.preventDefault()
        closeRef.current(true, opener.current)
        break
    }
  }

  return (
    <div
      ref={ref}
      className="menu"
      role="menu"
      aria-label={label}
      tabIndex={-1}
      style={pos ? { left: pos.left, top: pos.top } : { left: 0, top: 0, visibility: 'hidden' }}
      onKeyDown={onKeyDown}
      onContextMenu={(e) => e.preventDefault()}
    >
      {children}
    </div>
  )
}

function SpacerMenu({ x, y, item }: { x: number; y: number; item: LayoutItem }) {
  return (
    <MenuShell x={x} y={y} label="留白块">
      <div className="hd" role="presentation">
        <div className="hd-text">
          <b>留白块</b>
          <span>{item.size === 's' ? '2×2' : '1×1'}</span>
        </div>
      </div>
      <hr />
      <button
        type="button"
        role="menuitem"
        className="mi"
        onClick={() => {
          // The window closes onto the block again, not onto nothing (the menu is gone by then).
          closeMenu()
          openSettings({ page: 'spacer', key: item.key }, { key: item.key })
        }}
      >
        应用设置…
      </button>
      <hr />
      <button
        type="button"
        role="menuitem"
        className="mi danger"
        onClick={() => {
          closeMenu(true)
          removeBlock(item.key)
        }}
      >
        从主屏移除
      </button>
    </MenuShell>
  )
}

function AppMenu({ x, y, item, app }: { x: number; y: number; item: LayoutItem; app: HomeApp }) {
  const editing = useStore((s) => s.edit !== null)
  const phone = useStore((s) => s.layout?.device === 'phone')

  // ---- actions ----

  const copy = async (text: string, done: string) => {
    closeMenu(true)
    showToast((await copyText(text)) ? done : '复制失败，请手动复制')
  }
  const copyPrompt = async () => {
    closeMenu(true)
    try {
      const { ok, text } = await copyAsyncText(() => api.appPrompt(app.id))
      if (ok) showToast('已复制')
      else showToast('复制失败，点此重试复制', { copyable: true, copyText: text })
    } catch (e) {
      toastError(e)
    }
  }
  const preview = () => {
    closeMenu()
    openPreview(item.key)
  }
  const chooseSize = async (size: Size) => {
    closeMenu(true)
    if (size === item.size) return
    if (getState().edit) {
      updateDraft((d) => ({ ...d, items: resize(d.items, item.key, size) }))
      return
    }
    const layout = getState().layout
    if (!layout) return
    try {
      const res = await api.layoutOp(layout.id, { op: 'resize', key: item.key, size })
      setLayout(res.result)
    } catch (e) {
      toastError(e)
    }
  }
  const remove = async () => {
    closeMenu(true)
    const message = `已移除「${app.name}」`
    const edit = getState().edit
    if (edit) {
      // The draft is local: undo puts the draft from before the removal back.
      const before = edit.draft
      updateDraft((d) => removeFromDraft(d, item.key))
      showToast(message, {
        actionLabel: '撤销',
        timeout: UNDO_MS,
        onAction: () => {
          if (getState().edit) updateDraft(() => before)
        },
      })
      return
    }
    const layout = getState().layout
    if (!layout) return
    try {
      const res = await api.layoutOp(layout.id, { op: 'remove', key: item.key })
      setLayout(res.result)
      const changeId = res.change_id
      showToast(
        message,
        changeId
          ? {
              actionLabel: '撤销',
              timeout: UNDO_MS,
              onAction: () => {
                revertAndRefresh(changeId, false).catch(toastError)
              },
            }
          : {},
      )
    } catch (e) {
      toastError(e)
    }
  }

  // The address a click opens, as this page would open it (a link's own
  // address, an app's tailnet address, or its LAN access port).
  const target = resolveOpenTarget(app, window.location.hostname, window.location.protocol === 'https:', window.location.origin)
  const address = 'url' in target ? target.url : ''
  const status = app.health === 'up' ? '运行中' : app.health === 'down' ? '已停止' : ''
  const sizes = SIZES.filter((s) => !(phone && s === 'xl'))

  const head = (
    <>
      <div className="hd-logo">
        <AppIcon icon={app.icon} />
      </div>
      <div className="hd-text">
        <b>{app.name}</b>
        <span>
          {app.health === 'up' && <i className="dot" />}
          {app.health === 'down' && <i className="dot hd-down" />}
          {[status, address ? shortUrl(address) : NO_ADDRESS_MESSAGE].filter(Boolean).join(' · ')}
        </span>
      </div>
    </>
  )

  return (
    <MenuShell x={x} y={y} label={app.name}>
      {address ? (
        <button
          type="button"
          role="menuitem"
          className="hd hd-btn"
          title="点击复制地址"
          onClick={() => void copy(address, '已复制地址')}
        >
          {head}
        </button>
      ) : (
        <div className="hd" role="presentation">
          {head}
        </div>
      )}
      <hr />
      <button
        type="button"
        role="menuitem"
        className="mi"
        aria-disabled={editing || undefined}
        title={editing ? '编辑中不能预览' : undefined}
        onClick={editing ? undefined : preview}
      >
        预览<span className="r">空格</span>
      </button>
      <button type="button" role="menuitem" className="mi" onClick={() => void copy(app.id, '已复制')}>
        复制 App ID<span className="r">{app.id}</span>
      </button>
      <button type="button" role="menuitem" className="mi" onClick={() => void copyPrompt()}>
        复制给 Agent 的提示词
      </button>
      <hr />
      <div className="sz-label" id="menu-sizes">
        显示为
      </div>
      <div className="sizes" role="group" aria-labelledby="menu-sizes">
        {sizes.map((s) => {
          // Sizes the app declares are solid; the icon size always is.
          const declared = s === 'icon' || widgetFor(app, s) !== null
          return (
            <button
              key={s}
              type="button"
              role="menuitemradio"
              aria-checked={s === item.size}
              className={[s === item.size ? 'on' : '', declared ? '' : 'missing'].filter(Boolean).join(' ')}
              title={declared ? undefined : '这个应用没有提供该尺寸，显示放大图标'}
              onClick={() => void chooseSize(s)}
            >
              {SIZE_LABEL[s]}
            </button>
          )
        })}
      </div>
      <hr />
      <button
        type="button"
        role="menuitem"
        className="mi"
        onClick={() => {
          // The focus goes back to this block when the window closes: the menu entry is gone by then.
          closeMenu()
          openSettings({ page: 'app', appId: app.id }, { key: item.key })
        }}
      >
        应用设置…
      </button>
      <hr />
      <button type="button" role="menuitem" className="mi danger" onClick={() => void remove()}>
        从主屏移除
      </button>
    </MenuShell>
  )
}

/** The block menu closes through closeMenu, which already knows the block to return to. */
const closeMenuFromShell: MenuClose = (restoreFocus) => closeMenu(restoreFocus)

/** The entries the arrow keys walk through, in DOM order. */
function entries(root: HTMLElement | null): HTMLElement[] {
  if (!root) return []
  return [...root.querySelectorAll<HTMLElement>('[role^="menuitem"]')].filter(
    (el) => el.getAttribute('aria-disabled') !== 'true',
  )
}
