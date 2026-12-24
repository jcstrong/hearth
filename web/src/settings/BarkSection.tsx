import { Fragment, useEffect, useRef, useState, type FormEvent } from 'react'
import { t, useLocale } from '../i18n'
import { api } from '../lib/api'
import type { BarkDevice } from '../lib/types'
import { toastError } from '../panels/revert'
import { showToast } from '../state/store'
import { validDeviceKey, validDeviceName, validServer } from './forms'
import { BarkIcon, MoreIcon } from './icons'
import { barkDeviceDesc } from './notify'
import { Footnote, Lead, LeadRight, SubRow } from './parts'

/** Which fields of the add-device form did not pass. */
type FormErrors = { name?: boolean; key?: boolean; server?: boolean }
const NO_ERRORS: FormErrors = {}

/**
 * The Bark card of the notification settings: a second way of pushing, next
 * to Web Push and independent of it. Devices are fetched when the page opens
 * and live in the card's own state. A test goes to the device whose row it
 * was pressed in, the way the sample has it.
 */
export function BarkSection({ now = Date.now() }: { now?: number }) {
  const [devices, setDevices] = useState<BarkDevice[] | null>(null)
  // The add-device form, folded up until asked for.
  const [form, setForm] = useState(false)
  const [name, setName] = useState('')
  const [key, setKey] = useState('')
  const [server, setServer] = useState('')
  const [formErr, setFormErr] = useState<FormErrors>(NO_ERRORS)
  const [open, setOpen] = useState<string | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  // The form's fields go away with the form, so the focus is brought back to the button that opened it.
  const addButton = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    let alive = true
    api.barkDevices().then(
      (list) => {
        if (alive) setDevices(list)
      },
      (e) => {
        if (alive) {
          setDevices([])
          toastError(e)
        }
      },
    )
    return () => {
      alive = false
    }
  }, [])

  /** Closes the form and forgets what was typed. */
  const closeForm = (): void => {
    setForm(false)
    setName('')
    setKey('')
    setServer('')
    setFormErr(NO_ERRORS)
    addButton.current?.focus({ preventScroll: true })
  }

  const add = (event: FormEvent): void => {
    event.preventDefault()
    const errs: FormErrors = { name: !validDeviceName(name), key: !validDeviceKey(key), server: !validServer(server) }
    setFormErr(errs)
    if (errs.name || errs.key || errs.server) return
    setBusy('add')
    void api
      .addBarkDevice({ name, key, server: server.trim() || undefined })
      .then((dev) => {
        closeForm()
        setDevices((list) => [...(list ?? []).filter((d) => d.name !== dev.name), dev])
        showToast(t('bark.added', { name: dev.name }))
      })
      .catch(toastError)
      .finally(() => setBusy(null))
  }

  const remove = (device: string): void => {
    void api
      .removeBarkDevice(device)
      .then(() => {
        setOpen((cur) => (cur === device ? null : cur))
        setDevices((list) => (list ?? []).filter((d) => d.name !== device))
        // What was removed held the focus.
        addButton.current?.focus({ preventScroll: true })
      })
      .catch(toastError)
  }

  const test = (device: string): void => {
    setBusy(device)
    void api
      .testBarkDevice(device)
      .then((deliveries) => {
        const failed = deliveries.find((d) => d.status === 'failed')
        if (failed) showToast(t('parts.sendFailed', { error: failed.error ?? '' }), { copyable: true })
        else showToast(t('bark.sentTo', { device }))
      })
      .catch(toastError)
      .finally(() => setBusy(null))
  }

  useLocale()
  return (
    <>
      <div className="st-card">
        <Lead
          icon={<BarkIcon />}
          title="Bark"
          pill={<span className="st-pill">{t('bark.optional')}</span>}
          desc={t('bark.desc')}
          right={
            <LeadRight>
              <button type="button" className="btn sm" ref={addButton} aria-expanded={form} onClick={() => setForm((v) => !v)}>
                {form ? t('bark.collapse') : t('bark.addDevice')}
              </button>
            </LeadRight>
          }
        />
        {form && (
          <form className="st-pform" onSubmit={add} noValidate>
            <div className="st-fld">
              <label htmlFor="nv-name">{t('bark.name')}</label>
              <input
                id="nv-name"
                className="st-inp"
                placeholder="iphone"
                autoComplete="off"
                autoFocus
                value={name}
                aria-invalid={formErr.name || undefined}
                onChange={(e) => {
                  setName(e.target.value)
                  setFormErr((err) => ({ ...err, name: false }))
                }}
              />
              {formErr.name ? <div className="st-fe">{t('bark.nameErr')}</div> : <div className="st-hint">{t('bark.nameHint')}</div>}
            </div>
            <div className="st-fld">
              <label htmlFor="nv-key">{t('bark.key')}</label>
              <input
                id="nv-key"
                className="st-inp"
                type="password"
                autoComplete="off"
                value={key}
                aria-invalid={formErr.key || undefined}
                onChange={(e) => {
                  setKey(e.target.value)
                  setFormErr((err) => ({ ...err, key: false }))
                }}
              />
              {formErr.key && <div className="st-fe">{t('bark.keyErr')}</div>}
            </div>
            <div className="st-fld st-wide">
              <label htmlFor="nv-server">{t('bark.server')}</label>
              <input
                id="nv-server"
                className="st-inp"
                placeholder={t('bark.serverPlaceholder')}
                autoComplete="off"
                value={server}
                aria-invalid={formErr.server || undefined}
                onChange={(e) => {
                  setServer(e.target.value)
                  setFormErr((err) => ({ ...err, server: false }))
                }}
              />
              {formErr.server && <div className="st-fe">{t('bark.serverErr')}</div>}
            </div>
            <div className="st-actions">
              <button type="submit" className="btn pri" disabled={busy !== null}>
                {t('bark.addDevice')}
              </button>
              <button type="button" className="btn" onClick={closeForm}>
                {t('common.cancel')}
              </button>
            </div>
          </form>
        )}
        {devices?.map((d) => {
          const isOpen = open === d.name
          return (
            <Fragment key={d.name}>
              <SubRow
                title={d.name}
                desc={barkDeviceDesc(d, now)}
                right={
                  <LeadRight>
                    <button
                      type="button"
                      className="st-ibtn"
                      aria-label={t('bark.moreActions')}
                      aria-expanded={isOpen}
                      onClick={() => setOpen(isOpen ? null : d.name)}
                    >
                      <MoreIcon />
                    </button>
                  </LeadRight>
                }
              />
              {isOpen && (
                <div className="st-sub">
                  <div className="st-ctl">
                    <button type="button" className="btn sm" disabled={busy !== null} onClick={() => test(d.name)}>
                      {t('bark.sendTest')}
                    </button>
                    <button type="button" className="btn sm danger" onClick={() => remove(d.name)}>
                      {t('common.remove')}
                    </button>
                  </div>
                </div>
              )}
            </Fragment>
          )
        })}
      </div>
      <Footnote>{t('bark.footnote')}</Footnote>
    </>
  )
}
