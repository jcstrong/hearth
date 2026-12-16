import { useEffect, useRef, useState, type FormEvent } from 'react'
import { createPortal } from 'react-dom'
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
      ? '将识别为局域网地址，自动获取名称与图标'
      : scope === 'remote'
        ? '将识别为远程地址，自动获取名称与图标'
        : '自动识别名称、图标及局域网/远程地址，添加后可在应用设置中修改'

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    const trimmed = url.trim()
    if (trimmed === '') {
      setErr('请输入网址')
      inputRef.current?.focus()
      return
    }
    if (normalizeQuickLinkUrl(trimmed) === null) {
      setErr('请输入有效的 http(s) 网址或局域网地址')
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
        showToast(`已添加「${app.name}」`, {
          actionLabel: '应用设置',
          timeout: 6000,
          onAction: () => openSettings({ page: 'app', appId: app.id }),
        })
      })
      .catch((e: unknown) => {
        setBusy(false)
        if (e instanceof ApiError && e.code === 'invalid_url') {
          setErr('请输入有效的 http(s) 网址或局域网地址')
        } else if (e instanceof ApiError && e.code === 'app_already_exists_for_url') {
          setErr('该地址已存在对应的应用')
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
        <h2 id="ed-qlink-title">添加链接</h2>
        <div className="ed-qlink-field">
          <input
            ref={inputRef}
            type="url"
            inputMode="url"
            autoComplete="off"
            spellCheck={false}
            className="ed-qlink-input"
            aria-label="网址"
            aria-invalid={err !== null || undefined}
            placeholder="例如 https://github.com 或 192.168.1.10:8080"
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
              {scope !== null && <span className="ed-qlink-badge">{scope === 'lan' ? '局域网' : '远程'}</span>}
              {hint}
            </p>
          )}
        </div>
        <div className="ed-actions">
          <button type="button" className="btn" disabled={busy} onClick={onClose}>
            取消
          </button>
          <button type="submit" className="btn pri" disabled={busy}>
            {busy ? '识别中…' : '添加'}
          </button>
        </div>
      </form>
    </div>,
    document.body,
  )
}
