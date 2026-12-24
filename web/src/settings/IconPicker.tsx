import { useEffect, useState, type ReactNode } from 'react'
import { t, useLocale } from '../i18n'
import { api } from '../lib/api'
import type { IconLibEntry } from '../lib/types'
import { classifyIconRef, dataUriTooLarge, isSingleEmoji, validServer } from './forms'
import { CopyIcon } from './icons'

const TABS = [
  { id: 'lib', get label() { return t('icon.tab.lib') } },
  { id: 'url', get label() { return t('icon.tab.url') } },
  { id: 'emoji', label: 'Emoji' },
  { id: 'upload', get label() { return t('icon.tab.upload') } },
] as const
type TabId = (typeof TABS)[number]['id']

/**
 * The icon picker (batch plan §3.7): a preview of the current reference plus
 * four tabs — icon library search, an http(s) address, one emoji, or an
 * upload that is kept as a data URI. onChange gets the reference to store
 * ('' restores the default).
 */
export function IconPicker(props: {
  value: string
  onChange: (ref: string) => void
  onAgentCreate?: () => void
  disabled?: boolean
}) {
  useLocale()
  const { value, onChange, onAgentCreate, disabled } = props
  const [tab, setTab] = useState<TabId>('lib')

  return (
    <div className="ip">
      <span className="ic s44">
        <Preview value={value} />
      </span>
      <div className="ip-main">
        <div className="ip-bar">
          <div className="pn-seg" role="radiogroup" aria-label={t('icon.sourceAria')}>
            {TABS.map((tb) => (
              <button key={tb.id} type="button" role="radio" aria-checked={tb.id === tab} onClick={() => setTab(tb.id)}>
                {tb.label}
              </button>
            ))}
          </div>
          {onAgentCreate && (
            <button type="button" className="btn sm ip-agent" disabled={disabled} onClick={onAgentCreate}>
              <CopyIcon />
              {t('icon.agentCreate')}
            </button>
          )}
        </div>
        {tab === 'lib' && <LibTab disabled={disabled} onPick={(slug) => onChange(`lib:${slug}`)} />}
        {tab === 'url' && <UrlTab disabled={disabled} onUse={onChange} />}
        {tab === 'emoji' && <EmojiTab disabled={disabled} onUse={onChange} />}
        {tab === 'upload' && <UploadTab disabled={disabled} onUse={onChange} />}
        {value !== '' && (
          <div className="st-row">
            <button type="button" className="btn" disabled={disabled} onClick={() => onChange('')}>
              {t('icon.restoreDefault')}
            </button>
          </div>
        )}
      </div>
    </div>
  )
}

/** The current value as a 44px preview: image, emoji, or the 「默认」 placeholder. */
function Preview({ value }: { value: string }): ReactNode {
  const kind = classifyIconRef(value)
  if (kind === 'default') return <span className="ip-def">{t('icon.default')}</span>
  if (kind === 'emoji') return <span className="emoji">{value}</span>
  if (kind === 'url' || kind === 'data') return <img src={value} alt="" loading="lazy" />
  // lib:<slug>: resolved through the icon library search (batch plan §3.7).
  return <LibPreview slug={value.slice(4)} />
}

/** A lib: reference in the preview box; the URL comes from GET /api/iconlib. */
function LibPreview({ slug }: { slug: string }) {
  const [url, setUrl] = useState<string | null>(null)
  useEffect(() => {
    let alive = true
    api
      .iconLib(slug, 1)
      .then((entries) => {
        if (alive) setUrl(entries.find((e) => e.slug === slug)?.url ?? null)
      })
      .catch(() => {
        if (alive) setUrl(null)
      })
    return () => {
      alive = false
    }
  }, [slug])
  return url ? <img src={url} alt="" loading="lazy" /> : null
}

/** The search box and result grid; a request goes out 200 ms after typing stops. */
function LibTab({ disabled, onPick }: { disabled?: boolean; onPick: (slug: string) => void }) {
  const [q, setQ] = useState('')
  const [entries, setEntries] = useState<IconLibEntry[] | null>(null)
  useEffect(() => {
    const timer = window.setTimeout(() => {
      api
        .iconLib(q, 24)
        .then(setEntries)
        .catch(() => setEntries([]))
    }, 200)
    return () => window.clearTimeout(timer)
  }, [q])

  return (
    <>
      <input className="in" placeholder={t('icon.searchPlaceholder')} value={q} onChange={(e) => setQ(e.target.value)} />
      {entries !== null &&
        (entries.length === 0 ? (
          <div className="st-note">{t('icon.notFound')}</div>
        ) : (
          <div className="ip-grid">
            {entries.map((e) => (
              <button key={e.slug} type="button" title={e.slug} disabled={disabled} onClick={() => onPick(e.slug)}>
                <img src={e.url} alt="" loading="lazy" />
              </button>
            ))}
          </div>
        ))}
    </>
  )
}

function UrlTab({ disabled, onUse }: { disabled?: boolean; onUse: (ref: string) => void }) {
  const [url, setUrl] = useState('')
  const [err, setErr] = useState(false)
  const use = (): void => {
    if (!validServer(url)) {
      setErr(true)
      return
    }
    setErr(false)
    onUse(url.trim())
  }
  return (
    <>
      <div className="st-row">
        <input
          className="in"
          aria-invalid={err || undefined}
          value={url}
          onChange={(e) => {
            setUrl(e.target.value)
            setErr(false)
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter') use()
          }}
        />
        <button type="button" className="btn" disabled={disabled} onClick={use}>
          {t('icon.use')}
        </button>
      </div>
      {err && <div className="fe">{t('icon.urlErr')}</div>}
    </>
  )
}

function EmojiTab({ disabled, onUse }: { disabled?: boolean; onUse: (ref: string) => void }) {
  const [text, setText] = useState('')
  const [err, setErr] = useState(false)
  const use = (): void => {
    if (!isSingleEmoji(text)) {
      setErr(true)
      return
    }
    setErr(false)
    onUse(text)
  }
  return (
    <>
      <div className="st-row">
        <input
          className="in"
          maxLength={8}
          aria-invalid={err || undefined}
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            setErr(false)
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter') use()
          }}
        />
        <button type="button" className="btn" disabled={disabled} onClick={use}>
          {t('icon.use')}
        </button>
      </div>
      {err && <div className="fe">{t('icon.emojiErr')}</div>}
    </>
  )
}

function UploadTab({ disabled, onUse }: { disabled?: boolean; onUse: (ref: string) => void }) {
  const [err, setErr] = useState(false)
  const readFile = (file: File | undefined): void => {
    if (!file) return
    const reader = new FileReader()
    reader.onload = () => {
      const uri = String(reader.result ?? '')
      if (dataUriTooLarge(uri)) {
        setErr(true)
        return
      }
      setErr(false)
      onUse(uri)
    }
    reader.readAsDataURL(file)
  }
  return (
    <>
      <input
        type="file"
        accept="image/png,image/svg+xml,image/webp,image/jpeg"
        disabled={disabled}
        onChange={(e) => readFile(e.target.files?.[0])}
      />
      {err && <div className="fe">{t('icon.uploadErr')}</div>}
    </>
  )
}
