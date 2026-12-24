import { Component, useState, type ErrorInfo, type ReactNode } from 'react'
import { t, useLocale } from '../i18n'
import type { HomeApp, LayoutItem } from '../lib/types'
import { revertAndRefresh, toastError } from '../panels/revert'
import { openSettings, setUI, useStore } from '../state/store'
import { FallbackTile } from './FallbackTile'
import { changeToRollBack, drawableApp } from './tileFallback'

/**
 * Keeps what happens to one block of the board inside that block.
 *
 * A block whose card throws while it is drawn — a declaration of a shape
 * nobody planned for, an app row that is not what it should be — shows its
 * placeholder, as a size without a widget does, with the way back: taking
 * the app's latest change back, or opening the app's page. React unmounts
 * everything above a throw that nothing catches; on 2026-11-28 one
 * declaration with no sizes took the whole home screen with it.
 *
 * The block is drawn again once what its card reads of the app has changed
 * (tileResetKey): an agent fixing the declaration, a change reverted.
 */
export class TileBoundary extends Component<TileBoundaryProps, { failed: Error | null }> {
  state = { failed: null }

  static getDerivedStateFromError(error: unknown): { failed: Error } {
    return { failed: error instanceof Error ? error : new Error(String(error)) }
  }

  componentDidCatch(error: Error, info: ErrorInfo): void {
    console.error(`hearth: the card of ${this.props.app?.id ?? this.props.item.key} could not be drawn`, error, info.componentStack)
  }

  componentDidUpdate(prev: TileBoundaryProps): void {
    if (this.state.failed !== null && prev.resetKey !== this.props.resetKey) this.setState({ failed: null })
  }

  render(): ReactNode {
    if (this.state.failed === null) return this.props.children
    return <BrokenTile app={this.props.app} item={this.props.item} left={this.props.left} top={this.props.top} width={this.props.width} height={this.props.height} error={this.state.failed} />
  }
}

export interface TileBoundaryProps {
  item: LayoutItem
  /** Undefined when the layout names an app that is not loaded. */
  app: HomeApp | undefined
  /** What the card reads of the app (tileResetKey); a change of it has the block drawn again. */
  resetKey: string
  /** Pixel rectangle on the board, as the block's own. */
  left: number
  top: number
  width: number
  height: number
  children: ReactNode
}

/** The placeholder of a block whose card could not be drawn: the app as it can still be shown, and the way back. */
function BrokenTile({ app, item, left, top, width, height, error }: Omit<TileBoundaryProps, 'resetKey' | 'children'> & { error: Error }) {
  useLocale()
  const id = app?.id
  const change = useStore((s) => (id === undefined ? undefined : changeToRollBack(s.changes, id)))
  const [busy, setBusy] = useState(false)
  // Drawn from whatever is left of the app: the data that broke the card may be the name or the icon.
  const shown = drawableApp(app, item.key)
  const why = t('tile.brokenWhy', { error: error.message })
  const rollback = (): void => {
    if (change === undefined || busy) return
    setBusy(true)
    revertAndRefresh(change.id, false)
      .catch(toastError)
      .finally(() => setBusy(false))
  }
  return (
    <div className="slot is-broken" data-key={item.key} style={{ transform: `translate(${left}px, ${top}px)`, width, height }}>
      <div
        className="t fb broken"
        role="button"
        tabIndex={0}
        aria-label={t('tile.brokenAria', { name: shown.name })}
        title={id === undefined ? why : t('tile.brokenFixHint', { why })}
        onClick={() => {
          if (id !== undefined) openSettings({ page: 'app', appId: id }, { key: item.key })
        }}
        onFocus={() => setUI({ focusKey: item.key })}
      >
        <FallbackTile app={shown} width={width} height={height} />
        {change !== undefined && (
          <button
            type="button"
            className="fb-fix"
            disabled={busy}
            title={t('tile.rollbackTitle', { summary: change.summary })}
            onClick={(e) => {
              e.stopPropagation()
              rollback()
            }}
          >
            {t('tile.rollback')}
          </button>
        )}
      </div>
    </div>
  )
}
