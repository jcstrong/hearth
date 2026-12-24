import { useCallback, useEffect, useState } from 'react'
import { t, useLocale } from '../i18n'
import { api } from '../lib/api'
import { copyText } from '../lib/clipboard'
import type { DiagAction, DiagnosticCheck, Diagnostics, HealthProbeReport, PushProbeReport } from '../lib/types'
import { toastError } from '../panels/revert'
import { openSettings, refreshApps, showToast } from '../state/store'
import { CopyIcon } from './icons'
import { Lead, SectionHead } from './parts'

const STATUS_TEXT: Record<DiagnosticCheck['status'], string> = {
  get ok() { return t('diag.status.ok') },
  get warn() { return t('diag.status.warn') },
  get bad() { return t('diag.status.bad') },
  get off() { return t('diag.status.off') },
}

function formatBytes(n?: number): string {
  if (!n || n <= 0) return '—'
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / (1024 * 1024)).toFixed(2)} MB`
}

function runAction(act: DiagAction): void {
  if (act.kind === 'command' && act.command) {
    void copyText(act.command)
      .then(() => showToast(t('diag.copiedCmd')))
      .catch(toastError)
    return
  }
  if (act.kind === 'app' && act.app_id) {
    openSettings({ page: 'app', appId: act.app_id })
    return
  }
  if (act.kind === 'settings' && act.page) {
    if (act.page === 'notify') openSettings({ page: 'notify' })
    else if (act.page === 'network') openSettings({ page: 'network' })
    else if (act.page === 'general' || act.page === 'apps') openSettings({ page: 'general' })
    else openSettings({ page: 'diagnostics' })
  }
}

function buildRedactedReport(
  data: Diagnostics,
  pushReport: PushProbeReport | null,
  healthReport: HealthProbeReport | null,
): string {
  const lines: string[] = [
    t('diag.report.title', { time: new Date(data.checked_at).toLocaleString() }),
    t('diag.report.summary', { summary: data.summary }),
  ]
  if (data.runtime) {
    const rt = data.runtime
    lines.push(
      t('diag.report.env', { version: rt.version, os: rt.os, arch: rt.arch, listen: rt.listen || '-', db: formatBytes(rt.db_bytes) }),
      t('diag.report.stats', { apps: rt.app_count, widgets: rt.widget_count, push: rt.push_count, bark: rt.bark_count }),
      t('diag.report.proxy', { configured: rt.push_proxy || t('diag.report.none'), healed: rt.healed_proxy || t('diag.report.none') }),
    )
  }
  lines.push('', t('diag.report.checks'))
  for (const c of data.checks) {
    lines.push(`- [${c.status}] ${c.title} (${c.id}): ${c.detail}${c.fix_hint ? t('diag.report.fixPrefix', { hint: c.fix_hint }) : ''}`)
  }
  if (pushReport) {
    lines.push('', t('diag.report.pushTitle'))
    if (pushReport.recommended_proxy) lines.push(t('diag.report.recProxy', { proxy: pushReport.recommended_proxy }))
    for (const r of pushReport.routes) {
      const ts = r.targets.map((tg) => `${tg.name}=${tg.ok ? `OK(${tg.status ?? 200},${tg.latency_ms ?? 0}ms)` : `FAIL(${tg.error ?? 'err'})`}`).join('; ')
      lines.push(`- ${r.label}: ${ts}`)
    }
  }
  if (healthReport) {
    lines.push('', t('diag.report.healthTitle', { probed: healthReport.probed, up: healthReport.up, down: healthReport.down }))
  }
  return lines.join('\n')
}

/**
 * One check: a status dot, its title with one word for the state at the end,
 * a sentence, and under it what to do about a problem. Only the issues carry
 * that last line; what can be done stands at the end of the text column.
 */
function CheckRow({ check: c }: { check: DiagnosticCheck }) {
  const { action } = c
  return (
    <div className="st-chk">
      <span className={`st-dot ${c.status}`} />
      <div className="st-tx">
        <div className="st-tt">
          <span className="st-nm">{c.title}</span>
          <span className="st-word">{STATUS_TEXT[c.status]}</span>
        </div>
        <div className="st-ds">{c.detail}</div>
        {(c.fix_hint || action) && (
          <div className="dg-fix">
            {c.fix_hint && <span className="dg-fix-tx">{c.fix_hint}</span>}
            {action && (
              <button type="button" className="btn sm" onClick={() => runAction(action)}>
                {action.label}
              </button>
            )}
          </div>
        )}
      </div>
    </div>
  )
}

export function DiagnosticsPage() {
  useLocale()
  const [data, setData] = useState<Diagnostics | null>(null)
  const [loading, setLoading] = useState(false)
  const [probingPush, setProbingPush] = useState(false)
  const [pushReport, setPushReport] = useState<PushProbeReport | null>(null)
  const [savingProxy, setSavingProxy] = useState(false)
  const [probingHealth, setProbingHealth] = useState(false)
  const [healthReport, setHealthReport] = useState<HealthProbeReport | null>(null)

  const refresh = useCallback(() => {
    setLoading(true)
    api
      .diagnostics()
      .then(setData)
      .catch(toastError)
      .finally(() => setLoading(false))
  }, [])

  useEffect(() => {
    refresh()
  }, [refresh])

  const onProbePush = (): void => {
    setProbingPush(true)
    api
      .probePush()
      .then(setPushReport)
      .catch(toastError)
      .finally(() => setProbingPush(false))
  }

  const onApplyRecommendedProxy = (proxy: string): void => {
    setSavingProxy(true)
    api
      .savePush({ proxy })
      .then(() => {
        showToast(t('diag.proxySaved', { proxy }))
        refresh()
        return api.probePush().then(setPushReport)
      })
      .catch(toastError)
      .finally(() => setSavingProxy(false))
  }

  const onProbeHealth = (): void => {
    setProbingHealth(true)
    api
      .probeHealth()
      .then((rep) => {
        setHealthReport(rep)
        refresh()
        void refreshApps()
        showToast(t('diag.healthProbed', { probed: rep.probed, up: rep.up, down: rep.down }))
      })
      .catch(toastError)
      .finally(() => setProbingHealth(false))
  }

  const onCopyReport = (): void => {
    if (!data) return
    void copyText(buildRedactedReport(data, pushReport, healthReport))
      .then(() => showToast(t('diag.reportCopied')))
      .catch(toastError)
  }

  const issues = data?.checks.filter((c) => c.status === 'bad' || c.status === 'warn') ?? []
  const normal = data?.checks.filter((c) => c.status === 'ok' || c.status === 'off') ?? []

  return (
    <div className="st-page">
      <div className={`dg-banner st-card ${data?.summary ?? 'ok'}`}>
        <div className="dg-banner-tx">
          <div className="dg-banner-tt">
            {data === null
              ? t('diag.banner.loading')
              : issues.length === 0
                ? t('diag.banner.ok')
                : t('diag.banner.issues', { count: issues.length })}
          </div>
          <div className="dg-banner-ds">
            {data
              ? `${t('diag.banner.checkedAt', { time: new Date(data.checked_at).toLocaleTimeString() })}${
                  data.runtime?.healed_proxy ? t('diag.banner.healed', { proxy: data.runtime.healed_proxy }) : ''
                }`
              : t('diag.banner.checkingDesc')}
          </div>
        </div>
        <div className="dg-banner-act">
          <button type="button" className="btn sm" disabled={loading} onClick={refresh}>
            {loading ? t('diag.checking') : t('diag.refresh')}
          </button>
          <button type="button" className="btn sm" disabled={!data} onClick={onCopyReport}>
            <CopyIcon />
            <span>{t('diag.copyReport')}</span>
          </button>
        </div>
      </div>

      {issues.length > 0 && (
        <section>
          <SectionHead title={t('diag.section.issues')} />
          <div className="st-card">
            {issues.map((c) => (
              <CheckRow key={c.id} check={c} />
            ))}
          </div>
        </section>
      )}

      <section>
        <SectionHead title={t('diag.section.probes')} />
        <div className="st-card">
          <div className="st-rowb">
            <div className="st-tx">
              <div className="st-tt">
                <span className="st-nm">{t('diag.probePush.title')}</span>
              </div>
              <div className="st-ds">{t('diag.probePush.desc')}</div>
            </div>
            <button type="button" className="btn sm pri" disabled={probingPush} onClick={onProbePush}>
              {probingPush ? t('diag.probing') : t('diag.probePush.btn')}
            </button>
          </div>
          {pushReport && (
            <div className="st-sub pad dg-probe-res">
              {pushReport.recommended_proxy && pushReport.configured_proxy !== pushReport.recommended_proxy && (
                <div className="dg-rec">
                  <span>
                    {t('diag.probePush.recHint')} <code>{pushReport.recommended_proxy}</code> {t('diag.probePush.recHintEnd')}
                  </span>
                  <button
                    type="button"
                    className="btn sm pri"
                    disabled={savingProxy}
                    onClick={() => onApplyRecommendedProxy(pushReport.recommended_proxy!)}
                  >
                    {savingProxy ? t('common.saving') : t('diag.probePush.setProxy')}
                  </button>
                </div>
              )}
              <div className="dg-routes">
                {pushReport.routes.map((r, i) => (
                  <div key={`${r.kind}:${r.proxy ?? i}`} className="dg-route">
                    <div className="dg-route-hd">
                      <span className={`st-dot ${r.ok ? 'ok' : 'warn'}`} />
                      <span className="dg-route-nm">{r.label}</span>
                    </div>
                    <div className="dg-targets">
                      {r.targets.map((tg) => (
                        <div key={tg.endpoint} className="dg-target">
                          <span className="dg-target-nm">{tg.name}</span>
                          <span className={`dg-target-st ${tg.ok ? 'ok' : 'bad'}`}>
                            {tg.ok ? t('diag.probePush.ok', { ms: tg.latency_ms ?? 0 }) : tg.error || t('diag.probePush.unreachable')}
                          </span>
                        </div>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          <div className="st-rowb">
            <div className="st-tx">
              <div className="st-tt">
                <span className="st-nm">{t('diag.probeHealth.title')}</span>
              </div>
              <div className="st-ds">{t('diag.probeHealth.desc')}</div>
            </div>
            <button type="button" className="btn sm" disabled={probingHealth} onClick={onProbeHealth}>
              {probingHealth ? t('diag.probing') : t('diag.probeHealth.btn')}
            </button>
          </div>
          {healthReport && (
            <div className="st-sub pad dg-probe-res">
              <div className="dg-health-sum">
                <span>
                  {t('diag.probeHealth.summary', { probed: healthReport.probed, up: healthReport.up, down: healthReport.down })}
                </span>
              </div>
            </div>
          )}
        </div>
      </section>

      <section>
        <SectionHead title={t('diag.section.overview')} />
        <div className="st-card">
          {normal.length === 0 && !data && <Lead icon={<span className="st-dot ok" />} title={t('diag.waitTitle')} desc={t('diag.waitDesc')} />}
          {normal.map((c) => (
            <CheckRow key={c.id} check={c} />
          ))}
          {data?.runtime && (
            <div className="dg-runtime">
              <div className="dg-rt-item">
                <b>{t('diag.rt.version')}</b>
                <span>
                  {data.runtime.version} · {data.runtime.os}/{data.runtime.arch}
                </span>
              </div>
              <div className="dg-rt-item">
                <b>{t('diag.rt.listenDb')}</b>
                <span>
                  {data.runtime.listen || t('diag.rt.unrecorded')} · {formatBytes(data.runtime.db_bytes)}
                </span>
              </div>
              <div className="dg-rt-item">
                <b>{t('diag.rt.scale')}</b>
                <span>
                  {t('diag.rt.scaleVal', { apps: data.runtime.app_count, widgets: data.runtime.widget_count, push: data.runtime.push_count, bark: data.runtime.bark_count })}
                </span>
              </div>
              <div className="dg-rt-item">
                <b>{t('diag.rt.proxy')}</b>
                <span>
                  {data.runtime.push_proxy
                    ? t('diag.rt.proxyFixed', { proxy: data.runtime.push_proxy })
                    : data.runtime.healed_proxy
                      ? t('diag.rt.proxyHealed', { proxy: data.runtime.healed_proxy })
                      : t('diag.rt.proxyDirect')}
                </span>
              </div>
            </div>
          )}
        </div>
      </section>
    </div>
  )
}
