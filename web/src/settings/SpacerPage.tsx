import { useId, useState } from 'react'
import { t, useLocale } from '../i18n'
import { markAdopted } from '../edit/add'
import { addFromLibrary } from '../edit/session'
import { replaceSpacerWithApp } from '../grid/order'
import { api, ApiError } from '../lib/api'
import { copyAsyncText } from '../lib/clipboard'
import type { Integration, IntegrationAuthKind, IntegrationKind, PreviewOrientation } from '../lib/types'
import { pageSecure, previewMixed } from '../lib/widget'
import { toastError } from '../panels/revert'
import { closeSettings, getState, refreshApps, setUI, showToast, updateDraft, useStore } from '../state/store'
import './app-page.css'
import { IconPicker } from './IconPicker'
import {
  buildNewLinkRequest,
  integrationAuthLabel,
  integrationKindLabel,
  integrationKindOf,
  removeIntegration,
  replaceIntegration,
  validIntegration,
} from './appform'
import { ApiIcon, CodeIcon, CopyIcon } from './icons'
import { Footnote, Lead, LeadRight, SectionHead } from './parts'
import {
  PREVIEW_ORIENTATIONS,
  previewMixedText,
  previewRefused,
  previewRefusedText,
} from './preview'
import { EyeIcon } from './widgeticons'

interface IntForm {
  index: number
  kind: IntegrationKind
  name: string
  url: string
  target: string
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
  useLocale()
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
  if (spacerGone) return <p className="st-note">{t('spacer.gone')}</p>

