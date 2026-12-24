import { useEffect, useRef, useState } from 'react'
import { t, useLocale } from '../i18n'
import { ApiError } from '../lib/api'
import { getState, onServerEvent, setUI, showToast, toHerr } from '../state/store'
import { BANNER_MS, laterChangesOnTarget, mergeIntoGroup, planRevertAll, type BannerGroup } from './banner'
import { kindLabel } from './format'
import { errorLine, revertAndRefresh } from './revert'
import './panels.css'

type Ask = { what: 'one'; count: number } | { what: 'all'; count: number }

/**
 * The bar at the top that tells the user an agent changed the home screen
 * (visual direction §10.4). Changes by one agent less than two minutes apart
 * are one bar ("N 处修改 · 全部还原"). It goes away after 15 s, which stops
 * counting while the pointer or the focus is on it. "还原" undoes the change
 * (asking first when later changes would be swept along), "查看" opens the
 * change log.
 */
export function ChangeBanner() {
  const [group, setGroup] = useState<BannerGroup | null>(null)
  const groupRef = useRef<BannerGroup | null>(null)
  const [shown, setShown] = useState(false)
  const [stamp, setStamp] = useState(0) // bumps with every change that arrives; restarts the 15 s
  const [paused, setPaused] = useState(false)
  useLocale()
  const [ask, setAsk] = useState<Ask | null>(null)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  useEffect(
    () =>
      onServerEvent((e) => {
        if (e.type !== 'change.recorded') return
        const next = mergeIntoGroup(groupRef.current, e.data)
        if (next === groupRef.current) return
        groupRef.current = next
        setGroup(next)
        setShown(true)
        setStamp((n) => n + 1)
        setAsk(null)
        setProblem(null)
      }),
    [],
  )

  // The 15 s clock. The time left survives pauses; a new change resets it.
  const left = useRef(BANNER_MS)
  useEffect(() => {
    left.current = BANNER_MS
  }, [stamp])
  const holding = paused || ask !== null || busy
  useEffect(() => {
    if (!shown || holding) return
    const started = Date.now()
    const timer = window.setTimeout(() => setShown(false), left.current)
    return () => {
      window.clearTimeout(timer)
      left.current = Math.max(0, left.current - (Date.now() - started))
    }
  }, [shown, holding, stamp])

  if (!shown || !group) return null
  const list = group.changes
  const single = list.length === 1
  const first = list[0]

  const finish = (message: string) => {
    setShown(false)
    setAsk(null)
    setProblem(null)
    showToast(message)
  }

  const revertOne = async (cascade: boolean) => {
    setBusy(true)
    try {
      await revertAndRefresh(first.id, cascade)
      finish(t('banner.reverted'))
    } catch (e) {
      const h = toHerr(e)
      if (h.code === 'revert_conflict' && !cascade) {
        setAsk({ what: 'one', count: laterChangesOnTarget(getState().changes, first) })
      } else {
        setAsk(null)
        setProblem(errorLine(e))
      }
    } finally {
      setBusy(false)
    }
  }

  const revertAll = async (confirmed: boolean) => {
    const plan = planRevertAll(list, getState().changes)
    if (plan.ids.length === 0) return finish(t('banner.alreadyReverted'))
    if (plan.foreign > 0 && !confirmed) {
      setAsk({ what: 'all', count: plan.foreign })
      return
    }
    setBusy(true)
    try {
      for (const id of plan.ids) {
        try {
          await revertAndRefresh(id, true)
        } catch (e) {
          if (!(e instanceof ApiError && e.code === 'already_reverted')) throw e
        }
      }
      finish(t('banner.revertedAll'))
    } catch (e) {
      setAsk(null)
      setProblem(errorLine(e))
    } finally {
      setBusy(false)
    }
  }

  const confirmText =
    ask === null
      ? ''
      : ask.what === 'one'
        ? ask.count > 0
          ? t('banner.confirmOneCount', { count: ask.count })
          : t('banner.confirmOne')
        : t('banner.confirmAll', { count: ask.count })

  return (
    <div
      className="bn"
      role="status"
      aria-live="polite"
      onPointerEnter={() => setPaused(true)}
      onPointerLeave={() => setPaused(false)}
      onFocus={() => setPaused(true)}
      onBlur={() => setPaused(false)}
    >
      <span className="bn-text">
        {single ? (
          <>
            <b>{group.agent}</b> {t('banner.agentChangedKind', { kind: kindLabel(first.kind), summary: first.summary })}
          </>
        ) : (
          <>
            <b>{group.agent}</b> {t('banner.agentChangedCount', { count: list.length })}
          </>
        )}
      </span>
      {ask ? (
        <>
          <span className="bn-ask">{confirmText}</span>
          <button type="button" className="bn-act" disabled={busy} onClick={() => void (ask.what === 'one' ? revertOne(true) : revertAll(true))}>
            {t('banner.confirm')}
          </button>
          <span className="bn-sep">·</span>
          <button type="button" className="bn-act" disabled={busy} onClick={() => setAsk(null)}>
            {t('common.cancel')}
          </button>
        </>
      ) : (
        <>
          <span className="bn-sep">·</span>
          <button type="button" className="bn-act" disabled={busy} onClick={() => void (single ? revertOne(false) : revertAll(false))}>
            {single ? t('banner.revert') : t('banner.revertAll')}
          </button>
          <span className="bn-sep">·</span>
          <button
            type="button"
            className="bn-act"
            onClick={() => {
              setUI({ panel: 'snapshots' })
              setShown(false)
            }}
          >
            {t('banner.view')}
          </button>
        </>
      )}
      {problem && <span className="bn-problem">{problem}</span>}
    </div>
  )
}
