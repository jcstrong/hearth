import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { t, useLocale } from '../i18n'
import { api } from '../lib/api'
import type { DndState } from '../lib/types'
import { toastError } from '../panels/revert'
import { showToast } from '../state/store'
import { DND_MAX_WINDOWS, dndShape, toWindows } from './dnd'
import { MoonIcon, TrashIcon } from './icons'
import { dndSilencedCount, dndStep, minuteOf, withWindows, windowAt } from './notify'
import { Footnote, Lead, LeadRight, SectionHead, Toggle } from './parts'

/** What stands in for the settings until the server answered, and when it could not be asked. */
const UNSET: DndState = { enabled: false, start: '', end: '' }

type Field = 'start' | 'end'

/**
 * 免打扰. The server answers with one window or with several, and gets back
 * the shape it gave; the button that adds a window and the ones to delete
 * only exist where the server keeps several. The switch stands at the right
 * end of the title row, with the button that adds a window just before it,
 * as the Web Push block draws「此设备」. Every change is saved as soon as it
 * is complete: the switch at once, a time once its field is left, a deleted
 * window at once, a window added once both of its times are in. What
 * cannot be saved is said under the windows, and not sent.
 */
export function DndSection({ now }: { now: number }) {
  // What is on screen; after a save it is what the server answered.
  const [dnd, setDnd] = useState<DndState | null>(null)
  // What the server holds (its last answer), and what was last asked of it, confirmed or still on its way.
  const saved = useRef<DndState>(UNSET)
  const sent = useRef<DndState>(UNSET)
  const [problem, setProblem] = useState<string | null>(null)
  const startInputs = useRef<(HTMLInputElement | null)[]>([])
  const focusStart = useRef<number | null>(null)
  // Saves wait for one another, so two edits in quick succession land in the order they were made.
  const queue = useRef<Promise<void>>(Promise.resolve())
  // How many saves were asked for; only the newest one moves the screen.
  const saves = useRef(0)

  useEffect(() => {
    let alive = true
    api.dnd().then(
      (d) => {
        if (!alive) return
        saved.current = d
        sent.current = d
        setDnd(d)
      },
      (e) => {
        if (!alive) return
        saved.current = UNSET
        sent.current = UNSET
        setDnd(UNSET)
        toastError(e)
      },
    )
    return () => {
      alive = false
    }
  }, [])

  // A window that was just added, or the one left after another was deleted, gets the focus.
  useEffect(() => {
    const i = focusStart.current
    if (i === null) return
    focusStart.current = null
    startInputs.current[i]?.focus({ preventScroll: true })
  }, [dnd])

  /**
   * Saves `next`; true when it went out, or is already on its way. A list that
   * cannot be saved is only said: the line under the windows. An older save
   * that comes back does not move the screen over a newer one.
   */
  const save = (next: DndState): boolean => {
    const step = dndStep(next, sent.current)
    if (step !== 'save') {
      setProblem(typeof step === 'string' ? null : step.problem)
      return typeof step === 'string'
    }
    setProblem(null)
    sent.current = next
    const mine = ++saves.current
    queue.current = queue.current.then(async () => {
      try {
        const res = await api.setDnd(next)
        saved.current = res
        if (mine === saves.current) setDnd(res)
        showToast(t('common.saved'))
      } catch (e) {
        // What is on screen is what the server holds: the change that did not land is taken back.
        if (mine === saves.current) {
          sent.current = saved.current
          setDnd(saved.current)
        }
        toastError(e)
      }
    })
    return true
  }

  /** Saves a window whose time was just changed, unless it is still being filled in. */
  const saveOnceComplete = (next: DndState, i: number): void => {
    if (dndStep(next, sent.current, i) !== 'unfinished') save(next)
  }

  const toggle = (): void => {
    if (!dnd) return
    const next = withWindows(dnd, !dnd.enabled, toWindows(dnd))
    // A switch that cannot be saved does not move; the line under the windows says why.
    if (save(next)) setDnd(next)
  }

  const setWindow = (i: number, field: Field, value: string): void => {
    setDnd((d) => (d ? withWindows(d, d.enabled, toWindows(d).map((w, k) => (k === i ? { ...w, [field]: value } : w))) : d))
  }

  /** A time is saved once its field is left; a window still being filled in waits until it is complete. */
  const leaveField = (i: number): void => {
    if (dnd) saveOnceComplete(dnd, i)
  }

  /** Enter saves the time that was just typed, even while the field keeps the focus. */
  const pressEnter = (event: KeyboardEvent<HTMLInputElement>, i: number, field: Field): void => {
    if (event.key !== 'Enter' || !dnd) return
    const next = withWindows(dnd, dnd.enabled, toWindows(dnd).map((w, k) => (k === i ? { ...w, [field]: event.currentTarget.value } : w)))
    setDnd(next)
    saveOnceComplete(next, i)
  }

  const removeWindow = (i: number): void => {
    if (!dnd) return
    const windows = toWindows(dnd)
    if (windows.length <= 1) return
    const next = withWindows(dnd, dnd.enabled, windows.filter((_, k) => k !== i))
    if (!save(next)) return
    // The button that was pressed is gone; the window that took its place gets the focus.
    focusStart.current = Math.min(i, windows.length - 2)
    setDnd(next)
  }

  /** Adds a window with no times yet. It is saved once both are in. */
  const addWindow = (): void => {
    if (!dnd) return
    const windows = toWindows(dnd)
    if (windows.length >= DND_MAX_WINDOWS) return
    focusStart.current = windows.length
    setDnd(withWindows(dnd, dnd.enabled, [...windows, { start: '', end: '' }]))
  }

  useLocale()
  if (!dnd) return null
  const windows = toWindows(dnd)
  const multi = dndShape(dnd) === 'multi'
  const current = windowAt(dnd, minuteOf(new Date(now)))
  const silenced = dndSilencedCount(dnd)
  const timeLabel = (i: number, field: Field): string =>
    multi
      ? t('dnd.multiLabel', { index: i + 1, field: field === 'start' ? t('dnd.start') : t('dnd.end') })
      : t('dnd.singleLabel', { field: field === 'start' ? t('dnd.start') : t('dnd.end') })
  // Whether the windows stand on screen: while switched off they do not, as long as nothing keeps the switch from being turned on.
  const windowsShown = dnd.enabled || problem !== null

  return (
    <section className="st-sec">
      <SectionHead title={t('dnd.title')} meta={current ? t('dnd.active') : undefined} />
      <div className="st-card">
        <Lead
          icon={<MoonIcon />}
          title={t('dnd.title')}
          pill={silenced > 0 ? <span className="st-pill">{t('dnd.silencedPill', { count: silenced })}</span> : undefined}
          desc={t('dnd.desc')}
          end
          right={
            <LeadRight>
              {/* Where the server keeps several. Not offered while the windows are hidden, since one added then could not be filled in; it keeps its place, so that turning the switch does not move it to another line. */}
              {multi && (
                <button
                  type="button"
                  className="btn sm nv-add"
                  aria-hidden={!windowsShown || undefined}
                  disabled={!windowsShown || windows.length >= DND_MAX_WINDOWS}
                  onClick={addWindow}
                >
                  {t('dnd.addWindow')}
                </button>
              )}
              <Toggle on={dnd.enabled} label={t('dnd.title')} onToggle={toggle} />
            </LeadRight>
          }
        />
        {/* The windows also stand there while switched off, as long as something keeps the switch from being turned on: they are what has to be fixed. */}
        {windowsShown && (
          <div className="st-sub">
            <div className={multi ? 'st-times nv-times' : 'st-times'}>
              {windows.map((w, i) => (
                <div className="st-win" key={i}>
                  <span>{t('dnd.from')}</span>
                  <input
                    ref={(el) => {
                      startInputs.current[i] = el
                    }}
                    type="time"
                    className="st-inp tin"
                    aria-label={timeLabel(i, 'start')}
                    value={w.start}
                    onChange={(e) => setWindow(i, 'start', e.target.value)}
                    onBlur={() => leaveField(i)}
                    onKeyDown={(e) => pressEnter(e, i, 'start')}
                  />
                  <span>{t('dnd.to')}</span>
                  <input
                    type="time"
                    className="st-inp tin"
                    aria-label={timeLabel(i, 'end')}
                    value={w.end}
                    onChange={(e) => setWindow(i, 'end', e.target.value)}
                    onBlur={() => leaveField(i)}
                    onKeyDown={(e) => pressEnter(e, i, 'end')}
                  />
                  {multi && (
                    <button
                      type="button"
                      className="st-ibtn"
                      aria-label={t('dnd.removeWindow', { index: i + 1 })}
                      disabled={windows.length <= 1}
                      onClick={() => removeWindow(i)}
                    >
                      <TrashIcon />
                    </button>
                  )}
                </div>
              ))}
            </div>
            {problem && (
              <div className="st-fe nv-fe" role="alert">
                {problem}
              </div>
            )}
            {current && (
              <div className="st-now">
                <MoonIcon />
                <span>{t('dnd.nowActive', { end: current.end })}</span>
              </div>
            )}
          </div>
        )}
      </div>
      <Footnote>{t('dnd.footnote')}</Footnote>
    </section>
  )
}
