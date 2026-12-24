import { useEffect, useRef, useState, type FormEvent } from 'react'
import { createPortal } from 'react-dom'
import { t, useLocale } from '../i18n'
import { api, ApiError } from '../lib/api'
import { openSettings, refreshApps, showToast, toHerr } from '../state/store'
import { markAdopted } from './add'
import { classifyQuickLink, normalizeQuickLinkUrl } from './quickLink'
import { addFromLibrary } from './session'

/**
 * Lightweight modal opened from the edit toolbar's「添加链接」button:
 * a single URL field that auto-detects LAN vs remote address, fetches the
 * page title and favicon on the server, and places the icon onto the board.
 */
export function QuickLinkDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  useLocale()
  const inputRef = useRef<HTMLInputElement>(null)
  const [url, setUrl] = useState('')
  const [err, setErr] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (!open) return
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
    setUrl('')
    setErr(null)
    setBusy(false)
    requestAnimationFrame(() => inputRef.current?.focus())
    return () => {
      if (opener?.isConnected) opener.focus({ preventScroll: true })
    }
  }, [open])

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.isComposing) {
        e.preventDefault()
        e.stopPropagation()
        if (!busy) onClose()
      }
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [open, busy, onClose])

  if (!open) return null

  const scope = classifyQuickLink(url)
  const hint =
    scope === 'lan'
      ? t('edit.qlink.hintLan')
      : scope === 'remote'
        ? t('edit.qlink.hintRemote')
        : t('edit.qlink.hintDefault')

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    const trimmed = url.trim()
    if (trimmed === '') {
      setErr(t('edit.qlink.errEmpty'))
      inputRef.current?.focus()
      return
    }
    if (normalizeQuickLinkUrl(trimmed) === null) {
      setErr(t('edit.qlink.errInvalid'))
      inputRef.current?.focus()
      return
    }
    setErr(null)
    setBusy(true)
    void api
      .quickAddLink(trimmed)
      .then(async (app) => {
        markAdopted(app.id)
        await refreshApps()
        addFromLibrary({ kind: 'app', appId: app.id })
        onClose()
        showToast(t('edit.qlink.added', { name: app.name }), {
          actionLabel: t('home.settings'),
          timeout: 6000,
          onAction: () => openSettings({ page: 'app', appId: app.id }),
        })
      })
      .catch((e: unknown) => {
        setBusy(false)
        if (e instanceof ApiError && e.code === 'invalid_url') {
          setErr(t('edit.qlink.errInvalid'))
        } else if (e instanceof ApiError && e.code === 'app_already_exists_for_url') {
          setErr(t('edit.qlink.errExists'))
        } else {
          setErr(toHerr(e).message)
        }
        requestAnimationFrame(() => inputRef.current?.focus())
      })
  }

  return createPortal(
    <div
      className="ed-scrim"
      onPointerDown={(e) => {
        if (e.target === e.currentTarget && !busy) onClose()
      }}
    >
      <form
        className="ed-dlg ed-qlink"
        role="dialog"
        aria-modal="true"
        aria-labelledby="ed-qlink-title"
        onSubmit={submit}
        noValidate
      >
        <h2 id="ed-qlink-title">{t('edit.qlink.title')}</h2>
        <div className="ed-qlink-field">
          <input
            ref={inputRef}
            type="url"
            inputMode="url"
            autoComplete="off"
            spellCheck={false}
            className="ed-qlink-input"
            aria-label={t('edit.qlink.url')}
            aria-invalid={err !== null || undefined}
            placeholder={t('edit.qlink.placeholder')}
            value={url}
            disabled={busy}
            onChange={(e) => {
              setUrl(e.target.value)
              if (err !== null) setErr(null)
            }}
          />
          {err ? (
            <p className="ed-qlink-err" role="alert">
              {err}
            </p>
          ) : (
            <p className="ed-qlink-hint">
              {scope !== null && <span className="ed-qlink-badge">{scope === 'lan' ? t('edit.qlink.lan') : t('edit.qlink.remote')}</span>}
              {hint}
            </p>
          )}
        </div>
        <div className="ed-actions">
          <button type="button" className="btn" disabled={busy} onClick={onClose}>
            {t('common.cancel')}
          </button>
          <button type="submit" className="btn pri" disabled={busy}>
            {busy ? t('edit.qlink.adding') : t('edit.qlink.add')}
          </button>
        </div>
      </form>
    </div>,
    document.body,
  )
}
