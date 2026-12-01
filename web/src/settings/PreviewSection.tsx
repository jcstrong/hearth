import { useEffect, useId, useState } from 'react'
import { api } from '../lib/api'
import { copyAsyncText } from '../lib/clipboard'
import type { AppMetaPatch, HomeApp } from '../lib/types'
import { pageSecure } from '../lib/widget'
import { toastError } from '../panels/revert'
import { showToast } from '../state/store'
import {
  isAppOwnHttpUrl,
  isHostedPreviewPath,
  orientationOf,
  PREVIEW_MIXED_TEXT,
  PREVIEW_MIXED_UPGRADE_TEXT,
  PREVIEW_ORIENTATIONS,
  PREVIEW_REFUSED_TEXT,
  previewUrlOf,
  previewUrlProblem,
  previewUrlSave,
  upgradePreviewUrl,
  type PreviewSave,
} from './preview'
import { Footnote, Lead, SectionHead } from './parts'
import { CopyIcon, ExternalIcon } from './icons'
import { EyeIcon } from './widgeticons'

// 设置 › 应用 › 预览: the way into the interactive preview, the address it
// shows (which can differ from the one a click opens), and how a page is
// framed in it. The preview itself is the board's (home/Preview.tsx).

interface Props {
  app: HomeApp
  /** The key of the app's block on the board that is shown; null when it has none there. */
  blockKey: string | null
  /** True while the board is being edited, when no preview opens. */
  editing: boolean
  /** Whether the server keeps the preview settings; until it does, the two controls are not shown. */
  settings: boolean
  /** Opens the preview of the app's block, as the space bar does. */
  onPreview: () => void
  /** Whether the app can be exposed to tailnet over HTTPS right now. */
  canExpose?: boolean
  /** Exposes the app to tailnet over HTTPS and returns the updated app, or null on failure. */
  onExpose?: () => Promise<HomeApp | null>
  /**
   * Writes the settings and says how it came out; what failed is toasted by
   * the page, a preview address the page refuses is said here, under its
   * field.
   */
  onSave: (patch: AppMetaPatch) => Promise<PreviewSave>
}

