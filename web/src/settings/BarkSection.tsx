import { Fragment, useEffect, useRef, useState, type FormEvent } from 'react'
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
        showToast(`已添加 ${dev.name}`)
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
        if (failed) showToast(`发送失败：${failed.error ?? ''}`, { copyable: true })
        else showToast(`已发送到 ${device}`)
      })
      .catch(toastError)
      .finally(() => setBusy(null))
  }

  return (
    <>
      <div className="st-card">
        <Lead
          icon={<BarkIcon />}
          title="Bark"
          pill={<span className="st-pill">可选</span>}
          desc="已经在用 Bark App？可以同时再推一份，与 Web Push 互不影响"
          right={
            <LeadRight>
              <button type="button" className="btn sm" ref={addButton} aria-expanded={form} onClick={() => setForm((v) => !v)}>
                {form ? '收起' : '添加设备'}
              </button>
            </LeadRight>
          }
        />
        {form && (
          <form className="st-pform" onSubmit={add} noValidate>
            <div className="st-fld">
              <label htmlFor="nv-name">名称</label>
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
              {formErr.name ? <div className="st-fe">只能用小写字母、数字和 -</div> : <div className="st-hint">只用小写字母、数字和 -</div>}
            </div>
            <div className="st-fld">
              <label htmlFor="nv-key">设备 key</label>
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
              {formErr.key && <div className="st-fe">只填 Bark App 里地址 api.day.app/ 后面的那一段</div>}
            </div>
            <div className="st-fld st-wide">
              <label htmlFor="nv-server">服务器（可选）</label>
              <input
                id="nv-server"
                className="st-inp"
                placeholder="https://api.day.app（自建服务器填它的地址）"
                autoComplete="off"
                value={server}
                aria-invalid={formErr.server || undefined}
                onChange={(e) => {
                  setServer(e.target.value)
                  setFormErr((err) => ({ ...err, server: false }))
                }}
              />
              {formErr.server && <div className="st-fe">填完整的 http(s) 地址</div>}
            </div>
            <div className="st-actions">
              <button type="submit" className="btn pri" disabled={busy !== null}>
                添加设备
              </button>
              <button type="button" className="btn" onClick={closeForm}>
                取消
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
                      aria-label="更多操作"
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
                      发送测试
                    </button>
                    <button type="button" className="btn sm danger" onClick={() => remove(d.name)}>
                      移除
                    </button>
                  </div>
                </div>
              )}
            </Fragment>
          )
        })}
      </div>
      <Footnote>支持自建服务器。agent 和网页不直接调用 Bark，仍走 Hearth 的通知入口。</Footnote>
    </>
  )
}
