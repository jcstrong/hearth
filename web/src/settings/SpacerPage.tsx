import { useId, useState } from 'react'
import { markAdopted } from '../edit/add'
import { addFromLibrary } from '../edit/session'
import { replaceSpacerWithApp } from '../grid/order'
import { api, ApiError } from '../lib/api'
import type { Integration, IntegrationAuthKind, PreviewOrientation } from '../lib/types'
import { pageSecure, previewMixed } from '../lib/widget'
import { toastError } from '../panels/revert'
import { closeSettings, getState, refreshApps, setUI, showToast, updateDraft, useStore } from '../state/store'
import './app-page.css'
import { IconPicker } from './IconPicker'
import {
  buildNewLinkRequest,
  integrationAuthLabel,
  removeIntegration,
  replaceIntegration,
  validIntegration,
} from './appform'
import { ApiIcon } from './icons'
import { Footnote, Lead, SectionHead } from './parts'
import {
  PREVIEW_MIXED_TEXT,
  PREVIEW_ORIENTATIONS,
  PREVIEW_REFUSED_TEXT,
  previewRefused,
} from './preview'
import { EyeIcon } from './widgeticons'

interface IntForm {
  index: number
  name: string
  url: string
  note: string
  authKind: IntegrationAuthKind
  authName: string
  key: string
}

/**
 * 设置 › 把留白块变成应用 / 手动添加应用:
 * When `spacerKey` is given, only reachable while the home screen is being
 * edited and the spacer is still in the draft; submitting swaps the spacer for
 * the new link app. When `spacerKey` is omitted (manual add), submitting
 * creates the link app and adds it to the board.
 */
