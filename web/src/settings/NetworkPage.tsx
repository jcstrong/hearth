import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { t, useLocale } from '../i18n'
import { AppIcon } from '../icon/AppIcon'
import { api } from '../lib/api'
import { copyText } from '../lib/clipboard'
import type { AppNetwork, AppSource, HerrError, NetworkState } from '../lib/types'
import { toastError } from '../panels/revert'
import { onServerEvent, refreshApps, showToast, toHerr, useStore } from '../state/store'
import {
  lanFootnote,
  appsFootnote,
  appsMeta,
  bannerOf,
  clockText,
  kindLabel,
  lanCell,
  lanHostOf,
  lanView,
  listenText,
  remoteCell,
  selfView,
  sortApps,
  tailnetGuide,
  tailnetLead,
  tailnetPill,
  tailnetUsable,
  type PageOrigin,
  type Pill,
} from './network'
import './network.css'

// How often the page reads the state again while it is open: as often as
// hearth serve reconciles the tailnet entries.
const RECHECK_MS = 60_000

// ---- icons, as in the settings sample ----

function Svg({ children }: { children: ReactNode }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {children}
    </svg>
  )
}
const NetIcon = (): ReactNode => (
  <Svg>
    <circle cx="12" cy="12" r="8.5" />
    <path d="M3.5 12h17" />
    <path d="M12 3.5c2.3 2.3 3.5 5.2 3.5 8.5s-1.2 6.2-3.5 8.5c-2.3-2.3-3.5-5.2-3.5-8.5S9.7 5.8 12 3.5z" />
  </Svg>
)
const LanIcon = (): ReactNode => (
  <Svg>
    <rect x="3" y="4.5" width="18" height="12" rx="1.8" />
    <path d="M8.5 20h7M12 16.5V20" />
  </Svg>
)
const WarnIcon = (): ReactNode => (
  <Svg>
    <circle cx="12" cy="12" r="8.5" />
    <path d="M12 7.8v5" />
    <path d="M12 16.3h.01" />
  </Svg>
)
const CopyIcon = (): ReactNode => (
  <Svg>
    <rect x="8.5" y="8.5" width="11" height="11" rx="2" />
    <path d="M15.5 8.5v-2a2 2 0 0 0-2-2h-8a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2" />
  </Svg>
)
const RefreshIcon = (): ReactNode => (
  <Svg>
    <path d="M19.5 12a7.5 7.5 0 1 1-2.2-5.3" />
    <path d="M19.5 4.5v4h-4" />
  </Svg>
)

function Badge({ pill }: { pill: Pill }) {
  return (
    <span className={`nw-pill ${pill.tone}`} title={pill.title}>
      {pill.label}
    </span>
  )
}

function CopyButton({ text, label, onCopy }: { text: string; label: string; onCopy: (text: string, label: string) => void }) {
  return (
    <button type="button" className="btn sm icon-only" aria-label={label} title={label} onClick={() => onCopy(text, label)}>
      <CopyIcon />
    </button>
  )
}

/** A command with a button that copies it. */
function Fix({ command, onCopy }: { command: string; onCopy: (text: string, label: string) => void }) {
  return (
    <div className="nw-fix">
      <code className="nw-code block">{command}</code>
      <button type="button" className="btn sm" onClick={() => onCopy(command, t('netPage.copyCmd'))}>
        <CopyIcon />
        {t('common.copy')}
      </button>
    </div>
  )
}

/** Where this page is open: the address bar. */
function pageOrigin(): PageOrigin {
  const { hostname, host, protocol } = window.location
  return { hostname, host, secure: protocol === 'https:' }
}

/** "链接 · 发现采纳" for a link, the kind for everything else. */
function kindText(app: AppNetwork, source: AppSource | undefined): string {
  if (app.kind !== 'link') return kindLabel(app)
  return source === 'discovered' ? t('netPage.kindDiscovered') : t('netPage.kindManual')
}

/**
 * 设置 › 网络与远程访问: how Tailscale is doing and what is on the tailnet,
 * Hearth's address on the LAN, and every app's access port. Two things that
 * do not depend on each other: the LAN works without Tailscale, and the page
 * says so where Tailscale is missing instead of calling it a problem. The
 * state is read when the page opens, whenever an app changes, and once a
 * minute; 「重新检查」 reads it now.
 */
