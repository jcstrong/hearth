import { Fragment, useEffect, useReducer, useState, type FormEvent, type ReactNode } from 'react'
import { t, useLocale } from '../i18n'
import { api } from '../lib/api'
import type { DeliveryResult, PushInfo, PushSubscriptionInfo } from '../lib/types'
import { toastError } from '../panels/revert'
import {
  FOLDED,
  clientLabel,
  deviceName,
  deviceState,
  formatPushError,
  homeScreenDevice,
  otherDevices,
  ownSubscription,
  permissionStep,
  pushBlocker,
  pushFootnote,
  subscriptionMeta,
  subscriptionStatus,
  staleSubscription,
  validName,
  type DeviceState,
} from '../notify/push'
import { pushClient, rememberOwnId, savedOwnId, type BrowserSubscription } from '../notify/pushWeb'
import { openSettings, showToast } from '../state/store'
import './push.css'

// ---- icons, as in the settings sample ----

function Svg({ children }: { children: ReactNode }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {children}
    </svg>
  )
}
const PushIcon = (): ReactNode => (
  <Svg>
    <path d="M7 16.5V12a5 5 0 0 1 10 0v4.5l1.3 1.7H5.7z" />
    <path d="M10.3 20.2a1.8 1.8 0 0 0 3.4 0" />
    <path d="M4.9 6.8a9.4 9.4 0 0 1 2.2-2.5" />
    <path d="M19.1 6.8a9.4 9.4 0 0 0-2.2-2.5" />
  </Svg>
)
const WarnIcon = (): ReactNode => (
  <Svg>
    <circle cx="12" cy="12" r="8.5" />
    <path d="M12 7.8v5" />
    <path d="M12 16.3h.01" />
  </Svg>
)
const HelpIcon = (): ReactNode => (
  <Svg>
    <circle cx="12" cy="12" r="8.5" />
    <path d="M10.3 9.7a2.5 2.5 0 1 1 3.4 2.6c-.7.35-1.1.85-1.1 1.6v.3" />
    <path d="M12.6 16.6h.01" />
  </Svg>
)
const ShareIcon = (): ReactNode => (
  <Svg>
    <path d="M12 3.8v10.7" />
    <path d="m8.6 7.2 3.4-3.4 3.4 3.4" />
    <path d="M7 10.5H6a2 2 0 0 0-2 2V18a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-5.5a2 2 0 0 0-2-2h-1" />
  </Svg>
)
const PlusIcon = (): ReactNode => (
  <Svg>
    <path d="M12 5.5v13M5.5 12h13" />
  </Svg>
)
const HomeIcon = (): ReactNode => (
  <Svg>
    <path d="M3.5 10.2 12 3.5l8.5 6.7V19.5a1.5 1.5 0 0 1-1.5 1.5H5a1.5 1.5 0 0 1-1.5-1.5z" />
  </Svg>
)
const MoreIcon = (): ReactNode => (
  <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
    <circle cx="6" cy="12" r="1.6" />
    <circle cx="12" cy="12" r="1.6" />
    <circle cx="18" cy="12" r="1.6" />
  </svg>
)

function Toggle({ on, disabled, onToggle }: { on: boolean; disabled: boolean; onToggle: () => void }) {
  return <button type="button" className="wp-tgl" role="switch" aria-checked={on} aria-label={t('pushSec.toggleAria')} disabled={disabled} onClick={onToggle} />
}

/** What became of a test push: the first failure, or that it went out. */
function reportTest(results: DeliveryResult[], sent: string): boolean {
  const failed = results.find((d) => d.status !== 'ok')
  if (failed) {
    const raw = failed.error ?? ''
    const formatted = formatPushError(raw)
    showToast(t('pushSec.sendFailed', { msg: formatted }), {
      copyable: true,
      copyText: raw && raw !== formatted ? t('pushSec.sendFailedRaw', { msg: formatted, raw }) : undefined,
    })
  } else {
    showToast(sent)
  }
  return !failed
}

