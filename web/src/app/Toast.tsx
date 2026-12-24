import { useEffect, useState } from 'react'
import { t, useLocale } from '../i18n'
import { copyText } from '../lib/clipboard'
import { CopyIcon } from '../settings/icons'
import { dismissToast, useStore } from '../state/store'

export function Toast() {
  useLocale()
  const toast = useStore((s) => s.ui.toast)
  const id = toast?.id
  const timeout = toast?.timeout
  const [copiedId, setCopiedId] = useState<number | null>(null)

  useEffect(() => {
    if (id === undefined || timeout === undefined) return
    const timer = window.setTimeout(() => dismissToast(id), timeout)
    return () => window.clearTimeout(timer)
  }, [id, timeout])

  if (!toast) return null
  const copied = copiedId === toast.id
  const canCopy = Boolean(toast.copyable || toast.copyText)
  return (
    <div className="toast" role="status" aria-live="polite">
      <span>{toast.message}</span>
      {canCopy && (
        <button
          type="button"
          className="toast-copy"
          aria-label={copied ? t('common.copied') : t('toast.copyError')}
          title={copied ? t('common.copied') : t('toast.copyError')}
          onClick={() => {
            void copyText(toast.copyText ?? toast.message).then((ok) => {
              if (ok) setCopiedId(toast.id)
            })
          }}
        >
          {copied ? (
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M5 13l4 4L19 7" />
            </svg>
          ) : (
            <CopyIcon />
          )}
        </button>
      )}
      {toast.actionLabel && (
        <button
          type="button"
          onClick={() => {
            toast.onAction?.()
            dismissToast(toast.id)
          }}
        >
          <u>{toast.actionLabel}</u>
        </button>
      )}
    </div>
  )
}
