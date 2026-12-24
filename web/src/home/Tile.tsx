import { memo, useEffect, useRef, type MouseEvent, type PointerEvent } from 'react'
import { useDrag } from '../edit/useDrag'
import { t, useLocale } from '../i18n'
import { AppIcon } from '../icon/AppIcon'
import { openApp } from '../lib/open'
import type { HomeApp, LayoutItem } from '../lib/types'
import { blockContent } from '../lib/widget'
import { openLibrary, setUI, showToast, useStore } from '../state/store'
import { FallbackTile } from './FallbackTile'
import { openPreview } from './keyboard'
import { SizedTile } from '../widget/SizedTile'

/** Touch: hold this long while browsing to open the preview. */
const LONG_PRESS_MS = 500
/** Touch: moving further than this cancels the long press (it is a scroll). */
const LONG_PRESS_SLOP = 8

export interface TileProps {
  item: LayoutItem
  /** Undefined when the layout names an app that is not loaded (yet); nothing is drawn then. */
  app: HomeApp | undefined
  /** Pixel rectangle on the board. */
  left: number
  top: number
  width: number
  height: number
  editing: boolean
}

interface Press {
  x: number
  y: number
  timer: number
}

/**
 * One block of the board. The outer `.slot` is positioned and sized by the
 * packing result and animates when that changes; `.t` inside carries the look
 * (class names as in the sandbox). A non-icon size renders the app's region
 * page when it declares one, or the page region framed for it (`.t.wgt` +
 * SizedTile), and the enlarged-logo placeholder (FallbackTile, `.t.fb`) when
 * it has neither to show.
 *
 * useDrag's props go on `.slot`; click, context menu, long press and focus
 * handlers are on `.t`, so the two never collide. A spacer is drawn only in
 * edit mode, as a dashed frame.
 */
