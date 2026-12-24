import { useEffect, useId, useState } from 'react'
import { t, useLocale } from '../i18n'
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
  PREVIEW_ORIENTATIONS,
  previewMixedText,
  previewMixedUpgradeText,
  previewRefusedText,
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

  useLocale()
  const why = editing ? t('previewSec.editingBlocked') : blockKey === null ? t('previewSec.notOnBoard') : null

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
        toastError(new Error(t('previewSec.noHttpsRemote')))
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
        if (ok) showToast(t('home.empty.promptCopied'))
        else showToast(t('common.copyFailedRetry'), { copyable: true, copyText: text })
      })
      .catch(toastError)
  }

  const trimmedUrl = previewUrlOf(url)
  const hosted = isHostedPreviewPath(trimmedUrl, app.id)
  const isRefused = refused !== null && refused === trimmedUrl

  return (
    <section>
      <SectionHead
        title={t('previewSec.title')}
        right={
          <button type="button" className="btn sm" onClick={copyForAgent}>
            <CopyIcon />
            {t('previewSec.copyAgent')}
          </button>
        }
      />
      <div className="st-card">
        <Lead
          icon={<EyeIcon />}
          title={t('previewSec.interactive')}
          desc={t('previewSec.interactiveDesc')}
          right={
            <button type="button" className="btn sm" disabled={why !== null} title={why ?? undefined} onClick={onPreview}>
              {t('previewSec.openPreview')}
              <ExternalIcon />
            </button>
          }
        />
        {why !== null && <div className="st-sub ap-why">{why}</div>}
        {settings && (
          <div className="st-form">
            <div className="st-frow">
              <label htmlFor={urlId}>{t('previewSec.urlLabel')}</label>
              <div className="st-field st-fld">
                <input
                  id={urlId}
                  className="st-inp"
                  inputMode="url"
                  placeholder={t('previewSec.urlPlaceholder')}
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
                  <div className="st-fe">{previewRefusedText()}</div>
                ) : mixed === 'upgrade' ? (
                  <div className="st-fe">
                    <div>{previewMixedUpgradeText()}</div>
                    <div style={{ marginTop: 6 }}>
                      <button
                        type="button"
                        className="btn sm pri"
                        disabled={upgrading}
                        onMouseDown={(e) => e.preventDefault()}
                        onClick={() => void upgradeAndSave()}
                      >
                        {upgrading ? t('previewSec.upgrading') : t('previewSec.upgradeBtn')}
                      </button>
                    </div>
                  </div>
                ) : mixed === 'blocked' ? (
                  <div className="st-fe">
                    {t('previewSec.mixedExtra', { msg: previewMixedText() })}
                  </div>
                ) : hosted ? (
                  <div className="st-subhint">
                    <span className="st-pill acc">{t('previewSec.hostedBadge')}</span> {t('previewSec.hostedHint')}
                  </div>
                ) : (
                  <div className="st-subhint">{t('previewSec.defaultHint')}</div>
                )}
              </div>
            </div>
            <div className="st-frow">
              <div className="st-lb" id={segId}>
                {t('previewSec.orientLabel')}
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
      <Footnote>{t('previewSec.footnote')}</Footnote>
    </section>
  )
}