export function SpacerPage({ spacerKey }: { spacerKey?: string }) {
  const edit = useStore((s) => s.edit)
  const segId = useId()

  const [name, setName] = useState('')
  const [localUrl, setLocalUrl] = useState('')
  const [remoteUrl, setRemoteUrl] = useState('')
  const [icon, setIcon] = useState('')
  const [desc, setDesc] = useState('')

  const [previewUrl, setPreviewUrl] = useState('')
  const [previewOrientation, setPreviewOrientation] = useState<PreviewOrientation>('auto')
  const [previewRefusedUrl, setPreviewRefusedUrl] = useState<string | null>(null)

  const [integrations, setIntegrations] = useState<Integration[]>([])
  const [form, setForm] = useState<IntForm | null>(null)
  const [formErr, setFormErr] = useState<string | null>(null)

  const [nameErr, setNameErr] = useState(false)
  const [localErr, setLocalErr] = useState(false)
  const [remoteErr, setRemoteErr] = useState(false)
  const [needOneUrl, setNeedOneUrl] = useState(false)
  const [previewErr, setPreviewErr] = useState(false)
  const [busy, setBusy] = useState(false)

  const spacerGone =
    spacerKey !== undefined &&
    (edit === null || !edit.draft.items.some((it) => it.key === spacerKey && it.kind === 'spacer'))
  if (spacerGone) return <p className="st-note">这个留白块已经不在正在编辑的主屏上了。</p>

  const openAdd = (): void => {
    setFormErr(null)
    setForm({
      index: integrations.length,
      name: '',
      url: '',
      note: '',
      authKind: 'none',
      authName: '',
      key: '',
    })
  }

  const openEdit = (i: number): void => {
    const it = integrations[i]
    if (it === undefined) return
    setFormErr(null)
    setForm({
      index: i,
      name: it.name,
      url: it.url ?? '',
      note: it.note ?? '',
      authKind: it.auth_kind || 'none',
      authName: it.auth_name ?? '',
      key: it.key ?? '',
    })
  }

  const saveIntForm = (): void => {
    if (form === null) return
    const item: Integration = { name: form.name.trim(), auth_kind: form.authKind }
    const u = form.url.trim()
    const note = form.note.trim()
    const authName = form.authName.trim()
    const key = form.key.trim()
    if (u !== '') item.url = u
    if (note !== '') item.note = note
    if ((form.authKind === 'header' || form.authKind === 'query') && authName !== '') {
      item.auth_name = authName
    }
    if (form.authKind !== 'none' && key !== '') {
      item.key = key
    }
    const err = validIntegration(item)
    if (err !== null) {
      setFormErr(err)
      return
    }
    setIntegrations((list) => replaceIntegration(list, form.index, item))
    setForm(null)
    setFormErr(null)
  }

  const removeOne = (i: number): void => {
    setIntegrations((list) => removeIntegration(list, i))
  }

  const trimmedPreview = previewUrl.trim()
  const mixedPreview =
    trimmedPreview !== '' &&
    previewMixed(
      { preview_url: trimmedPreview, kind: 'link', source: 'manual' },
      window.location.hostname,
      pageSecure(),
      window.location.origin,
    )
  const isPreviewRefused = previewRefusedUrl !== null && previewRefusedUrl === trimmedPreview

  const create = (): void => {
    if (busy) return
    const built = buildNewLinkRequest({
      name,
      localUrl,
      remoteUrl,
      icon,
      description: desc,
      previewUrl,
      previewOrientation,
      integrations,
    })
    if (!built.ok) {
      setNameErr(built.errors.name)
      setLocalErr(built.errors.localUrl)
      setRemoteErr(built.errors.remoteUrl)
      setNeedOneUrl(built.errors.needOneUrl)
      setPreviewErr(built.errors.previewUrl)
      return
    }
    setNameErr(false)
    setLocalErr(false)
    setRemoteErr(false)
    setNeedOneUrl(false)
    setPreviewErr(false)
    setPreviewRefusedUrl(null)
    setBusy(true)
    void api
      .addLink(built.req)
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
        if (previewRefused(e)) {
          setPreviewRefusedUrl(trimmedPreview)
          return
        }
        if (e instanceof ApiError && e.code === 'invalid_url') {
          if (e.message.startsWith('preview_')) setPreviewErr(true)
          else if (localUrl.trim() !== '') setLocalErr(true)
          else setRemoteErr(true)
          return
        }
        if (e instanceof ApiError && e.code === 'invalid_argument') setNameErr(true)
        else toastError(e)
      })
  }

  return (
    <div className="st-page-app">
      <p className="st-note">
        {spacerKey !== undefined
          ? '填好名称和地址，这个留白块就会变成一个打开该地址的应用。'
          : '填好名称和地址，创建一个打开该地址的应用并添加到主屏。'}
      </p>

      <section>
        <SectionHead title="基本信息" />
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
            <div className="st-lb">图标</div>
            <div className="st-field">
              <IconPicker value={icon} onChange={setIcon} />
            </div>
          </div>
          <div className="st-frow">
            <label htmlFor="sp-local-url">局域网地址</label>
            <div className="st-field st-fld">
              <input
                id="sp-local-url"
                className="st-inp"
                inputMode="url"
                placeholder="http://192.168.1.10:8096/"
                value={localUrl}
                aria-invalid={localErr || needOneUrl || undefined}
                onChange={(e) => {
                  setLocalUrl(e.target.value)
                  setLocalErr(false)
                  setNeedOneUrl(false)
                }}
              />
              {localErr && <div className="st-fe">填完整的 http(s) 地址，例如 http://192.168.1.10:8096/</div>}
            </div>
          </div>
          <div className="st-frow">
            <label htmlFor="sp-remote-url">远程地址</label>
            <div className="st-field st-fld">
              <input
                id="sp-remote-url"
                className="st-inp"
                inputMode="url"
                placeholder="https://…"
                value={remoteUrl}
                aria-invalid={remoteErr || needOneUrl || undefined}
                onChange={(e) => {
                  setRemoteUrl(e.target.value)
                  setRemoteErr(false)
                  setNeedOneUrl(false)
                }}
              />
              {remoteErr ? (
                <div className="st-fe">填完整的 http(s) 地址，例如 https://example.ts.net/</div>
              ) : needOneUrl ? (
                <div className="st-fe">局域网地址和远程地址至少填一个</div>
              ) : (
                <div className="st-subhint">局域网和远程地址至少填一个；Hearth 会按当前访问环境自动选择</div>
              )}
            </div>
          </div>
          <div className="st-frow">
            <label htmlFor="sp-desc">说明</label>
            <div className="st-field">
              <input
                id="sp-desc"
                className="st-inp"
                placeholder="简短说明这个应用的用途"
                value={desc}
                onChange={(e) => setDesc(e.target.value)}
              />
            </div>
          </div>
        </div>
      </section>

      <section>
        <SectionHead title="预览" meta="空格 / 右键 / 长按触发" />
        <div className="st-card">
          <Lead icon={<EyeIcon />} title="交互预览" desc="可选；未设置时，空格预览显示应用卡片" />
          <div className="st-form">
            <div className="st-frow">
              <label htmlFor="sp-preview-url">预览地址</label>
              <div className="st-field st-fld">
                <input
                  id="sp-preview-url"
                  className="st-inp"
                  inputMode="url"
                  placeholder="填写后空格预览将显示该交互页面"
                  value={previewUrl}
                  aria-invalid={previewErr || isPreviewRefused || undefined}
                  onChange={(e) => {
                    setPreviewUrl(e.target.value)
                    setPreviewErr(false)
                    setPreviewRefusedUrl(null)
                  }}
                />
                {previewErr ? (
                  <div className="st-fe">填完整的 http(s) 地址，例如 http://192.168.1.10:8096/</div>
                ) : isPreviewRefused ? (
                  <div className="st-fe">{PREVIEW_REFUSED_TEXT}</div>
                ) : mixedPreview ? (
                  <div className="st-fe">{PREVIEW_MIXED_TEXT}</div>
                ) : (
                  <div className="st-subhint">可与打开地址不同；若目标页面禁止嵌入，保存时会提示</div>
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
                    aria-checked={previewOrientation === o.value}
                    onClick={() => setPreviewOrientation(o.value)}
                  >
                    {o.label}
                  </button>
                ))}
              </div>
            </div>
          </div>
        </div>
      </section>

      <section>
        <SectionHead
          title="集成的 API"
          right={
            <button
              type="button"
              className="btn sm"
              aria-expanded={form !== null}
              onClick={form === null ? openAdd : () => setForm(null)}
            >
              {form !== null ? '收起' : '添加 API'}
            </button>
          }
        />
        <div className="st-card">
          {integrations.length === 0 && (
            <Lead
              icon={<ApiIcon />}
              title="还没有登记"
              desc="把上游 API 地址和密钥托管在这里，agent 开发组件和预览时不用硬编码密钥"
            />
          )}
          {integrations.map((it, i) => {
            const authText = integrationAuthLabel({
              auth_kind: it.auth_kind,
              auth_name: it.auth_name,
              key_hint: it.key ? '已填密钥' : undefined,
            })
            return (
              <div key={`${i}:${it.name}`} className="st-rowb">
                <div className="st-tx">
                  <div className="st-tt">
                    <span className="st-nm">{it.name}</span>
                    {authText !== '' && <span className="ap-int-badge">{authText}</span>}
                  </div>
                  <div className="st-ds st-int-name">
                    {(it.url ?? '') !== '' && <code>{it.url}</code>}
                    {(it.url ?? '') !== '' && (it.note ?? '') !== '' && <span aria-hidden="true">·</span>}
                    {(it.note ?? '') !== '' && <span>{it.note}</span>}
                  </div>
                </div>
                <div className="st-vv">
                  <button type="button" className="btn sm" onClick={() => openEdit(i)}>
                    编辑
                  </button>
                  <button type="button" className="btn sm danger" onClick={() => removeOne(i)}>
                    删除
                  </button>
                </div>
              </div>
            )
          })}
          {form !== null && (
            <div className="st-sub ap-form">
              <label className="st-detail-line" htmlFor="sp-int-name">
                <span className="st-lb">名称</span>
                <input
                  id="sp-int-name"
                  className="st-inp"
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  placeholder="例如 plex 或 immich"
                />
              </label>
              <label className="st-detail-line" htmlFor="sp-int-url">
                <span className="st-lb">地址</span>
                <input
                  id="sp-int-url"
                  className="st-inp"
                  value={form.url}
                  onChange={(e) => setForm({ ...form, url: e.target.value })}
                  placeholder="https://或http:// 根地址（不含 ?）"
                />
              </label>
              <label className="st-detail-line" htmlFor="sp-int-auth-kind">
                <span className="st-lb">鉴权方式</span>
                <select
                  id="sp-int-auth-kind"
                  className="st-inp"
                  value={form.authKind}
                  onChange={(e) => setForm({ ...form, authKind: e.target.value as IntegrationAuthKind })}
                >
                  <option value="none">无密钥</option>
                  <option value="bearer">Bearer Token</option>
                  <option value="header">自定义请求头</option>
                  <option value="query">URL 查询参数</option>
                </select>
              </label>
              {(form.authKind === 'header' || form.authKind === 'query') && (
                <label className="st-detail-line" htmlFor="sp-int-auth-name">
                  <span className="st-lb">{form.authKind === 'header' ? '请求头名' : '参数名'}</span>
                  <input
                    id="sp-int-auth-name"
                    className="st-inp"
                    value={form.authName}
                    onChange={(e) => setForm({ ...form, authName: e.target.value })}
                    placeholder={form.authKind === 'header' ? '例如 X-Api-Key 或 X-Plex-Token' : '例如 X-Plex-Token'}
                  />
                </label>
              )}
              {form.authKind !== 'none' && (
                <label className="st-detail-line" htmlFor="sp-int-key">
                  <span className="st-lb">API 密钥</span>
                  <input
                    id="sp-int-key"
                    type="password"
                    autoComplete="new-password"
                    className="st-inp"
                    value={form.key}
                    onChange={(e) => setForm({ ...form, key: e.target.value })}
                    placeholder="仅服务端保存，创建后只显示掩码"
                  />
                </label>
              )}
              <label className="st-detail-line" htmlFor="sp-int-note">
                <span className="st-lb">说明</span>
                <input
                  id="sp-int-note"
                  className="st-inp"
                  value={form.note}
                  onChange={(e) => setForm({ ...form, note: e.target.value })}
                />
              </label>
              {formErr !== null && (
                <div className="st-detail-line">
                  <span className="st-fe">{formErr}</span>
                </div>
              )}
              <div className="st-actions">
                <button type="button" className="btn sm pri" onClick={saveIntForm}>
                  保存
                </button>
                <button type="button" className="btn sm" onClick={() => setForm(null)}>
                  取消
                </button>
              </div>
            </div>
          )}
        </div>
        <Footnote>密钥只保存在服务端，不会写入提示词、变更快照或前端代码；agent 可通过 agent 接口调试，托管组件通过同源只读代理访问。</Footnote>
      </section>

      <div className="st-actions">
        <button type="button" className="btn pri" disabled={busy} onClick={create}>
          {busy ? '正在创建…' : '创建应用'}
        </button>
      </div>
    </div>
  )
}