  const openAdd = (): void => {
    setFormErr(null)
    setForm({
      index: integrations.length,
      kind: 'api',
      name: '',
      url: '',
      target: '',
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
    const kind = integrationKindOf(it)
    setForm({
      index: i,
      kind,
      name: it.name,
      url: it.url ?? '',
      target: it.target ?? '',
      note: it.note ?? '',
      authKind: kind === 'api' ? (it.auth_kind || 'none') : 'none',
      authName: kind === 'api' ? (it.auth_name ?? '') : '',
      key: kind === 'api' ? (it.key ?? '') : '',
    })
  }

  const saveIntForm = (): void => {
    if (form === null) return
    const note = form.note.trim()
    let item: Integration
    if (form.kind !== 'api') {
      item = { kind: form.kind, name: form.name.trim() }
      const target = form.target.trim()
      if (target !== '') item.target = target
      if (note !== '') item.note = note
    } else {
      item = { name: form.name.trim(), auth_kind: form.authKind }
      const u = form.url.trim()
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

  const copyAgentCreate = (): void => {
    void copyAsyncText(() => api.agentConnect().then((info) => info.publish_prompt))
      .then(({ ok, text }) => {
        if (ok) showToast(t('home.empty.promptCopied'))
        else showToast(t('common.copyFailedRetry'), { copyable: true, copyText: text })
      })
      .catch(toastError)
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
        showToast(t('spacer.created', { name: app.name }))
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
          ? t('spacer.introSpacer')
          : t('spacer.introManual')}
      </p>

      {spacerKey === undefined && (
        <section>
          <div className="st-card">
            <Lead
              icon={<CodeIcon />}
              title={t('spacer.agentTitle')}
              desc={t('spacer.agentDesc')}
              end
              right={
                <LeadRight>
                  <button type="button" className="btn sm pri" onClick={copyAgentCreate}>
                    <CopyIcon />
                    {t('spacer.agentBtn')}
                  </button>
                </LeadRight>
              }
            />
          </div>
        </section>
      )}

      <section>
        <SectionHead title={t('spacer.basicInfo')} />
        <div className="st-card st-form">
          <div className="st-frow">
            <label htmlFor="sp-name">{t('spacer.name')}</label>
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
              {nameErr && <div className="st-fe">{t('spacer.nameErr')}</div>}
            </div>
          </div>
          <div className="st-frow">
            <div className="st-lb">{t('spacer.icon')}</div>
            <div className="st-field">
              <IconPicker value={icon} onChange={setIcon} />
            </div>
          </div>
          <div className="st-frow">
            <label htmlFor="sp-local-url">{t('spacer.lanUrl')}</label>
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
              {localErr && <div className="st-fe">{t('spacer.lanUrlErr')}</div>}
            </div>
          </div>
          <div className="st-frow">
            <label htmlFor="sp-remote-url">{t('spacer.remoteUrl')}</label>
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
                <div className="st-fe">{t('spacer.remoteUrlErr')}</div>
              ) : needOneUrl ? (
                <div className="st-fe">{t('spacer.needOneUrl')}</div>
              ) : (
                <div className="st-subhint">{t('spacer.urlHint')}</div>
              )}
            </div>
          </div>
          <div className="st-frow">
            <label htmlFor="sp-desc">{t('spacer.desc')}</label>
            <div className="st-field">
              <input
                id="sp-desc"
                className="st-inp"
                placeholder={t('spacer.descPlaceholder')}
                value={desc}
                onChange={(e) => setDesc(e.target.value)}
              />
            </div>
          </div>
        </div>
      </section>

      <section>
        <SectionHead title={t('previewSec.title')} meta={t('spacer.previewMeta')} />
        <div className="st-card">
          <Lead icon={<EyeIcon />} title={t('previewSec.interactive')} desc={t('spacer.previewDesc')} />
          <div className="st-form">
            <div className="st-frow">
              <label htmlFor="sp-preview-url">{t('previewSec.urlLabel')}</label>
              <div className="st-field st-fld">
                <input
                  id="sp-preview-url"
                  className="st-inp"
                  inputMode="url"
                  placeholder={t('previewSec.urlPlaceholder')}
                  value={previewUrl}
                  aria-invalid={previewErr || isPreviewRefused || undefined}
                  onChange={(e) => {
                    setPreviewUrl(e.target.value)
                    setPreviewErr(false)
                    setPreviewRefusedUrl(null)
                  }}
                />
                {previewErr ? (
                  <div className="st-fe">{t('spacer.lanUrlErr')}</div>
                ) : isPreviewRefused ? (
                  <div className="st-fe">{previewRefusedText()}</div>
                ) : mixedPreview ? (
                  <div className="st-fe">{previewMixedText()}</div>
                ) : (
                  <div className="st-subhint">{t('spacer.previewHint')}</div>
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
          title={t('int.title')}
          right={
            <button
              type="button"
              className="btn sm"
              aria-expanded={form !== null}
              onClick={form === null ? openAdd : () => setForm(null)}
            >
              {form !== null ? t('bark.collapse') : t('int.addSource')}
            </button>
          }
        />
        <div className="st-card">
          {integrations.length === 0 && (
            <Lead
              icon={<ApiIcon />}
              title={t('int.emptyTitle')}
              desc={t('int.emptyDesc')}
            />
          )}
          {integrations.map((it, i) => {
            const kind = integrationKindOf(it)
            const kindText = integrationKindLabel(kind)
            const authText = integrationAuthLabel({
              kind: it.kind,
              auth_kind: it.auth_kind,
              auth_name: it.auth_name,
              key_hint: it.key ? t('int.keyEntered') : undefined,
            })
            const primaryValue = kind === 'api' ? (it.url ?? '') : (it.target ?? '')
            return (
              <div key={`${i}:${it.name}`} className="st-rowb">
                <div className="st-tx">
                  <div className="st-tt">
                    <span className="st-nm">{it.name}</span>
                    <span className={`ap-int-kind ${kind}`}>{kindText}</span>
                    {authText !== '' && <span className="ap-int-badge">{authText}</span>}
                  </div>
                  <div className="st-ds st-int-name">
                    {primaryValue !== '' && <code>{primaryValue}</code>}
                    {primaryValue !== '' && (it.note ?? '') !== '' && <span aria-hidden="true">·</span>}
                    {(it.note ?? '') !== '' && <span>{it.note}</span>}
                  </div>
                </div>
                <div className="st-vv">
                  <button type="button" className="btn sm" onClick={() => openEdit(i)}>
                    {t('common.edit')}
                  </button>
                  <button type="button" className="btn sm danger" onClick={() => removeOne(i)}>
                    {t('common.delete')}
                  </button>
                </div>
              </div>
            )
          })}
          {form !== null && (
            <div className="st-sub ap-form">
              <label className="st-detail-line" htmlFor="sp-int-kind">
                <span className="st-lb">{t('int.kindLabel')}</span>
                <select
                  id="sp-int-kind"
                  className="st-inp"
                  value={form.kind}
                  onChange={(e) => {
                    const nextKind = e.target.value as IntegrationKind
                    setFormErr(null)
                    if (nextKind === 'api') {
                      setForm({ ...form, kind: nextKind })
                    } else {
                      setForm({ ...form, kind: nextKind, url: '', authKind: 'none', authName: '', key: '' })
                    }
                  }}
                >
                  <option value="api">{t('int.optApi')}</option>
                  <option value="cli">{t('int.optCli')}</option>
                  <option value="local">{t('int.optLocal')}</option>
                </select>
              </label>
              <label className="st-detail-line" htmlFor="sp-int-name">
                <span className="st-lb">{t('spacer.name')}</span>
                <input
                  id="sp-int-name"
                  className="st-inp"
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  placeholder={form.kind === 'cli' ? t('int.namePlaceholderCli') : form.kind === 'local' ? t('int.namePlaceholderLocal') : t('int.namePlaceholderApi')}
                />
              </label>
              {form.kind === 'api' ? (
                <>
                  <label className="st-detail-line" htmlFor="sp-int-url">
                    <span className="st-lb">{t('int.urlLabel')}</span>
                    <input
                      id="sp-int-url"
                      className="st-inp"
                      value={form.url}
                      onChange={(e) => setForm({ ...form, url: e.target.value })}
                      placeholder={t('int.urlPlaceholder')}
                    />
                  </label>
                  <label className="st-detail-line" htmlFor="sp-int-auth-kind">
                    <span className="st-lb">{t('int.authKind')}</span>
                    <select
                      id="sp-int-auth-kind"
                      className="st-inp"
                      value={form.authKind}
                      onChange={(e) => setForm({ ...form, authKind: e.target.value as IntegrationAuthKind })}
                    >
                      <option value="none">{t('int.authNone')}</option>
                      <option value="bearer">Bearer Token</option>
                      <option value="header">{t('int.authHeader')}</option>
                      <option value="query">{t('int.authQuery')}</option>
                    </select>
                  </label>
                  {(form.authKind === 'header' || form.authKind === 'query') && (
                    <label className="st-detail-line" htmlFor="sp-int-auth-name">
                      <span className="st-lb">{form.authKind === 'header' ? t('int.headerName') : t('int.paramName')}</span>
                      <input
                        id="sp-int-auth-name"
                        className="st-inp"
                        value={form.authName}
                        onChange={(e) => setForm({ ...form, authName: e.target.value })}
                        placeholder={form.authKind === 'header' ? t('int.headerPlaceholder') : t('int.paramPlaceholder')}
                      />
                    </label>
                  )}
                  {form.authKind !== 'none' && (
                    <label className="st-detail-line" htmlFor="sp-int-key">
                      <span className="st-lb">{t('int.apiKey')}</span>
                      <input
                        id="sp-int-key"
                        type="password"
                        autoComplete="new-password"
                        className="st-inp"
                        value={form.key}
                        onChange={(e) => setForm({ ...form, key: e.target.value })}
                        placeholder={t('int.keyCreatePlaceholder')}
                      />
                    </label>
                  )}
                </>
              ) : (
                <label className="st-detail-line" htmlFor="sp-int-target">
                  <span className="st-lb">{form.kind === 'cli' ? t('int.targetCli') : t('int.targetLocal')}</span>
                  <input
                    id="sp-int-target"
                    className="st-inp"
                    value={form.target}
                    onChange={(e) => setForm({ ...form, target: e.target.value })}
                    placeholder={form.kind === 'cli' ? t('int.targetPlaceholderCli') : t('int.targetPlaceholderLocal')}
                  />
                </label>
              )}
              <label className="st-detail-line" htmlFor="sp-int-note">
                <span className="st-lb">{t('spacer.desc')}</span>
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
                  {t('common.save')}
                </button>
                <button type="button" className="btn sm" onClick={() => setForm(null)}>
                  {t('common.cancel')}
                </button>
              </div>
            </div>
          )}
        </div>
        <Footnote>{t('int.footnote')}</Footnote>
      </section>

      <div className="st-actions">
        <button type="button" className="btn pri" disabled={busy} onClick={create}>
          {busy ? t('spacer.creating') : t('spacer.createBtn')}
        </button>
      </div>
    </div>
  )
}