export function NetworkPage() {
  const apps = useStore((s) => s.apps)
  const system = useStore((s) => s.system)
  const [net, setNet] = useState<NetworkState | null>(null)
  const [failure, setFailure] = useState<HerrError | null>(null)
  const [checking, setChecking] = useState(false)
  // The app (or Hearth itself) a request is running for.
  const [busy, setBusy] = useState<string | null>(null)

  // Reading the state changes nothing; a failure is shown on the page rather
  // than toasted, since the page is what cannot be shown.
  const load = useCallback(async (): Promise<void> => {
    try {
      setNet(await api.network())
      setFailure(null)
    } catch (e) {
      setFailure(toHerr(e))
    }
  }, [])

  useEffect(() => {
    void load()
    const off = onServerEvent((e) => {
      if (e.type === 'apps.changed') void load()
    })
    const timer = setInterval(() => void load(), RECHECK_MS)
    return () => {
      off()
      clearInterval(timer)
    }
  }, [load])

  const recheck = (): void => {
    if (checking) return
    setChecking(true)
    void load().finally(() => setChecking(false))
  }
  const copy = (text: string, label: string): void => {
    void copyText(text).then((ok) => showToast(ok ? t('netPage.copied', { label }) : t('menu.copyFailed')))
  }
  const exposeSelf = (): void => {
    if (busy) return
    setBusy('self')
    void api
      .exposeSelf()
      .then((next) => {
        setNet(next)
        showToast(next.hearth.remote_url ? t('netPage.reexposedSelf', { url: next.hearth.remote_url }) : t('netPage.selfWritten'))
      })
      .catch(toastError)
      .finally(() => setBusy(null))
  }
  const expose = (app: AppNetwork): void => {
    if (busy) return
    setBusy(app.id)
    void api
      .exposeApp(app.id)
      .then(async (res) => {
        await Promise.all([refreshApps(), load()])
        showToast(t('netPage.exposedApp', { name: app.name, url: res.remote_url ?? '' }))
      })
      .catch(toastError)
      .finally(() => setBusy(null))
  }
  const unexpose = (app: AppNetwork): void => {
    if (busy) return
    setBusy(app.id)
    void api
      .unexposeApp(app.id)
      .then(async () => {
        await Promise.all([refreshApps(), load()])
        showToast(t('netPage.unexposedApp', { name: app.name }))
      })
      .catch(toastError)
      .finally(() => setBusy(null))
  }

  useLocale()
  if (!net) {
    if (!failure) return <p className="st-note">{t('common.loading')}</p>
    return (
      <div className="nw">
        <div className="nw-banner" role="alert">
          <span className="nw-bdt">
            <span className="nw-dot bad" />
          </span>
          <div className="nw-tx">
            <div className="nw-tt">
              <span className="nw-nm">{t('netPage.readError')}</span>
            </div>
            <div className="nw-ds">{failure.message}</div>
          </div>
          <button type="button" className="btn sm" onClick={recheck}>
            {t('common.retry')}
          </button>
        </div>
      </div>
    )
  }

  // What the page shows, worked out from the state and where the page is open.
  const lan = lanView(net, pageOrigin(), system?.hostname ?? '')
  const host = lanHostOf(lan)
  const usable = tailnetUsable(net.tailscale)
  // Tailscale answers, with or without HTTPS: the rows are shown either way.
  const answers = usable || net.tailscale.state === 'no_https'
  const banner = bannerOf(net, lan)
  const pill = tailnetPill(net.tailscale.state)
  const lead = tailnetLead(net, net.tailscale.dns_name ?? '')
  const guide = tailnetGuide(net.tailscale)
  const self = selfView(net)
  const rows = sortApps(net.apps)
  const byId = new Map(apps.map((a) => [a.id, a]))
  const serve = net.serve
  const warnings = (net.warnings ?? []).filter((w) => w !== self.note)
  const tailnetFootnote = usable
    ? t('netPage.tailnetFootUsable')
    : guide
      ? guide.footnote
      : t('netPage.tailnetFootUnusable')

  return (
    <div className="nw">
      {banner && (
        <div className="nw-banner" role="status">
          <span className="nw-bdt">
            <span className={`nw-dot ${banner.tone}`} />
          </span>
          <div className="nw-tx">
            <div className="nw-tt">
              <span className="nw-nm">{banner.title}</span>
            </div>
            <div className="nw-ds">{banner.desc}</div>
          </div>
          {banner.action === 'recheck' && (
            <button type="button" className="btn sm" disabled={checking} onClick={recheck}>
              {t('netPage.recheck')}
            </button>
          )}
          {banner.action === 'copy-command' && (
            <button type="button" className="btn sm" onClick={() => copy(lan.command, t('netPage.startCmd'))}>
              {t('netPage.copyStartCmd')}
            </button>
          )}
          {banner.action === 'reexpose' && (
            <button type="button" className="btn sm pri" disabled={busy !== null} onClick={exposeSelf}>
              {t('netPage.reexpose')}
            </button>
          )}
        </div>
      )}

      <section className="nw-sec">
        <div className="nw-hd">
          <h3>{t('netPage.remoteTitle')}</h3>
          <div className="nw-rt">
            <span className="nw-meta">{t('netPage.checkedAt', { time: clockText(net.checked_at) })}</span>
            <button type="button" className="btn sm" disabled={checking} onClick={recheck}>
              <RefreshIcon />
              {checking ? t('diag.checking') : t('netPage.recheck')}
            </button>
          </div>
        </div>
        <div className="nw-card">
          <div className="nw-lead noact">
            <span className="nw-ic">
              <NetIcon />
            </span>
            <div className="nw-tx">
              <div className="nw-tt">
                <span className="nw-nm">{lead.title}</span>
                <Badge pill={pill} />
              </div>
              <div className="nw-ds">{lead.desc}</div>
            </div>
          </div>
          {answers && (
            <div className="nw-sub">
              <dl className="nw-kv">
                <dt>{t('netPage.httpsCert')}</dt>
                <dd>
                  {net.tailscale.https ? (
                    <Badge pill={{ label: t('netPage.httpsOk'), tone: 'ok' }} />
                  ) : (
                    <>
                      <Badge pill={{ label: t('netPage.httpsOff'), tone: 'warn' }} />
                      <div className="nw-ds">{t('netPage.httpsOffDesc')}</div>
                    </>
                  )}
                </dd>
                <dt>{t('netPage.remoteAddr')}</dt>
                <dd>
                  {!usable ? (
                    <span className="nw-st">{t('netPage.remoteAfterHttps')}</span>
                  ) : self.url && !self.pill ? (
                    <>
                      <div className="nw-vv">
                        <code className="nw-code">{self.url}</code>
                        <CopyButton text={self.url} label={t('netPage.copyRemote')} onCopy={copy} />
                      </div>
                      {self.manual && <div className="nw-ds">{self.note}</div>}
                    </>
                  ) : self.pill ? (
                    <>
                      <div className="nw-vv">
                        <Badge pill={self.pill} />
                        {self.action === 'reexpose' && (
                          <button type="button" className="btn sm pri" disabled={busy !== null} onClick={exposeSelf}>
                            {t('netPage.reexpose')}
                          </button>
                        )}
                      </div>
                      {self.note && <div className="nw-ds">{self.note}</div>}
                      {self.fix && <Fix command={self.fix} onCopy={copy} />}
                    </>
                  ) : (
                    <span className="nw-st">—</span>
                  )}
                </dd>
                {serve && (
                  <>
                    <dt>{t('netPage.serveEntries')}</dt>
                    <dd>
                      {t('netPage.serveSummary', { managed: serve.managed, others: serve.others })}
                      {serve.broken.length > 0 && <div className="nw-ds">{t('netPage.serveBroken', { broken: serve.broken.join(', ') })}</div>}
                    </dd>
                  </>
                )}
              </dl>
              {warnings.length > 0 && (
                <ul className="nw-warns">
                  {warnings.map((w) => (
                    <li key={w}>
                      <WarnIcon />
                      <span>{w}</span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          )}
          {!answers && guide && (
            <div className="nw-guide">
              {guide.warn && (
                <div className="nw-g1">
                  <WarnIcon />
                  <span>{guide.warn}</span>
                </div>
              )}
              <div className="nw-g2">{guide.text}</div>
              <Fix command={guide.fix} onCopy={copy} />
            </div>
          )}
        </div>
        <p className="nw-fn">{tailnetFootnote}</p>
      </section>

      <section className="nw-sec">
        <div className="nw-hd">
          <h3>{t('netPage.lanTitle')}</h3>
        </div>
        <div className="nw-card">
          <div className="nw-lead">
            <span className="nw-ic">
              <LanIcon />
            </span>
            <div className="nw-tx">
              <div className="nw-tt">
                <span className="nw-nm">{t('netPage.lanHearthAddr')}</span>
              </div>
              <div className="nw-ds">{listenText(net.hearth)}</div>
            </div>
            {lan.url && (
              <div className="nw-vv">
                <code className="nw-code">{lan.url}</code>
                <CopyButton text={lan.url} label={t('netPage.copyLan')} onCopy={copy} />
              </div>
            )}
          </div>
          {!lan.reachable && (
            <div className="nw-guide">
              <div className="nw-g1">
                <WarnIcon />
                <span>{t('netPage.lanFixHint')}</span>
              </div>
              <Fix command={lan.command} onCopy={copy} />
            </div>
          )}
          {lan.reachable && lan.addresses.length > 1 && (
            <div className="nw-sub">
              <dl className="nw-kv">
                <dt>{t('netPage.otherAddrs')}</dt>
                <dd>
                  <div className="nw-vv">
                    {lan.addresses.slice(1).map((a) => (
                      <span className="nw-vv" key={a}>
                        <code className="nw-code">{a}</code>
                        <CopyButton text={a} label={t('netPage.copyLan')} onCopy={copy} />
                      </span>
                    ))}
                  </div>
                  <div className="nw-ds">{t('netPage.otherAddrsHint')}</div>
                </dd>
              </dl>
            </div>
          )}
        </div>
        <p className="nw-fn">{lanFootnote()}</p>
      </section>

      <section className="nw-sec">
        <div className="nw-hd">
          <h3>{t('netPage.portsTitle')}</h3>
          <span className="nw-meta">{appsMeta(net.apps, usable)}</span>
        </div>
        <div className="nw-card">
          <div className="nw-nhead">
            <span>{t('netPage.colApp')}</span>
            <span>{t('netPage.colLan')}</span>
            <span>{t('netPage.colRemote')}</span>
          </div>
          {rows.length === 0 && <div className="nw-empty">{t('netPage.emptyApps')}</div>}
          {rows.map((a) => {
            const known = byId.get(a.id)
            const remote = remoteCell(a, usable)
            const local = lanCell(a, host)
            return (
              <div className="nw-nrow" key={a.id}>
                <div className="nw-who">
                  {known ? (
                    <span className="ic s28">
                      <AppIcon icon={known.icon} />
                    </span>
                  ) : (
                    <span className="nw-gl">{[...a.name][0] ?? '?'}</span>
                  )}
                  <div className="nw-tx">
                    <div className="nw-tt">
                      <span className="nw-nm">{a.name}</span>
                    </div>
                    <div className="nw-ds">{kindText(a, known?.source)}</div>
                  </div>
                </div>
                <div className="nw-cell">
                  {local.kind === 'address' ? (
                    <>
                      <code className="nw-code">{local.text}</code>
                      <CopyButton text={local.url ?? local.text} label={t('netPage.copyLan')} onCopy={copy} />
                    </>
                  ) : (
                    <span className="nw-st">{local.text}</span>
                  )}
                </div>
                <div className="nw-cell end">
                  {remote.kind === 'blank' ? (
                    <span className="nw-st">—</span>
                  ) : (
                    <>
                      <Badge pill={remote.pill} />
                      {remote.port !== undefined && remote.kind !== 'button' && <code className="nw-code">:{remote.port}</code>}
                      {remote.kind === 'address' && remote.url && <CopyButton text={remote.url} label={t('netPage.copyRemote')} onCopy={copy} />}
                      {remote.action !== null && (
                        <button type="button" className="btn sm" disabled={busy !== null} onClick={() => expose(a)}>
                          {remote.action === 'upgrade' ? t('addrRail.useHttps') : remote.action === 'expose' ? t('netPage.expose') : t('netPage.reexpose')}
                        </button>
                      )}
                      {remote.unexpose && (
                        <button type="button" className="btn sm" disabled={busy !== null} onClick={() => unexpose(a)}>
                          {t('netPage.unexpose')}
                        </button>
                      )}
                      {remote.note && <div className="nw-note">{remote.note}</div>}
                    </>
                  )}
                </div>
              </div>
            )
          })}
        </div>
        <p className="nw-fn">{appsFootnote(usable, net.tailscale.state)}</p>
      </section>
    </div>
  )
}
