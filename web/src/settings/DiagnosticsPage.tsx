import { useCallback, useEffect, useState } from 'react'
import { api } from '../lib/api'
import { copyText } from '../lib/clipboard'
import type { DiagAction, DiagnosticCheck, Diagnostics, HealthProbeReport, PushProbeReport } from '../lib/types'
import { toastError } from '../panels/revert'
import { openSettings, refreshApps, showToast } from '../state/store'
import { CopyIcon } from './icons'
import { Lead, SectionHead } from './parts'

const STATUS_TEXT: Record<DiagnosticCheck['status'], string> = {
  ok: '正常',
  warn: '注意',
  bad: '故障',
  off: '未启用',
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
      .then(() => showToast('已复制命令'))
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
    `# Hearth 脱敏诊断报告 (${new Date(data.checked_at).toLocaleString()})`,
    `总体状态: ${data.summary}`,
  ]
  if (data.runtime) {
    const rt = data.runtime
    lines.push(
      `运行环境: version=${rt.version} os=${rt.os}/${rt.arch} listen=${rt.listen || '-'} db=${formatBytes(rt.db_bytes)}`,
      `统计: apps=${rt.app_count} widgets=${rt.widget_count} push_subs=${rt.push_count} bark=${rt.bark_count}`,
      `推送代理: configured=${rt.push_proxy || '无'} auto_healed=${rt.healed_proxy || '无'}`,
    )
  }
  lines.push('', '## 检查项')
  for (const c of data.checks) {
    lines.push(`- [${c.status}] ${c.title} (${c.id}): ${c.detail}${c.fix_hint ? ` | 建议: ${c.fix_hint}` : ''}`)
  }
  if (pushReport) {
    lines.push('', '## Web Push 探测结果')
    if (pushReport.recommended_proxy) lines.push(`推荐推送代理: ${pushReport.recommended_proxy}`)
    for (const r of pushReport.routes) {
      const ts = r.targets.map((t) => `${t.name}=${t.ok ? `OK(${t.status ?? 200},${t.latency_ms ?? 0}ms)` : `FAIL(${t.error ?? 'err'})`}`).join('; ')
      lines.push(`- ${r.label}: ${ts}`)
    }
  }
  if (healthReport) {
    lines.push('', `## 即时健康探测: 共 ${healthReport.probed} 个 (正常 ${healthReport.up}, 异常 ${healthReport.down})`)
  }
  return lines.join('\n')
}