export const Tile = memo(function Tile({ item, app, left, top, width, height, editing }: TileProps) {
  useLocale()
  const drag = useDrag(item.key)
  const menuOpen = useStore((s) => s.ui.menu?.key === item.key)
  const previewing = useStore((s) => s.ui.preview !== null && 'key' in s.ui.preview && s.ui.preview.key === item.key)
  // The block that has the "selection" (the last one hovered, focused or
  // dropped) keeps the accent outline after the pointer leaves it.
  const selected = useStore((s) => s.ui.focusKey === item.key)
  // A phone draws an xl block as an l one, and what it shows with it.
  const phone = useStore((s) => s.device.cls === 'phone')
  const press = useRef<Press | null>(null)
  const fired = useRef(false)

  const cancelPress = () => {
    if (press.current) {
      window.clearTimeout(press.current.timer)
      press.current = null
    }
  }
  useEffect(
    () => () => {
      if (press.current) window.clearTimeout(press.current.timer)
    },
    [],
  )

  const slotStyle = { transform: `translate(${left}px, ${top}px)`, width, height }

  if (item.kind === 'spacer') {
    if (!editing) return null
    // Right-click opens the spacer's menu (batch plan §3.8). A touch long
    // press belongs to the drag; a touch tap opens the menu via useDrag.
    const onSpacerContextMenu = (e: MouseEvent) => {
      e.preventDefault()
      const pointerType = (e.nativeEvent as globalThis.PointerEvent).pointerType
      if (pointerType && pointerType !== 'mouse') return
      setUI({ menu: { key: item.key, x: e.clientX, y: e.clientY } })
    }
    return (
      <div {...drag} className="slot spacer" data-key={item.key} style={slotStyle}>
        <div
          className={menuOpen || selected ? 't spacer-box sel' : 't spacer-box'}
          onContextMenu={onSpacerContextMenu}
          onFocus={() => setUI({ focusKey: item.key })}
        >
          <span className="del" role="button" aria-label={t('tile.spacerRemove')}>
            −
          </span>
          {/* The whole frame is the way to add something right after this block. */}
          <button
            type="button"
            className="sp-add"
            aria-label={t('tile.spacerAddAfter')}
            title={t('tile.addApp')}
            onClick={(e) => {
              e.stopPropagation()
              openLibrary(item.key)
            }}
          >
            <span aria-hidden="true">＋</span>
          </button>
        </div>
      </div>
    )
  }
  if (!app) return null

  const onClick = () => {
    if (editing) return // editing: a click selects, dragging moves, nothing opens
    if (fired.current) {
      fired.current = false // the click that follows a long press
      return
    }
    openApp(app, (m) => {
      showToast(m)
    })
  }
  // A long press while browsing opens the preview, as Space and the menu's
  // 预览 do. The menu is a tap on the block in edit mode (useDrag). The finger
  // is still down when the preview appears: the click its release makes is
  // swallowed here, and wherever else it lands (keyboard.ts).
  const longPress = () => {
    cancelPress()
    if (fired.current) return // already open: the timer and the browser's own long press both lead here
    fired.current = true
    openPreview(item.key, { held: true })
  }
  const onContextMenu = (e: MouseEvent) => {
    e.preventDefault()
    const pointerType = (e.nativeEvent as globalThis.PointerEvent).pointerType
    const finger = Boolean(pointerType) && pointerType !== 'mouse'
    // A touch long press belongs to the drag in edit mode.
    if (editing && finger) return
    if (finger) {
      longPress() // the browser's own long press, where it fires this (Android)
      return
    }
    cancelPress()
    setUI({ menu: { key: item.key, x: e.clientX, y: e.clientY } })
  }
  const onPointerDown = (e: PointerEvent) => {
    fired.current = false
    if (editing || e.pointerType === 'mouse') return
    cancelPress()
    const timer = window.setTimeout(longPress, LONG_PRESS_MS)
    press.current = { x: e.clientX, y: e.clientY, timer }
  }
  const onPointerMove = (e: PointerEvent) => {
    const p = press.current
    if (p && Math.hypot(e.clientX - p.x, e.clientY - p.y) > LONG_PRESS_SLOP) cancelPress()
  }
  const focus = () => setUI({ focusKey: item.key })

  const stopped = app.health === 'down'
  const unread = app.unread ?? 0
  const iconSize = item.size === 'icon'
  // A size with something to show — the app's page, or a page region framed
  // for it — is a widget block (.t.wgt); any other keeps the enlarged-logo
  // placeholder (.t.fb).
  const content = iconSize ? null : blockContent(app, item.size, phone)
  const cls = ['t', iconSize ? 'icon' : content ? 'wgt' : 'fb', iconSize && stopped ? 'off' : '', menuOpen || selected ? 'sel' : '']
    .filter(Boolean)
    .join(' ')

  return (
    <div {...drag} className={previewing ? 'slot is-previewing' : 'slot'} data-key={item.key} style={slotStyle}>
      <div
        className={cls}
        role="button"
        tabIndex={0}
        aria-label={app.name}
        title={app.name}
        onClick={onClick}
        onContextMenu={onContextMenu}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={cancelPress}
        onPointerCancel={cancelPress}
        onPointerLeave={cancelPress}
        onMouseEnter={editing ? undefined : focus}
        onFocus={focus}
      >
        {editing && (
          <span className="del" role="button" aria-label={t('tile.removeApp', { name: app.name })}>
            −
          </span>
        )}
        {iconSize ? (
          <>
            <div className="logo">
              <AppIcon icon={app.icon} />
            </div>
            <div className="lbl">{stopped ? t('status.down') : app.name}</div>
            {unread > 0 && <span className="badge">{unread > 99 ? '99+' : unread}</span>}
          </>
        ) : content ? (
          <SizedTile app={app} size={item.size} width={width} height={height} blockKey={item.key} editing={editing} />
        ) : (
          <FallbackTile app={app} width={width} height={height} />
        )}
      </div>
    </div>
  )
})