export function PreviewSection({ app, blockKey, editing, settings, onPreview, canExpose = false, onExpose, onSave }: Props) {
  const urlId = useId()
  const segId = useId()
  const [url, setUrl] = useState(app.preview_url ?? '')
  const [urlErr, setUrlErr] = useState(false)
  // The address the server saw refuse to be framed, said under the field for
  // as long as the field holds it. The field keeps what was typed, to be
  // corrected; the app keeps what it had.
  const [refused, setRefused] = useState<string | null>(null)
  // The last address tried was an HTTP page inside this HTTPS one: the browser
  // blocks it, so it was not kept — said under the field until the next change.
  // 'upgrade' means the HTTP URL belongs to this exposable app and can be upgraded.
  const [mixed, setMixed] = useState<'blocked' | 'upgrade' | null>(null)
  const [upgrading, setUpgrading] = useState(false)
  // An outside change of the stored address refills the field.
  useEffect(() => setUrl(app.preview_url ?? ''), [app.preview_url])

  // Where this page is opened; whether an address can be shown here depends on it.
  const hostname = window.location.hostname
  const origin = window.location.origin
  const secure = pageSecure()

  const why = editing ? '编辑主屏时不能预览' : blockKey === null ? '当前布局的主屏上没有这个应用的块；放上去以后可以从这里预览' : null

  const saveUrl = (): void => {
    if (upgrading) return
    const t = previewUrlOf(url)
    if (previewUrlProblem(t, app.id) !== null) {
      setUrlErr(true)
      return
    }
    setUrlErr(false)
    setRefused(null)
    const out = previewUrlSave(app, t, hostname, secure, origin)
    if (out.kind === 'mixed') {
      if (canExpose && onExpose && isAppOwnHttpUrl(app, t, hostname)) {
        // Keep the user's typed URL so they can upgrade to HTTPS and save in one click.
        setMixed('upgrade')
        return
      }
      setMixed('blocked')
      // The field goes back to what the app keeps; a stored address that was this one is deleted, and the field refills once it is gone.
      if (out.clear) void onSave({ preview_url: '' })
      else setUrl(app.preview_url ?? '')
      return
    }
    setMixed(null)
    if (out.kind === 'unchanged') return
    void onSave({ preview_url: out.url }).then((res) => setRefused(res === 'refused' ? out.url : null))
  }

  const upgradeAndSave = async (): Promise<void> => {
    if (!onExpose || upgrading) return
    const raw = previewUrlOf(url)
    setUpgrading(true)
    try {
      const updated = await onExpose()
      if (!updated) return
      const nextUrl = updated.remote_url ? upgradePreviewUrl(raw, updated.remote_url) : null
      if (!nextUrl) {
        toastError(new Error('应用已暴露，但未获取到 HTTPS 远程地址'))
        return
      }
      setUrl(nextUrl)
      setMixed(null)
      setUrlErr(false)
      setRefused(null)
      const res = await onSave({ preview_url: nextUrl })
      if (res === 'refused') setRefused(nextUrl)
    } finally {
      setUpgrading(false)
    }
  }

  const copyForAgent = (): void => {
    void copyAsyncText(() => api.agentPrompt(app.id, 'preview'))
      .then(({ ok, text }) => {
        if (ok) showToast('已复制给 agent 的提示词')
        else showToast('复制失败，点此重试复制', { copyable: true, copyText: text })
      })
      .catch(toastError)
  }

  const trimmedUrl = previewUrlOf(url)
  const hosted = isHostedPreviewPath(trimmedUrl, app.id)
  const isRefused = refused !== null && refused === trimmedUrl

  return (
    <section>
      <SectionHead
        title="预览"
        meta="空格 / 右键 / 长按触发"
        right={
          app.kind !== 'builtin' ? (
            <button type="button" className="btn sm" onClick={copyForAgent}>
              <CopyIcon />
              复制给 agent
            </button>
          ) : undefined
        }
      />
      <div className="st-card">
        <Lead
          icon={<EyeIcon />}
          title="交互预览"
          desc="触发时才加载，预览中可点击与滑动"
          right={
            <button type="button" className="btn sm" disabled={why !== null} title={why ?? undefined} onClick={onPreview}>
              打开预览
              <ExternalIcon />
            </button>
          }
        />
        {why !== null && <div className="st-sub ap-why">{why}</div>}
        {settings && (
          <div className="st-form">
            <div className="st-frow">
              <label htmlFor={urlId}>预览地址</label>
              <div className="st-field st-fld">
                <input
                  id={urlId}
                  className="st-inp"
                  inputMode="url"
                  placeholder="填写后空格预览将显示该交互页面"
                  value={url}
                  aria-invalid={urlErr || isRefused || undefined}
                  onChange={(e) => {
                    setUrl(e.target.value)
                    setUrlErr(false)
                    setMixed(null)
                  }}
                  onBlur={saveUrl}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      saveUrl()
                    }
                  }}
                />
                {urlErr ? (
                  <div className="st-fe">{previewUrlProblem(trimmedUrl, app.id)}</div>
                ) : isRefused ? (
                  <div className="st-fe">{PREVIEW_REFUSED_TEXT}</div>
                ) : mixed === 'upgrade' ? (
                  <div className="st-fe">
                    <div>{PREVIEW_MIXED_UPGRADE_TEXT}</div>
                    <div style={{ marginTop: 6 }}>
                      <button
                        type="button"
                        className="btn sm pri"
                        disabled={upgrading}
                        onMouseDown={(e) => e.preventDefault()}
                        onClick={() => void upgradeAndSave()}
                      >
                        {upgrading ? '正在切换并保存…' : '改用 https 并保存'}
                      </button>
                    </div>
                  </div>
                ) : mixed === 'blocked' ? (
                  <div className="st-fe">
                    {PREVIEW_MIXED_TEXT}
                    {app.kind !== 'builtin' ? '，或点右上角「复制给 agent」生成同源托管预览页' : ''}
                  </div>
                ) : hosted ? (
                  <div className="st-subhint">
                    <span className="st-pill acc">Hearth 托管预览页</span> 登录墙应用可交给 agent 用集成 API 生成交互预览
                  </div>
                ) : (
                  <div className="st-subhint">未设置时，空格预览显示应用卡片或组件</div>
                )}
              </div>
            </div>
            <div className="st-frow">
              <div className="st-lb" id={segId}>
                画幅方向
              </div>
              <div className="pn-seg" role="radiogroup" aria-labelledby={segId}>
                {PREVIEW_ORIENTATIONS.map((o) => (
                  <button
                    key={o.value}
                    type="button"
                    role="radio"
                    aria-checked={orientationOf(app) === o.value}
                    onClick={() => {
                      if (orientationOf(app) !== o.value) void onSave({ preview_orientation: o.value })
                    }}
                  >
                    {o.label}
                  </button>
                ))}
              </div>
            </div>
          </div>
        )}
      </div>
      <Footnote>主屏卡片仍是单击在新标签页打开；预览不会抢占主屏的交互。</Footnote>
    </section>
  )
}