export function DiagnosticsPage() {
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
        showToast(`已将固定推送代理设为 ${proxy}`)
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
        showToast(`已重测 ${rep.probed} 个应用：${rep.up} 正常，${rep.down} 异常`)
      })
      .catch(toastError)
      .finally(() => setProbingHealth(false))
  }

  const onCopyReport = (): void => {
    if (!data) return
    void copyText(buildRedactedReport(data, pushReport, healthReport))
      .then(() => showToast('已复制脱敏诊断报告'))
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
              ? '正在读取诊断…'
              : issues.length === 0
                ? '运行正常，没有待处理异常'
                : `发现 ${issues.length} 项需要关注或修复`}
          </div>
          <div className="dg-banner-ds">
            {data
              ? `最近检查：${new Date(data.checked_at).toLocaleTimeString()}${
                  data.runtime?.healed_proxy ? ` · 推送已自动自愈经 ${data.runtime.healed_proxy}` : ''
                }`
              : '正在检查通知、容器、端口、应用与组件状态'}
          </div>
        </div>
        <div className="dg-banner-act">
          <button type="button" className="btn sm" disabled={loading} onClick={refresh}>
            {loading ? '检查中…' : '刷新检查'}
          </button>
          <button type="button" className="btn sm" disabled={!data} onClick={onCopyReport}>
            <CopyIcon />
            <span>复制脱敏报告</span>
          </button>
        </div>
      </div>

      {issues.length > 0 && (
        <section>
          <SectionHead title="异常与待修复" />
          <div className="st-card">
            {issues.map((c) => (
              <div key={c.id} className="st-diag-item">
                <div className="st-diag">
                  <span className={`st-dot ${c.status}`} />
                  <span className="st-nm">{c.title}</span>
                  <span className="st-ds">{c.detail}</span>
                  <span className="st-st">{STATUS_TEXT[c.status]}</span>
                </div>
                {(c.fix_hint || c.action) && (
                  <div className="dg-fix-row">
                    {c.fix_hint && <span className="dg-fix-tx">{c.fix_hint}</span>}
                    {c.action && (
                      <button type="button" className="btn sm" onClick={() => runAction(c.action!)}>
                        {c.action.label}
                      </button>
                    )}
                  </div>
                )}
              </div>
            ))}
          </div>
        </section>
      )}

      <section>
        <SectionHead title="主动探测" />
        <div className="st-card">
          <div className="st-rowb">
            <div className="st-tx">
              <div className="st-tt">
                <span className="st-nm">Web Push 推送网络探测</span>
              </div>
              <div className="st-ds">实测服务器直连与本机常见本地代理到 FCM / Apple / Mozilla 推送网关的连通性</div>
            </div>
            <button type="button" className="btn sm pri" disabled={probingPush} onClick={onProbePush}>
              {probingPush ? '探测中…' : '探测推送连通性'}
            </button>
          </div>
          {pushReport && (
            <div className="st-sub dg-probe-res">
              {pushReport.recommended_proxy && pushReport.configured_proxy !== pushReport.recommended_proxy && (
                <div className="dg-rec">
                  <span>
                    直连 FCM 不可达，探测到本地代理 <code>{pushReport.recommended_proxy}</code> 可正常访问推送服务
                  </span>
                  <button
                    type="button"
                    className="btn sm pri"
                    disabled={savingProxy}
                    onClick={() => onApplyRecommendedProxy(pushReport.recommended_proxy!)}
                  >
                    {savingProxy ? '保存中…' : '设为固定推送代理'}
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
                      {r.targets.map((t) => (
                        <div key={t.endpoint} className="dg-target">
                          <span className="dg-target-nm">{t.name}</span>
                          <span className={`dg-target-st ${t.ok ? 'ok' : 'bad'}`}>
                            {t.ok ? `可达 · ${t.latency_ms ?? 0}ms` : t.error || '不可达'}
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
                <span className="st-nm">应用健康即时重测</span>
              </div>
              <div className="st-ds">立即并发探测本机所有服务与静态应用端口，不等待后台周期巡检</div>
            </div>
            <button type="button" className="btn sm" disabled={probingHealth} onClick={onProbeHealth}>
              {probingHealth ? '探测中…' : '立即重测应用健康'}
            </button>
          </div>
          {healthReport && (
            <div className="st-sub dg-probe-res">
              <div className="dg-health-sum">
                <span>
                  本次共探测 {healthReport.probed} 个应用：正常 {healthReport.up} 个，异常 {healthReport.down} 个
                </span>
              </div>
            </div>
          )}
        </div>
      </section>

      <section>
        <SectionHead title="正常与运行概览" />
        <div className="st-card">
          {normal.length === 0 && !data && <Lead icon={<span className="st-dot ok" />} title="等待检查" desc="点击右上角刷新检查" />}
          {normal.map((c) => (
            <div key={c.id} className="st-diag-item">
              <div className="st-diag">
                <span className={`st-dot ${c.status}`} />
                <span className="st-nm">{c.title}</span>
                <span className="st-ds">{c.detail}</span>
                <span className="st-st">{STATUS_TEXT[c.status]}</span>
              </div>
            </div>
          ))}
          {data?.runtime && (
            <div className="dg-runtime">
              <div className="dg-rt-item">
                <b>版本与平台</b>
                <span>
                  {data.runtime.version} · {data.runtime.os}/{data.runtime.arch}
                </span>
              </div>
              <div className="dg-rt-item">
                <b>监听与数据库</b>
                <span>
                  {data.runtime.listen || '未记录'} · {formatBytes(data.runtime.db_bytes)}
                </span>
              </div>
              <div className="dg-rt-item">
                <b>规模</b>
                <span>
                  {data.runtime.app_count} 应用 · {data.runtime.widget_count} 组件 · {data.runtime.push_count} Web Push · {data.runtime.bark_count} Bark
                </span>
              </div>
              <div className="dg-rt-item">
                <b>推送代理</b>
                <span>
                  {data.runtime.push_proxy
                    ? `固定 ${data.runtime.push_proxy}`
                    : data.runtime.healed_proxy
                      ? `自动自愈 ${data.runtime.healed_proxy}`
                      : '直连 / 环境变量'}
                </span>
              </div>
            </div>
          )}
        </div>
      </section>
    </div>
  )
}
