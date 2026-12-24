import { useEffect, useMemo, useRef, useState } from 'react'
import { t, useLocale } from '../i18n'
import { copyText } from '../lib/clipboard'
import type { AppMetaPatch, HomeApp } from '../lib/types'
import { showToast } from '../state/store'
import {
  buildAddressItems,
  defaultActiveAddress,
  patchForAddressEdit,
  type AddressRailItem,
  type AddressTabId,
} from './addrModel'
import { CopyIcon, PencilIcon, PlusIcon } from './icons'

interface AddressRailProps {
  app: HomeApp
  canExpose: boolean
  exposing: boolean
  onExpose: () => void
  onSave: (patch: AppMetaPatch) => Promise<unknown>
}

export function AddressRail({ app, canExpose, exposing, onExpose, onSave }: AddressRailProps) {
  const hostname = window.location.hostname
  const origin = window.location.origin
  useLocale()
  const secure = window.location.protocol === 'https:'

  const items = useMemo(() => buildAddressItems(app, hostname, origin), [app, hostname, origin])
  const defaultId = useMemo(() => defaultActiveAddress(items, hostname, secure), [items, hostname, secure])

  const [activeId, setActiveId] = useState<AddressTabId>(defaultId)
  const [editingId, setEditingId] = useState<AddressTabId | null>(null)
  const [draft, setDraft] = useState('')
  const [invalid, setInvalid] = useState(false)
  const cancelRef = useRef(false)
  const inputRef = useRef<HTMLInputElement>(null)

  // Reset active tab when switching to a different app.
  useEffect(() => {
    setActiveId(defaultId)
    setEditingId(null)
    setInvalid(false)
  }, [app.id]) // eslint-disable-line react-hooks/exhaustive-deps

  // Ensure activeId stays valid if tabs appear/disappear after a save.
  const effectiveActiveId = items.some((it) => it.id === activeId) ? activeId : defaultId

  useEffect(() => {
    if (editingId === null) return
    const frame = requestAnimationFrame(() => {
      const inp = inputRef.current
      if (!inp) return
      inp.closest('.addr-item')?.scrollIntoView({ block: 'nearest', inline: 'start' })
      inp.focus({ preventScroll: true })
      inp.select()
    })
    return () => cancelAnimationFrame(frame)
  }, [editingId])

  if (items.length === 0) return null

  const activeItem = items.find((it) => it.id === effectiveActiveId) ?? items[0]
  const isDirectHttp = (app.remote_url ?? '').trim().toLowerCase().startsWith('http://')

  const copyAddr = (item: AddressRailItem): void => {
    if (!item.url) return
    void copyText(item.url).then((ok) => showToast(ok ? t('addrRail.copied', { label: item.label }) : t('addrRail.copyFail')))
  }

  const startEdit = (item: AddressRailItem): void => {
    if (!item.editable) return
    cancelRef.current = false
    setActiveId(item.id)
    setEditingId(item.id)
    setDraft(item.url)
    setInvalid(false)
  }

  const commitEdit = (item: AddressRailItem): void => {
    if (cancelRef.current) {
      cancelRef.current = false
      return
    }
    const res = patchForAddressEdit(item, draft)
    if (!res.ok) {
      setInvalid(true)
      showToast(res.error)
      return
    }
    setEditingId(null)
    setInvalid(false)
    if (res.patch !== null) {
      void onSave(res.patch)
    }
  }

  return (
    <div className="st-frow addr-frow">
      <div className="st-lb">{t('addrRail.label')}</div>
      <div className="st-field">
        <div className="addr-rail" role="group" aria-label={t('addrRail.groupAria')}>
          {items.map((item) => {
            const on = item.id === effectiveActiveId
            const editing = on && editingId === item.id
            const empty = item.url === ''
            const cls = [
              'addr-item',
              on ? 'on' : '',
              editing ? 'editing' : '',
              empty ? 'empty' : '',
              item.unusable ? 'unusable' : '',
            ]
              .filter(Boolean)
              .join(' ')

            return (
              <div key={item.id} className={cls}>
                <button
                  type="button"
                  className="addr-kind"
                  aria-pressed={on}
                  title={item.hint ? `${item.label} · ${item.hint}` : t('addrRail.showTitle', { label: item.label })}
                  onClick={() => {
                    cancelRef.current = true
                    setActiveId(item.id)
                    setEditingId(null)
                    setInvalid(false)
                  }}
                >
                  <span className="addr-dot" aria-hidden="true" />
                  <span>{item.label}</span>
                </button>

                {editing ? (
                  <input
                    ref={inputRef}
                    className="addr-input"
                    value={draft}
                    placeholder={item.placeholder ?? 'https://…'}
                    inputMode="url"
                    autoComplete="off"
                    aria-label={t('addrRail.editAria', { label: item.label })}
                    aria-invalid={invalid || undefined}
                    title={t('addrRail.editTitle')}
                    onChange={(e) => {
                      setDraft(e.target.value)
                      if (invalid) setInvalid(false)
                    }}
                    onBlur={() => commitEdit(item)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault()
                        e.currentTarget.blur()
                      } else if (e.key === 'Escape') {
                        e.preventDefault()
                        e.stopPropagation()
                        cancelRef.current = true
                        setEditingId(null)
                        setInvalid(false)
                      }
                    }}
                  />
                ) : (
                  <>
                    {on &&
                      (item.url ? (
                        <button
                          type="button"
                          className="addr-url"
                          title={
                            item.editable
                              ? t('addrRail.clickEditTitle', { label: item.label, url: item.url })
                              : t('addrRail.clickCopyTitle', { label: item.label, url: item.url })
                          }
                          onClick={() => (item.editable ? startEdit(item) : copyAddr(item))}
                        >
                          <code>{item.url}</code>
                        </button>
                      ) : (
                        <span className="addr-empty">{item.emptyText ?? t('addr.unset')}</span>
                      ))}
                    {item.url ? (
                      <>
                        {on && item.editable && (
                          <button
                            type="button"
                            className="addr-tool"
                            aria-label={t('addrRail.editAria', { label: item.label })}
                            title={t('addrRail.editAria', { label: item.label })}
                            onClick={() => startEdit(item)}
                          >
                            <PencilIcon />
                          </button>
                        )}
                        <button
                          type="button"
                          className="addr-copy"
                          aria-label={t('addrRail.copyAria', { label: item.label })}
                          title={t('addrRail.copyAria', { label: item.label })}
                          onClick={() => copyAddr(item)}
                        >
                          <CopyIcon />
                        </button>
                      </>
                    ) : (
                      item.editable && (
                        <button
                          type="button"
                          className="addr-tool"
                          aria-label={t('addrRail.addAria', { label: item.label })}
                          title={t('addrRail.addAria', { label: item.label })}
                          onClick={() => startEdit(item)}
                        >
                          <PlusIcon />
                        </button>
                      )
                    )}
                  </>
                )}
              </div>
            )
          })}
        </div>

        {activeItem?.unusable && (
          <div className="st-subhint">{t('addrRail.unusableNote')}</div>
        )}

        {canExpose && (
          <div className="addr-expose">
            <button type="button" className="btn sm" disabled={exposing} onClick={onExpose}>
              {exposing ? (isDirectHttp ? t('addrRail.switching') : t('addrRail.exposing')) : isDirectHttp ? t('addrRail.useHttps') : t('addrRail.exposeTailnet')}
            </button>
            <span className="addr-expose-note">
              {isDirectHttp ? t('addrRail.directHttpNote') : t('addrRail.exposeNote')}
            </span>
          </div>
        )}
      </div>
    </div>
  )
}