/**
 * The Web Push block of the notification settings: the switch of this device,
 * and below it every other device. It only shows where a browser can be
 * reached over HTTPS, since no browser subscribes otherwise (there Bark is
 * the way); what keeps this browser from subscribing is said in the card.
 */
export function PushSection() {
  useLocale()
  const client = pushClient()
  const [info, setInfo] = useState<PushInfo | null>(null)
  // The subscription this browser holds; the list never says, so it is asked for.
  const [held, setHeld] = useState<BrowserSubscription | null>(null)
  const [guide, setGuide] = useState(false)
  const [help, setHelp] = useState(false)
  const [openId, setOpenId] = useState<string | null>(null)
  const [renaming, setRenaming] = useState<string | null>(null)
  const [name, setName] = useState('')
  const [nameErr, setNameErr] = useState(false)
  const [tested, setTested] = useState(false)
  const [busy, setBusy] = useState(false)
  // The permission is read at render time; this asks for a render once it was decided.
  const [, decided] = useReducer((n: number) => n + 1, 0)

  useEffect(() => {
    if (!window.isSecureContext) return
    let alive = true
    api.pushInfo().then(
      (v) => {
        if (alive) setInfo(v)
      },
      (e) => {
        if (alive) toastError(e)
      },
    )
    client.current().then(
      (s) => {
        if (alive) setHeld(s)
      },
      () => undefined, // a browser that cannot say leaves the block as it is
    )
    return () => {
      alive = false
    }
  }, [client])

  const blocker = pushBlocker(client.env())
  // Over plain HTTP there is no entry at all.
  if (!info || blocker === 'http') return null

  const hints = { userAgent: navigator.userAgent, touchPoints: navigator.maxTouchPoints }
  const own = ownSubscription(info.subscriptions, { id: savedOwnId(), endpoint: held?.endpoint ?? null })
  const state: DeviceState = deviceState(blocker, own, info.subscriptions.length > 0)
  const others = otherDevices(info.subscriptions, own)
  const folded = state === 'ios' || state === 'denied' ? FOLDED[state] : undefined
  const appleDevice = homeScreenDevice(hints)
  const step = permissionStep(hints)
  const now = Date.now()

  const toggle = async (): Promise<void> => {
    if (state === 'on') {
      setBusy(true)
      try {
        if (held) await client.unsubscribe(held)
        if (own) await api.removePush(own.id)
        // The browser's subscription and the list change together: one without
        // the other would show this device as another one for a moment.
        const next = await api.pushInfo()
        rememberOwnId(null)
        setHeld(null)
        setTested(false)
        setInfo(next)
        showToast(t('pushSec.disabled'))
      } catch (e) {
        toastError(e)
      } finally {
        setBusy(false)
      }
      return
    }
    if (blocker) {
      // It cannot be turned on from here: say why, and unfold the guide when there is one.
      if (folded) setHelp(true)
      showToast(folded ? folded.why : t('pushSec.followGuide'))
      return
    }
    if (client.env().permission === 'default') showToast(t('pushSec.promptHint'))
    setBusy(true)
    try {
      // The key is fetched again here: a page that was left open while the
      // server made a new key would subscribe with the old one, and the push
      // service would refuse every push that followed.
      const fresh = await api.pushInfo()
      if (held && staleSubscription(held, info.public_key, fresh.public_key)) {
        // The subscription the browser holds was made with a key the server
        // no longer has: it is dropped, and its row with it.
        await client.unsubscribe(held)
        if (own) await api.removePush(own.id)
        setHeld(null)
      }
      const sub = await client.subscribe(fresh.public_key)
      decided()
      if (!sub) return
      const next = await api.savePush({
        endpoint: sub.endpoint,
        keys: sub.keys,
        name: deviceName(hints),
        client: clientLabel(hints),
        user_agent: navigator.userAgent,
      })
      rememberOwnId(ownSubscription(next.subscriptions, { id: null, endpoint: sub.endpoint })?.id ?? null)
      setHeld(sub)
      setInfo(next)
      showToast(t('pushSec.enabled'))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }

  const selfTest = async (): Promise<void> => {
    if (!own) return
    setBusy(true)
    try {
      const sent = reportTest(await api.testPush(own.id), t('pushSec.selfTested'))
      setInfo(await api.pushInfo())
      if (sent) setTested(true)
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }

  const testDevice = async (s: PushSubscriptionInfo): Promise<void> => {
    setBusy(true)
    try {
      reportTest(await api.testPush(s.id), t('pushSec.deviceTested', { name: s.name }))
      setInfo(await api.pushInfo())
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }

  const unsubscribeDevice = async (s: PushSubscriptionInfo): Promise<void> => {
    setBusy(true)
    try {
      await api.removePush(s.id)
      setOpenId(null)
      setInfo(await api.pushInfo())
      showToast(t('pushSec.unsubscribed', { name: s.name }))
    } catch (e) {
      toastError(e)
    } finally {
      setBusy(false)
    }
  }

  const saveName = (event: FormEvent): void => {
    event.preventDefault()
    if (!renaming) return
    const valid = validName(name)
    if (!valid) {
      setNameErr(true)
      return
    }
    const id = renaming
    setRenaming(null)
    void api
      .savePush({ id, name: valid })
      .then(setInfo)
      .catch(toastError)
  }

  return (
    <>
      <div className="wp-card">
        <div className="wp-lead">
          <span className="wp-ic">
            <PushIcon />
          </span>
          <div className="wp-tx">
            <div className="wp-tt">
              <span className="wp-nm">Web Push</span>
              <span className="wp-pill">{t('pushSec.defaultBadge')}</span>
            </div>
            <div className="wp-ds">{t('pushSec.desc')}</div>
          </div>
          <button
            type="button"
            className="wp-ibtn help"
            aria-label={t('pushSec.reqsAria')}
            aria-expanded={guide}
            onClick={() => setGuide((v) => !v)}
          >
            <HelpIcon />
          </button>
        </div>
        {guide && (
          <div className="wp-guide wp-info">
            <div className="wp-g1">
              <HelpIcon />
              <span>{t('pushSec.reqsTitle')}</span>
            </div>
            <ul>
              <li>
                <b>{t('pushSec.reqSecureTitle')}</b>
                <span>{t('pushSec.reqSecureDesc')}</span>
              </li>
              <li>
                <b>{t('pushSec.reqDeviceTitle')}</b>
                <span>{t('pushSec.reqDeviceDesc')}</span>
              </li>
              <li>
                <b>{t('pushSec.reqNetTitle')}</b>
                <span>
                  {t('pushSec.reqNetDesc')}
                  <div className="ps-help-act">
                    <button type="button" className="btn sm" onClick={() => openSettings({ page: 'diagnostics' })}>
                      {t('pushSec.probeNetBtn')}
                    </button>
                  </div>
                </span>
              </li>
            </ul>
          </div>
        )}
        {state === 'unsupported' && (
          <div className="wp-guide">
            <div className="wp-g1">
              <WarnIcon />
              <span>{t('pushSec.unsupportedTitle')}</span>
            </div>
            <div className="wp-g2">{t('pushSec.unsupportedDesc')}</div>
          </div>
        )}
        <div className="wp-dev">
          <div className="wp-tx">
            <div className="wp-tt">
              <span className="wp-nm">{t('pushSec.thisDevice')}</span>
            </div>
            <div className="wp-ds">{deviceName(hints)}</div>
          </div>
          {folded ? (
            <div className="wp-rt gap8">
              <span className="wp-st">{folded.label}</span>
              <button type="button" className="wp-ibtn help" aria-label={t('pushSec.howToEnable')} aria-expanded={help} onClick={() => setHelp((v) => !v)}>
                <HelpIcon />
              </button>
              <Toggle on={false} disabled={busy} onToggle={() => void toggle()} />
            </div>
          ) : state === 'on' ? (
            <div className="wp-rt gap8">
              {tested && <span className="wp-st">{t('pushSec.justDelivered')}</span>}
              <button type="button" className="btn sm" disabled={busy || !own} onClick={() => void selfTest()}>
                {t('bark.sendTest')}
              </button>
              <Toggle on disabled={busy} onToggle={() => void toggle()} />
            </div>
          ) : (
            <Toggle on={false} disabled={busy} onToggle={() => void toggle()} />
          )}
        </div>
        {state === 'denied' && help && (
          <div className="wp-guide">
            <div className="wp-g1">
              <WarnIcon />
              <span>{t('pushSec.deniedTitle')}</span>
            </div>
            <div className="wp-g2">{t('pushSec.deniedDesc')}</div>
            <ul>
              <li>
                <b>{step.where}</b>
                <span>{step.how}</span>
              </li>
            </ul>
          </div>
        )}
        {state === 'ios' && help && (
          <div className="wp-guide">
            <div className="wp-g1">
              <WarnIcon />
              <span>{t('pushSec.iosTitle', { device: appleDevice })}</span>
            </div>
            <div className="wp-steps">
              <div className="wp-step">
                <div className="n">
                  <i>1</i>
                  <ShareIcon />
                </div>
                {appleDevice === 'iPad' ? t('pushSec.iosStep1Ipad') : t('pushSec.iosStep1Iphone')}
              </div>
              <div className="wp-step">
                <div className="n">
                  <i>2</i>
                  <PlusIcon />
                </div>
                {t('pushSec.iosStep2')}
              </div>
              <div className="wp-step">
                <div className="n">
                  <i>3</i>
                  <HomeIcon />
                </div>
                {t('pushSec.iosStep3')}
              </div>
            </div>
            <div className="wp-g2 spaced">{t('pushSec.iosAfter')}</div>
          </div>
        )}
        {others.map((s) => {
          const status = subscriptionStatus(s, now)
          const meta = subscriptionMeta(s)
          const open = openId === s.id
          return (
            <Fragment key={s.id}>
              <div className="wp-dev">
                <div className="wp-tx">
                  <div className="wp-tt">
                    <span className="wp-nm">{s.name}</span>
                  </div>
                  {meta && <div className="wp-ds">{meta}</div>}
                </div>
                <div className="wp-rt">
                  <span className={status.bad ? 'wp-st bad' : 'wp-st'}>{status.text}</span>
                  <button
                    type="button"
                    className="wp-ibtn"
                    aria-label={t('bark.moreActions')}
                    aria-expanded={open}
                    onClick={() => {
                      setOpenId(open ? null : s.id)
                      setRenaming(null)
                    }}
                  >
                    <MoreIcon />
                  </button>
                </div>
              </div>
              {open &&
                (renaming === s.id ? (
                  <form className="wp-dev-act" onSubmit={saveName}>
                    <input
                      className="in wp-rn"
                      value={name}
                      aria-label={t('pushSec.deviceNameAria')}
                      aria-invalid={nameErr || undefined}
                      autoFocus
                      onFocus={(e) => e.target.select()}
                      onChange={(e) => {
                        setName(e.target.value)
                        setNameErr(false)
                      }}
                    />
                    <button type="submit" className="btn sm pri">
                      {t('common.save')}
                    </button>
                    <button type="button" className="btn sm" onClick={() => setRenaming(null)}>
                      {t('common.cancel')}
                    </button>
                    {nameErr && <span className="fe">{t('pushSec.nameLenErr')}</span>}
                  </form>
                ) : (
                  <div className="wp-dev-act">
                    <button
                      type="button"
                      className="btn sm"
                      onClick={() => {
                        setRenaming(s.id)
                        setName(s.name)
                        setNameErr(false)
                      }}
                    >
                      {t('pushSec.rename')}
                    </button>
                    <button type="button" className="btn sm" disabled={busy} onClick={() => void testDevice(s)}>
                      {t('bark.sendTest')}
                    </button>
                    <button type="button" className="btn sm danger" disabled={busy} onClick={() => void unsubscribeDevice(s)}>
                      {t('pushSec.unsubscribe')}
                    </button>
                  </div>
                ))}
            </Fragment>
          )
        })}
      </div>
      <p className="wp-fn">{pushFootnote(state)}</p>
    </>
  )
}
