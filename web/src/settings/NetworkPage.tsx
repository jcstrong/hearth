import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { AppIcon } from '../icon/AppIcon'
import { api } from '../lib/api'
import { copyText } from '../lib/clipboard'
import type { AppNetwork, AppSource, HerrError, NetworkState } from '../lib/types'
import { toastError } from '../panels/revert'
import { onServerEvent, refreshApps, showToast, toHerr, useStore } from '../state/store'
import {
  LAN_FOOTNOTE,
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
      <button type="button" className="btn sm" onClick={() => onCopy(command, '命令')}>
        <CopyIcon />
        复制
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
  return source === 'discovered' ? '链接 · 发现采纳' : '链接 · 手动添加'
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
    void copyText(text).then((ok) => showToast(ok ? `已复制${label}` : '复制失败，请手动复制'))
  }
  const exposeSelf = (): void => {
    if (busy) return
    setBusy('self')
    void api
      .exposeSelf()
      .then((next) => {
        setNet(next)
        showToast(next.hearth.remote_url ? `已重新暴露 Hearth：${next.hearth.remote_url}` : 'Hearth 的条目已写入')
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
        showToast(`已暴露「${app.name}」：${res.remote_url ?? ''}`)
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
        showToast(`已取消暴露「${app.name}」`)
      })
      .catch(toastError)
      .finally(() => setBusy(null))
  }

  if (!net) {
    if (!failure) return <p className="st-note">正在加载…</p>
    return (
      <div className="nw">
        <div className="nw-banner" role="alert">
          <span className="nw-bdt">
            <span className="nw-dot bad" />
          </span>
          <div className="nw-tx">
            <div className="nw-tt">
              <span className="nw-nm">读不到网络状态</span>
            </div>
            <div className="nw-ds">{failure.message}</div>
          </div>
          <button type="button" className="btn sm" onClick={recheck}>
            重试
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
    ? '只改动 Hearth 自己创建的条目，你手动加的 serve 配置不会被碰。'
    : guide
      ? guide.footnote
      : '开启 HTTPS 证书后，Hearth 会把它自己和已发布的应用暴露到 tailnet。'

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
              重新检查
            </button>
          )}
          {banner.action === 'copy-command' && (
            <button type="button" className="btn sm" onClick={() => copy(lan.command, '启动命令')}>
              复制启动命令
            </button>
          )}
          {banner.action === 'reexpose' && (
            <button type="button" className="btn sm pri" disabled={busy !== null} onClick={exposeSelf}>
              重新暴露
            </button>
          )}
        </div>
      )}

      <section className="nw-sec">
        <div className="nw-hd">
          <h3>远程访问（Tailscale）</h3>
          <div className="nw-rt">
            <span className="nw-meta">检查于 {clockText(net.checked_at)}</span>
            <button type="button" className="btn sm" disabled={checking} onClick={recheck}>
              <RefreshIcon />
              {checking ? '检查中…' : '重新检查'}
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
                <dt>HTTPS 证书</dt>
                <dd>
                  {net.tailscale.https ? (
                    <Badge pill={{ label: '可用', tone: 'ok' }} />
                  ) : (
                    <>
                      <Badge pill={{ label: '未开启', tone: 'warn' }} />
                      <div className="nw-ds">开启后才有 https:// 远程地址，Web Push 也依赖它。在 Tailscale 管理后台开启 MagicDNS 与 HTTPS 证书。</div>
                    </>
                  )}
                </dd>
                <dt>远程地址</dt>
                <dd>
                  {!usable ? (
                    <span className="nw-st">开启 HTTPS 证书后生成</span>
                  ) : self.url && !self.pill ? (
                    <>
                      <div className="nw-vv">
                        <code className="nw-code">{self.url}</code>
                        <CopyButton text={self.url} label="复制远程地址" onCopy={copy} />
                      </div>
                      {self.manual && <div className="nw-ds">{self.note}</div>}
                    </>
                  ) : self.pill ? (
                    <>
                      <div className="nw-vv">
                        <Badge pill={self.pill} />
                        {self.action === 'reexpose' && (
                          <button type="button" className="btn sm pri" disabled={busy !== null} onClick={exposeSelf}>
                            重新暴露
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
                    <dt>serve 条目</dt>
                    <dd>
                      Hearth 创建 {serve.managed} 条 · 其他 {serve.others} 条
                      {serve.broken.length > 0 && <div className="nw-ds">需要看一下：{serve.broken.join('、')}</div>}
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
          <h3>局域网</h3>
        </div>
        <div className="nw-card">
          <div className="nw-lead">
            <span className="nw-ic">
              <LanIcon />
            </span>
            <div className="nw-tx">
              <div className="nw-tt">
                <span className="nw-nm">Hearth 的局域网地址</span>
              </div>
              <div className="nw-ds">{listenText(net.hearth)}</div>
            </div>
            {lan.url && (
              <div className="nw-vv">
                <code className="nw-code">{lan.url}</code>
                <CopyButton text={lan.url} label="复制局域网地址" onCopy={copy} />
              </div>
            )}
          </div>
          {!lan.reachable && (
            <div className="nw-guide">
              <div className="nw-g1">
                <WarnIcon />
                <span>换一个监听地址启动，局域网就能访问</span>
              </div>
              <Fix command={lan.command} onCopy={copy} />
            </div>
          )}
          {lan.reachable && lan.addresses.length > 1 && (
            <div className="nw-sub">
              <dl className="nw-kv">
                <dt>其他写法</dt>
                <dd>
                  <div className="nw-vv">
                    {lan.addresses.slice(1).map((a) => (
                      <span className="nw-vv" key={a}>
                        <code className="nw-code">{a}</code>
                        <CopyButton text={a} label="复制局域网地址" onCopy={copy} />
                      </span>
                    ))}
                  </div>
                  <div className="nw-ds">同一个地址在不同网络里可能不同；打不开时换一个试试。</div>
                </dd>
              </dl>
            </div>
          )}
        </div>
        <p className="nw-fn">{LAN_FOOTNOTE}</p>
      </section>

      <section className="nw-sec">
        <div className="nw-hd">
          <h3>应用的访问端口</h3>
          <span className="nw-meta">{appsMeta(net.apps, usable)}</span>
        </div>
        <div className="nw-card">
          <div className="nw-nhead">
            <span>应用</span>
            <span>局域网</span>
            <span>远程（tailnet）</span>
          </div>
          {rows.length === 0 && <div className="nw-empty">还没有应用。发布或添加之后，这里就是手机上要打开的地址。</div>}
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
                      <CopyButton text={local.url ?? local.text} label="复制局域网地址" onCopy={copy} />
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
                      {remote.kind === 'address' && remote.url && <CopyButton text={remote.url} label="复制远程地址" onCopy={copy} />}
                      {remote.action !== null && (
                        <button type="button" className="btn sm" disabled={busy !== null} onClick={() => expose(a)}>
                          {remote.action === 'upgrade' ? '改用 https' : remote.action === 'expose' ? '暴露' : '重新暴露'}
                        </button>
                      )}
                      {remote.unexpose && (
                        <button type="button" className="btn sm" disabled={busy !== null} onClick={() => unexpose(a)}>
                          取消暴露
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
