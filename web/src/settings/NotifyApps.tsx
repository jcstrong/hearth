import { Fragment, useState } from 'react'
import { AppIcon } from '../icon/AppIcon'
import { api } from '../lib/api'
import type { HomeApp } from '../lib/types'
import { toastError } from '../panels/revert'
import { openSettings, refreshApps, showToast, useStore } from '../state/store'
import { muteChoice, muteUntil as muteUntilOf, type MuteChoice } from './appform'
import { ChevronIcon } from './icons'
import { MUTE_OPTIONS, appNotifyMeta, mutedCount, mutePill, partitionNotifyApps } from './notify'
import { Footnote, Lead, SectionHead } from './parts'

/**
 * 应用: every app that can send notifications, each with its mute and a
 * test. Apps with notify_note or recent notifications are grouped first under
 * 「已接入提醒」; the rest sit in a collapsible 「其他应用」 group.
 */
export function NotifyApps({ now }: { now: number }) {
  const apps = useStore((s) => s.apps)
  const [open, setOpen] = useState<string | null>(null)
  const [testing, setTesting] = useState<string | null>(null)
  const [showOthers, setShowOthers] = useState(false)
  const muted = mutedCount(apps, now)
  const { active, others } = partitionNotifyApps(apps)

  const mute = (app: HomeApp, choice: Exclude<MuteChoice, 'custom'>): void => {
    void api
      .muteApp(app.id, muteUntilOf(choice, Date.now()))
      .then(() => refreshApps())
      .catch(toastError)
  }

  const test = (app: HomeApp): void => {
    setTesting(app.id)
    void api
      .notifyTest(app.id)
      .then((res) => {
        const failed = res.deliveries.find((d) => d.status === 'failed')
        if (failed) showToast(`发送失败：${failed.error ?? ''}`)
        else showToast(`已发送到 ${res.deliveries.length} 台设备`)
      })
      .catch(toastError)
      .finally(() => setTesting(null))
  }

  const renderApp = (a: HomeApp) => {
    const isOpen = open === a.id
    const pill = mutePill(a.muted_until, now)
    const choice = muteChoice(a.muted_until, now)
    return (
      <Fragment key={a.id}>
        <Lead
          plain
          icon={
            <span className="ic s28">
              <AppIcon icon={a.icon} />
            </span>
          }
          title={a.name}
          pill={pill && <span className="st-pill">{pill}</span>}
          desc={appNotifyMeta(a, now)}
          onClick={() => setOpen(isOpen ? null : a.id)}
          open={isOpen}
        />
        {isOpen && (
          <div className="st-sub pad">
            <div className="st-ctl">
              <span className="st-lb">静音</span>
              <div className="pn-seg" role="radiogroup" aria-label="静音">
                {MUTE_OPTIONS.map((o) => (
                  <button key={o.choice} type="button" role="radio" aria-checked={choice === o.choice} onClick={() => mute(a, o.choice)}>
                    {o.label}
                  </button>
                ))}
              </div>
            </div>
            <div className="st-ctl">
              <button type="button" className="btn sm" disabled={testing === a.id} onClick={() => test(a)}>
                发送测试通知
              </button>
              <button type="button" className="btn sm" onClick={() => openSettings({ page: 'app', appId: a.id })}>
                打开应用设置
                <ChevronIcon />
              </button>
              <span className="st-hint">测试通知不受静音与免打扰影响</span>
            </div>
          </div>
        )}
      </Fragment>
    )
  }

  return (
    <section className="st-sec">
      <SectionHead title={active.length > 0 ? '已接入提醒' : '应用'} meta={muted > 0 ? `${muted} 个已静音` : undefined} />
      {apps.length === 0 ? (
        <p className="st-note">还没有应用。</p>
      ) : (
        <>
          {active.length > 0 && <div className="st-card">{active.map(renderApp)}</div>}
          {others.length > 0 && (
            <>
              {active.length > 0 ? (
                <div className="st-ctl">
                  <button type="button" className="btn sm" onClick={() => setShowOthers((v) => !v)}>
                    {showOthers ? `收起其他应用（${others.length}）` : `展开其他应用（${others.length}）`}
                  </button>
                </div>
              ) : null}
              {(active.length === 0 || showOthers) && <div className="st-card">{others.map(renderApp)}</div>}
            </>
          )}
        </>
      )}
      <Footnote>列出所有能发通知的应用。静音的应用不再推送，通知仍会记入通知中心。</Footnote>
    </section>
  )
}
