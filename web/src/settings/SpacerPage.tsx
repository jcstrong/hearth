import { useState } from 'react'
import { markAdopted } from '../edit/add'
import { addFromLibrary } from '../edit/session'
import { replaceSpacerWithApp } from '../grid/order'
import { api, ApiError } from '../lib/api'
import { toastError } from '../panels/revert'
import { closeSettings, getState, refreshApps, setUI, showToast, updateDraft, useStore } from '../state/store'
import { IconPicker } from './IconPicker'
import { validLinkName, validLinkUrl } from './appform'

/**
 * 设置 › 把留白块变成应用 / 手动添加应用:
 * When `spacerKey` is given, only reachable while the home screen is being
 * edited and the spacer is still in the draft; submitting swaps the spacer for
 * the new link app. When `spacerKey` is omitted (manual add), submitting
 * creates the link app and adds it to the board.
 */
export function SpacerPage({ spacerKey }: { spacerKey?: string }) {
  const edit = useStore((s) => s.edit)
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [icon, setIcon] = useState('')
  const [desc, setDesc] = useState('')
  const [nameErr, setNameErr] = useState(false)
  const [urlErr, setUrlErr] = useState(false)
  const [busy, setBusy] = useState(false)

  const spacerGone =
    spacerKey !== undefined &&
    (edit === null || !edit.draft.items.some((it) => it.key === spacerKey && it.kind === 'spacer'))
  if (spacerGone) return <p className="st-note">这个留白块已经不在正在编辑的主屏上了。</p>

  const create = (): void => {
    const n = name.trim()
    const u = url.trim()
    const badName = !validLinkName(n)
    const badUrl = !validLinkUrl(u)
    setNameErr(badName)
    setUrlErr(badUrl)
    if (badName || badUrl || busy) return
    setBusy(true)
    void api
      .addLink({ name: n, url: u, icon: icon || undefined, description: desc.trim() || undefined })
      .then(async (app) => {
        if (spacerKey !== undefined) {
          const draft = getState().edit?.draft
          const swapped = draft === undefined ? null : replaceSpacerWithApp(draft, spacerKey, app.id)
          if (swapped !== null) {
            updateDraft(() => swapped.draft)
            setUI({ focusKey: swapped.key })
          }
          await refreshApps()
        } else {
          markAdopted(app.id)
          await refreshApps()
          addFromLibrary({ kind: 'app', appId: app.id })
        }
        closeSettings()
        showToast(`已创建「${app.name}」`)
      })
      .catch((e: unknown) => {
        setBusy(false)
        if (e instanceof ApiError && e.code === 'invalid_url') setUrlErr(true)
        else if (e instanceof ApiError && e.code === 'invalid_argument') setNameErr(true)
        else toastError(e)
      })
  }

  return (
    <>
      <p className="st-note">
        {spacerKey !== undefined
          ? '填好名称和地址，这个留白块就会变成一个打开该地址的应用。'
          : '填好名称和地址，创建一个打开该地址的应用并添加到主屏。'}
      </p>
      <div className="st-card st-form">
        <div className="st-frow">
          <label htmlFor="sp-name">名称</label>
          <div className="st-field st-fld">
            <input
              id="sp-name"
              className="st-inp"
              maxLength={40}
              value={name}
              aria-invalid={nameErr || undefined}
              onChange={(e) => {
                setName(e.target.value)
                setNameErr(false)
              }}
            />
            {nameErr && <div className="st-fe">名称需要 1–40 个字</div>}
          </div>
        </div>
        <div className="st-frow">
          <label htmlFor="sp-url">地址</label>
          <div className="st-field st-fld">
            <input
              id="sp-url"
              className="st-inp"
              placeholder="http://192.168.1.10:8096/"
              value={url}
              aria-invalid={urlErr || undefined}
              onChange={(e) => {
                setUrl(e.target.value)
                setUrlErr(false)
              }}
            />
            {urlErr && <div className="st-fe">填完整的 http(s) 地址，例如 http://192.168.1.10:8096/</div>}
          </div>
        </div>
        <div className="st-frow">
          <div className="st-lb">图标</div>
          <div className="st-field">
            <IconPicker value={icon} onChange={setIcon} />
          </div>
        </div>
        <div className="st-frow">
          <label htmlFor="sp-desc">说明</label>
          <div className="st-field">
            <input id="sp-desc" className="st-inp" value={desc} onChange={(e) => setDesc(e.target.value)} />
          </div>
        </div>
      </div>
      <div className="st-actions">
        <button type="button" className="btn pri" disabled={busy} onClick={create}>
          {busy ? '正在创建…' : '创建应用'}
        </button>
      </div>
    </>
  )
}
