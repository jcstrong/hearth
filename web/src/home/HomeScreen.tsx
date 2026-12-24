import { useEffect, useMemo, useRef, type CSSProperties } from 'react'
import { t, useLocale } from '../i18n'
import { TOPBAR_BLOCK, TOOLBAR_BLOCK, boardMetrics, chooseLayout, horizontalMinHeight, maxPinnedRow } from '../grid/metrics'
import { switchLayoutWhileEditing } from '../edit/session'
import { loadLayout, showToast, useStore } from '../state/store'
import { Board } from './Board'
import { TOP_BLEED, useContentBox, useViewportHeight } from './geometry'
import { Topbar } from './Topbar'
import './home.css'

/**
 * The home screen in browsing and editing state. It decides which of the four
 * layouts applies — from what kind of screen this is and how it is held, and
 * on a desktop from the theme's flow, except that a window too short for the
 * horizontal flow falls back to vertical — and requests it; the board is sized
 * for the layout actually on screen so a switch never shows a layout with
 * another layout's measurements.
 *
 * The board is measured inside the box the home screen has left after the
 * safe areas, so on a phone the cut-out and the home indicator stay clear of
 * it. While editing, a flow change the user made in the appearance panel
 * switches at once (the draft is saved to its own layout first); a change
 * nobody asked for (a rotation, a resize) never happens under the draft.
 */
export function HomeScreen() {
  const boot = useStore((s) => s.boot)
  const flowSetting = useStore((s) => s.theme?.params.flow)
  const gapSetting = useStore((s) => s.theme?.params.gap ?? 12)
  const bandRowsSetting = useStore((s) => s.theme?.params.band_rows ?? 0)
  const layout = useStore((s) => s.layout)
  const layoutError = useStore((s) => s.layoutError)
  const editing = useStore((s) => s.edit !== null)
  const cls = useStore((s) => s.device.cls)
  const orientation = useStore((s) => s.device.orientation)
  const ref = useRef<HTMLElement>(null)
  const box = useContentBox(ref)
  const viewportHeight = useViewportHeight()

  // Whether the window is too short is decided on the viewport, never on the
  // home screen's own box: in the vertical flow that box is as tall as the
  // content, so reading it here would call the window tall again the moment
  // the vertical flow showed, and the two flows would swap for good.
  const { id: wantedId, forced } = chooseLayout(cls, orientation, flowSetting ?? 'horizontal', viewportHeight, gapSetting, bandRowsSetting)
  const layoutId = layout?.id
  const wantedRef = useRef(wantedId)
  wantedRef.current = wantedId

  useEffect(() => {
    if (boot !== 'ready' || !flowSetting || editing) return
    if (layoutId !== wantedId) void loadLayout(wantedId)
  }, [boot, flowSetting, editing, layoutId, wantedId])

  // The user asked for a flow that is not the one being edited: switch now
  // (the draft is saved to its own layout first). Only a desktop follows the
  // flow setting, so this is never entered on a tablet or a phone: there a
  // rotation only changes what is wanted, and the session stays on the layout
  // it edits until it ends. A height-forced vertical keeps
  // `layoutId === wantedId`, so it waits for the session to end too.
  useEffect(() => {
    const shownFlow = layout?.flow
    if (cls !== 'desktop' || boot !== 'ready' || !editing || !flowSetting || !shownFlow) return
    if (shownFlow === flowSetting || layoutId === wantedId) return
    void switchLayoutWhileEditing(() => wantedRef.current)
  }, [boot, cls, editing, flowSetting, layoutId, wantedId, layout?.flow])

  // Tell the user once per visit that the window is too short for the horizontal flow.
  const told = useRef(false)
  useEffect(() => {
    if (!forced || told.current) return
    told.current = true
    showToast(t('home.heightForced', { height: horizontalMinHeight(gapSetting, bandRowsSetting) }))
  }, [forced, gapSetting, bandRowsSetting])

  const shownId = layout?.id ?? wantedId
  // A phone held sideways has no top bar: while browsing the whole height is
  // the board's; while editing a thin strip with the edit buttons sits above it.
  const sideways = cls === 'phone' && shownId === 'phone-horizontal'
  const above = sideways ? (editing ? TOOLBAR_BLOCK : 0) : TOPBAR_BLOCK
  const pinnedMaxRow = useMemo(() => maxPinnedRow(layout?.items, cls === 'phone'), [layout?.items, cls])
  const metrics = useMemo(
    () =>
      boardMetrics({
        cls,
        id: shownId,
        vp: box,
        gap: gapSetting,
        bandRows: bandRowsSetting,
        minBandRows: pinnedMaxRow,
        frame: { top: above, bottom: 0 },
      }),
    [cls, shownId, box, gapSetting, bandRowsSetting, pinnedMaxRow, above],
  )

  useLocale()
  const style = { '--bleed': `${TOP_BLEED}px` } as CSSProperties
  if (boot !== 'ready' || !flowSetting) return <main ref={ref} className="home" aria-busy="true" style={style} />

  const failed = layoutError !== null && layoutId !== wantedId && !editing
  return (
    <main ref={ref} className="home" data-flow={metrics.flow} data-layout={shownId} style={style}>
      <Topbar metrics={metrics} sideways={sideways} />
      {failed ? (
        <div className="boot-error layout-error" role="alert">
          <h1>{t('home.layoutError')}</h1>
          <p>{layoutError.message}</p>
          {layoutError.fix_hint && <p>{layoutError.fix_hint}</p>}
          <button type="button" className="btn pri" onClick={() => void loadLayout(wantedId)}>
            {t('common.retry')}
          </button>
        </div>
      ) : (
        <Board metrics={metrics} lead={sideways && !editing ? metrics.padTop : metrics.boardLead} />
      )}
    </main>
  )
}
