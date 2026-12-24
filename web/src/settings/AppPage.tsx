import {
  Fragment,
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
  type Dispatch,
  type RefObject,
  type SetStateAction,
} from 'react'
import { createPortal } from 'react-dom'
import { t, useLocale } from '../i18n'
import { tierFor } from '../grid/device'
import { openPreview } from '../home/keyboard'
import { AppIcon } from '../icon/AppIcon'
import { api } from '../lib/api'
import { copyAsyncText, copyText } from '../lib/clipboard'
import { openApp } from '../lib/open'
import type { AppContext, AppMetaPatch, HomeApp, Integration, IntegrationAuthKind, IntegrationKind, WidgetDecl, WidgetSize } from '../lib/types'
import { servesSize, widgetFor } from '../lib/widget'
import { errorLine, revertAndRefresh, toastError } from '../panels/revert'
import { onServerEvent, openSettings, refreshApps, showToast, useStore } from '../state/store'
import { Picker, type PickerHandle, type PickerSave } from '../widget/Picker'
import './app-page.css'
import {
  ROTATE_CONFIRM,
  deleteConfirmBody,
  deleteConfirmTitle,
  heroMeta,
  infoRows,
  integrationAuthLabel,
  integrationKindLabel,
  integrationKindOf,
  keyHintText,
  kindLabel,
  muteChoice,
  muteStatus,
  muteUntil as muteUntilOf,
  mutedUntilOf,
  removeIntegration,
  replaceIntegration,
  rotateConfirmTitle,
  sourceLabel,
  validIntegration,
  validLinkName,
  validLinkUrl,
  type MuteChoice,
} from './appform'
import { AddressRail } from './AddressRail'
import { IconPicker } from './IconPicker'
import { ApiIcon, BellIcon, CopyIcon, ExternalIcon, InfoIcon } from './icons'
import { Footnote, Lead, SectionHead } from './parts'
import { PreviewSection } from './PreviewSection'
import { previewRefused, regionAddress, supportsPreview, type PreviewSave } from './preview'
import { kindOf, regionDecl, regionName, removeWidgetBody, removedWidgetText, sourceText } from './widgetrows'
import { WidgetsSection } from './WidgetsSection'

// 设置 › 应用详情. The page keeps its own AppContext (the store holds only
// state shared across screens) and refetches it on apps.changed. The outer
// component owns everything that must live as long as the page — the context,
// the confirm overlays, the picker and their Esc handling — while the body
// below renders the sections once a context is there.

/** How long the 撤销 of a widget change stays to be taken. */
const UNDO_MS = 10_000

/** The sizes the page lists, smallest first. */
const SIZE_ORDER: readonly WidgetSize[] = ['s', 'm', 'l', 'xl']

/** What the confirm overlay is asking; null when it is not open. */
type Confirm = { kind: 'delete' } | { kind: 'rotate' } | { kind: 'remove-widget'; decl: WidgetDecl }

// Esc must close the picker, and a confirm, before it closes the settings
// window. Both this page and the window's frame listen on window in the
// capture phase, where only registration order decides who runs first — so
// this listener is installed once at module load, which always precedes the
// frame's own (registered when the window mounts), and forwards to whichever
// overlay is currently open. Not imported by any test, so window always
// exists here.
let escSink: ((e: KeyboardEvent) => void) | null = null
window.addEventListener(
  'keydown',
  (e) => {
    if (escSink !== null) escSink(e)
  },
  true,
)

const MUTE_SEGMENTS = [
  { value: 'off', get label() { return t('notifySettings.muteOff') } },
  { value: '1h', get label() { return t('notifySettings.mute1h') } },
  { value: '8h', get label() { return t('notifySettings.mute8h') } },
  { value: 'forever', get label() { return t('notifySettings.muteForever') } },
] as const

/** Copies and says so; a copy that did not work says that too. */
function copy(text: string, done = t('common.copied')): void {
  void copyText(text).then((ok) => showToast(ok ? done : t('menu.copyFailed')))
}

export function AppPage({ appId }: { appId: string }) {
  useLocale()
  const [ctx, setCtx] = useState<AppContext | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [confirm, setConfirm] = useState<Confirm | null>(null)
  const [picker, setPicker] = useState<{ size: WidgetSize } | null>(null)
  const [stEl, setStEl] = useState<HTMLElement | null>(null)
  const [newKey, setNewKey] = useState<string | null>(null)
  const confirmRef = useRef<Confirm['kind'] | null>(null)
  const pickerRef = useRef<PickerHandle | null>(null)
  const cancelRef = useRef<HTMLButtonElement>(null)
  const seq = useRef(0)
  const dlgTitleId = useId()

  const load = useCallback(async (): Promise<void> => {
    const my = ++seq.current
    try {
      const c = await api.appContext(appId)
      if (my === seq.current) {
        setCtx(c)
        setError(null)
      }
    } catch (e) {
      if (my === seq.current) setError(errorLine(e))
    }
  }, [appId])

  useEffect(() => {
    void load()
  }, [load])
  useEffect(
    () =>
      onServerEvent((e) => {
        if (e.type === 'apps.changed') void load()
      }),
    [load],
  )

  // Esc closes the topmost of this page's overlays before it closes the
  // settings window. Both they and the window's frame listen on window in the
  // capture phase, where only registration order decides who runs first — so
  // this listener is installed once at module load, which always precedes the
  // frame's own (registered when the window mounts), and forwards to whichever
  // overlay is currently open: the picker first, then a confirm.
  useEffect(() => {
    escSink = (e: KeyboardEvent): void => {
      if (e.key !== 'Escape') return
      if (picker !== null) {
        e.preventDefault()
        e.stopPropagation()
        e.stopImmediatePropagation()
        // The picker reads Escape itself: a colour being picked ends first, and only then the picker.
        if (pickerRef.current) pickerRef.current.escape()
        else setPicker(null)
        return
      }
      if (confirmRef.current === null) return
      e.preventDefault()
      e.stopPropagation()
      e.stopImmediatePropagation()
      confirmRef.current = null
      setConfirm(null)
    }
    return () => {
      escSink = null
    }
  }, [picker])
  useEffect(
    () => {
      if (confirm !== null) cancelRef.current?.focus({ preventScroll: true })
    },
    [confirm],
  )

  const openConfirm = (ask: Confirm): void => {
    confirmRef.current = ask.kind
    setConfirm(ask)
  }
  const closeConfirm = (): void => {
    confirmRef.current = null
    setConfirm(null)
  }

  /** Undoes a change of this app through the change log, then shows the app as it is now. */
  const undo = (changeId: string, cascade: boolean): void => {
    void revertAndRefresh(changeId, cascade)
      .then(() => load())
      .catch(toastError)
  }
  const removeWidget = (decl: WidgetDecl): void => {
    const said = removedWidgetText(decl)
    closeConfirm()
    void api
      .removeWidget(appId, decl.name)
      .then((res) => {
        setCtx((c) => (c !== null && c.app.id === appId ? { ...c, app: res.result } : c))
        const changeId = res.change_id
        showToast(said, changeId ? { actionLabel: t('menu.undo'), timeout: UNDO_MS, onAction: () => undo(changeId, false) } : {})
      })
      .catch(toastError)
  }

  const doRotate = (): void => {
    closeConfirm()
    void api
      .rotateNotifyKey(appId)
      .then((res) => setNewKey(res.notify_key))
      .catch(toastError)
  }
  const doDelete = (): void => {
    const name = ctx?.app.name ?? ''
    closeConfirm()
    void api
      .deleteApp(appId)
      .then(async () => {
        await refreshApps()
        openSettings({ page: 'general' })
        showToast(t('edit.lib.deletedApp', { name }))
      })
      .catch(toastError)
  }

  if (ctx === null)
    return (
      <div className="st-page-app">
        <p className="st-note">{error ?? t('common.loading')}</p>
      </div>
    )
  return (
    <div className="st-page-app">
      <AppPageBody
        key={ctx.app.id}
        ctx={ctx}
        setCtx={setCtx}
        reload={load}
        onSt={setStEl}
        newKey={newKey}
        onAskDelete={() => openConfirm({ kind: 'delete' })}
        onAskRotate={() => openConfirm({ kind: 'rotate' })}
        // A declaration that serves one size goes at once (撤销 is in the toast); one that serves several asks first, naming them.
        onAskRemove={(decl) => (decl.sizes.length > 1 ? openConfirm({ kind: 'remove-widget', decl }) : removeWidget(decl))}
        picker={picker}
        pickerRef={pickerRef}
        onPick={setPicker}
        undo={undo}
      />
      {confirm !== null &&
        stEl !== null &&
        createPortal(
          <div className="st-confirm">
            <div className="st-dlg" role="dialog" aria-modal="true" aria-labelledby={dlgTitleId}>
              <h4 id={dlgTitleId}>{confirmTitle(confirm)}</h4>
              {confirm.kind === 'delete' ? (
                <p>{deleteConfirmBody(ctx.app.name)}</p>
              ) : confirm.kind === 'rotate' ? (
                ROTATE_CONFIRM.map((para) => (
                  <p key={para.lead}>
                    <b>{para.lead}</b>
                    {para.rest}
                  </p>
                ))
              ) : (
                <p>{removeWidgetBody(confirm.decl)}</p>
              )}
              <div className="st-actions">
                <button type="button" className="btn" ref={cancelRef} onClick={closeConfirm}>
                  {t('common.cancel')}
                </button>
                <button
                  type="button"
                  className={confirm.kind === 'rotate' ? 'btn pri' : 'btn danger'}
                  onClick={confirm.kind === 'delete' ? doDelete : confirm.kind === 'rotate' ? doRotate : () => removeWidget(confirm.decl)}
                >
                  {confirm.kind === 'rotate' ? t('appPage.confirm.rotateBtn') : confirm.kind === 'delete' ? t('common.delete') : t('common.remove')}
                </button>
              </div>
            </div>
          </div>,
          stEl,
        )}
    </div>
  )
}

const confirmTitle = (ask: Confirm): string =>
  ask.kind === 'delete' ? deleteConfirmTitle() : ask.kind === 'rotate' ? rotateConfirmTitle() : t('appPage.confirm.removeWidget')

interface BodyProps {
  ctx: AppContext
  setCtx: Dispatch<SetStateAction<AppContext | null>>
  reload: () => Promise<void>
  /** Reports the surrounding .st element, the confirm overlay's portal target. */
  onSt: (el: HTMLElement | null) => void
  newKey: string | null
  onAskDelete: () => void
  onAskRotate: () => void
  onAskRemove: (decl: WidgetDecl) => void
  /** The picker open for a size; null when it is closed. */
  picker: { size: WidgetSize } | null
  /** Where the page reaches the picker for what it does on Escape. */
  pickerRef: RefObject<PickerHandle | null>
  onPick: (target: { size: WidgetSize } | null) => void
  /** Undoes a change of this app, through the change log. */
  undo: (changeId: string, cascade: boolean) => void
}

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
  clearKey: boolean
  keyHint: string
}

/** The copy button beside a value; `label` names what it copies. */
function CopyButton({ text, label }: { text: string; label: string }) {
  return (
    <button type="button" className="btn sm icon-only" aria-label={label} title={label} onClick={() => copy(text)}>
      <CopyIcon />
    </button>
  )
}

function AppPageBody({
  ctx,
  setCtx,
  reload,
  onSt,
  newKey,
  onAskDelete,
  onAskRotate,
  onAskRemove,
  picker,
  pickerRef,
  onPick,
  undo,
}: BodyProps) {
  const app = ctx.app
  const appId = app.id
  const notify = ctx.notify ?? {}
  const integrations: Integration[] = ctx.integrations ?? []
  const editing = useStore((s) => s.edit !== null)
  const now = Date.now()
  const heroRef = useRef<HTMLDivElement>(null)
  const [iconOpen, setIconOpen] = useState(false)
  const [infoOpen, setInfoOpen] = useState(true)

  useEffect(() => {
    onSt(heroRef.current?.closest('.st') ?? null)
  }, [onSt])

  // ---- 基本信息 fields (an outside change of the value refills the field;
  // typing is never clobbered because the effect only fires on a new value)

  const [name, setName] = useState(app.name)
  const [nameErr, setNameErr] = useState(false)
  useEffect(() => setName(app.name), [app.name])
  const [desc, setDesc] = useState(app.description ?? '')
  useEffect(() => setDesc(app.description ?? ''), [app.description])
  const [notifyNote, setNotifyNote] = useState(app.notify_note ?? '')
  useEffect(() => setNotifyNote(app.notify_note ?? ''), [app.notify_note])

  /**
   * One meta write: apply the returned app, toast「已保存」; errors go to a
   * toast, except a preview address the page refuses to be framed in, which
   * the preview section says under its field.
   */
  const saveMeta = (patch: AppMetaPatch): Promise<PreviewSave> =>
    api
      .appMeta(appId, patch)
      .then(
        (res): PreviewSave => {
          setCtx((c) => (c !== null && c.app.id === appId ? { ...c, app: res.result } : c))
          showToast(t('common.saved'))
          if (patch.url !== undefined || patch.local_url !== undefined || patch.remote_url !== undefined) {
            void refreshApps()
            void reload()
          }
          return 'saved'
        },
        (e: unknown): PreviewSave => {
          if (previewRefused(e)) return 'refused'
          toastError(e)
          return 'failed'
        },
      )

  const saveName = (): void => {
    const t = name.trim()
    if (!validLinkName(t)) {
      setNameErr(true)
      return
    }
    setNameErr(false)
    if (t !== app.name) void saveMeta({ name: t })
  }

  const saveDesc = (): void => {
    if ((app.description ?? '') !== desc) void saveMeta({ description: desc })
  }
  const saveNotifyNote = (): void => {
    const t = notifyNote.trim()
    if ((app.notify_note ?? '') !== t) void saveMeta({ notify_note: t })
  }
  const iconValue = app.icon.type === 'emoji' ? (app.icon.emoji ?? '') : (app.icon.src ?? '')

  // ---- 地址

  const [exposing, setExposing] = useState(false)
  const expose = async (): Promise<HomeApp | null> => {
    if (exposing) return null
    setExposing(true)
    try {
      const res = await api.exposeApp(appId)
      showToast(t('appPage.exposed', { url: res.remote_url ?? '' }))
      setCtx((c) => (c !== null && c.app.id === appId ? { ...c, app: res, can_expose: false } : c))
      void reload()
      return res
    } catch (e) {
      toastError(e)
      return null
    } finally {
      setExposing(false)
    }
  }

  // ---- 数据来源与集成

  const [form, setForm] = useState<IntForm | null>(null)
  const [formErr, setFormErr] = useState<string | null>(null)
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
      clearKey: false,
      keyHint: '',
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
      authKind: kind === 'api' ? (it.auth_kind ? it.auth_kind : it.key_hint ? 'bearer' : 'none') : 'none',
      authName: kind === 'api' ? (it.auth_name ?? '') : '',
      key: '',
      clearKey: false,
      keyHint: kind === 'api' ? (it.key_hint ?? '') : '',
    })
  }
  const saveForm = (): void => {
    if (form === null) return
    const note = form.note.trim()
    let item: Integration
    if (form.kind !== 'api') {
      item = { kind: form.kind, name: form.name.trim() }
      const target = form.target.trim()
      if (target !== '') item.target = target
      if (note !== '') item.note = note
      if (form.keyHint !== '') item.clear_key = true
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
      if (form.authKind !== 'none') {
        if (key !== '') item.key = key
        else if (form.clearKey && form.keyHint !== '') item.clear_key = true
      } else if (form.keyHint !== '') {
        item.clear_key = true
      }
    }
    const err = validIntegration(item)
    if (err !== null) {
      setFormErr(err)
      return
    }
    const next = replaceIntegration(integrations, form.index, item)
    void api
      .appMeta(appId, { integrations: next })
      .then((res) => {
        setCtx((c) => (c !== null && c.app.id === appId ? { ...c, app: res.result } : c))
        setForm(null)
        showToast(t('common.saved'))
        void reload()
      })
      .catch(toastError)
  }
  const removeOne = (i: number): void => {
    const next = removeIntegration(integrations, i)
    void api
      .appMeta(appId, { integrations: next })
      .then((res) => {
        setCtx((c) => (c !== null && c.app.id === appId ? { ...c, app: res.result } : c))
        void reload()
      })
      .catch(toastError)
  }

  // ---- 通知

  const [testing, setTesting] = useState(false)
  const mutedUntil = mutedUntilOf(ctx)
  const choice = muteChoice(mutedUntil, now)
  const mute = (c: Exclude<MuteChoice, 'custom'>): void => {
    void api
      .muteApp(appId, muteUntilOf(c, Date.now()))
      .then((res) => {
        setCtx((updater) =>
          updater !== null && updater.app.id === appId
            ? { ...updater, app: res, notify: { ...updater.notify, muted_until: res.muted_until } }
            : updater,
        )
      })
      .catch(toastError)
  }
  const test = (): void => {
    if (testing) return
    setTesting(true)
    void api
      .notifyTest(appId)
      .then((res) => {
        const failed = res.deliveries.find((d) => d.status === 'failed')
        if (failed) showToast(t('parts.sendFailed', { error: failed.error ?? '' }), { copyable: true })
        else showToast(t('notifyApps.sentCount', { count: res.deliveries.length }))
      })
      .catch(toastError)
      .finally(() => setTesting(false))
  }

  // ---- 组件与预览 ----

  const layout = useStore((s) => s.layout)
  const phone = tierFor(useStore((s) => s.device.cls)) === 'phone'
  const hostname = window.location.hostname
  const origin = window.location.origin
  const secure = window.location.protocol === 'https:'
  // The app's block on the board that is shown; the preview is opened on it.
  const blockKey = layout?.items.find((i) => i.kind === 'app' && i.app_id === appId)?.key ?? null
  const apply = (next: HomeApp): void => setCtx((c) => (c !== null && c.app.id === appId ? { ...c, app: next } : c))

  // Opens the block's preview above the settings window so the user can return right back to the app page.
  const openExistingPreview = (): void => {
    if (blockKey === null) return
    openPreview(blockKey)
  }

  /** Why a size cannot be framed now: another kind of widget serves it, or the app has no page to frame. */
  const pickable = (size: WidgetSize): string | null => {
    const decl = widgetFor(app, size)
    if (decl !== null && kindOf(decl) !== 'embed') return t('appPage.sizeOccupied', { size: size.toUpperCase(), source: sourceText(kindOf(decl)) })
    if (regionAddress(app, hostname, secure, origin) === null) return t('appPage.noCropAddr')
    return null
  }
  const pickableSizes = SIZE_ORDER.filter((s) => pickable(s) === null)

  /**
   * What the picker saved: the region of `size`. A size without a widget gets
   * a region declared first (a name of its own, the app's preview address, a
   * refresh every 6 hours), then its crop; one a region serves gets the crop.
   * 撤销 takes back the crop — or, for a region declared here, the declaration
   * too: with the changes that followed it on the app, which is what the
   * cascade of the change log does.
   */
  const saveCrop = async ({ size, crop, url: framedUrl }: PickerSave): Promise<void> => {
    try {
      const existing = app.widgets.find((w) => kindOf(w) === 'embed' && servesSize(w, size)) ?? null
      const targetUrl = framedUrl || (regionAddress(app, hostname, secure, origin) ?? '')
      let registered: string | undefined
      if (existing === null) {
        const decl = regionDecl(app, size, targetUrl)
        const res = await api.putWidget(appId, decl.name, {
          source: 'embed',
          sizes: decl.sizes,
          refresh: decl.refresh,
          embed: { url: decl.embed?.url ?? '' },
        })
        apply(res.result)
        registered = res.change_id
      } else if (targetUrl !== '' && validLinkUrl(targetUrl) && existing.embed?.url !== targetUrl) {
        const res = await api.putWidget(appId, existing.name, {
          source: 'embed',
          sizes: existing.sizes,
          refresh: existing.refresh,
          embed: {
            url: targetUrl,
            ...(existing.embed?.preview_only ? { preview_only: true } : null),
          },
        })
        apply(res.result)
        registered = res.change_id
      }
      const res = await api.putCrop(appId, existing?.name ?? regionName(app, size), { size, crop })
      apply(res.result)
      onPick(null)
      const cropped = res.change_id
      const undoOf = registered !== undefined ? { id: registered, cascade: true } : cropped ? { id: cropped, cascade: false } : null
      showToast(
        t('widget.regionSaved', { size: size.toUpperCase() }),
        undoOf ? { actionLabel: t('menu.undo'), timeout: UNDO_MS, onAction: () => undo(undoOf.id, undoOf.cascade) } : {},
      )
    } catch (e) {
      toastError(e)
    }
  }

  return (
    <>
      <div className="st-hero" ref={heroRef}>
        <span className="st-app-ic">
          <AppIcon icon={app.icon} />
        </span>
        <div className="st-app-id">
          <div className="st-nm2">
            <b>{app.name}</b>
            <span className="st-pill">{kindLabel(app.kind)}</span>
            <span className="st-pill">{sourceLabel(app.source)}</span>
          </div>
          <div className="st-meta">{heroMeta(ctx, now)}</div>
        </div>
        <div className="st-hero-act">
          <button type="button" className="btn sm pri" onClick={() => copy(ctx.prompt, t('home.empty.promptCopied'))}>
            <CopyIcon />
            {t('previewSec.copyAgent')}
          </button>
          <button type="button" className="btn sm" onClick={() => openApp(app, (m) => void showToast(m))}>
            {t('embed.notice.openApp')}
            <ExternalIcon />
          </button>
        </div>
      </div>

      <section>
        <SectionHead title={t('spacer.basicInfo')} meta={t('general.section.homeMeta')} />
        <div className="st-card st-form">
          <div className="st-frow">
            <label htmlFor="ap-name">{t('spacer.name')}</label>
            <div className="st-field st-fld">
              <input
                id="ap-name"
                className="st-inp"
                maxLength={40}
                value={name}
                aria-invalid={nameErr || undefined}
                onChange={(e) => {
                  setName(e.target.value)
                  setNameErr(false)
                }}
                onBlur={saveName}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') saveName()
                }}
              />
              {nameErr && <div className="st-fe">{t('spacer.nameErr')}</div>}
            </div>
          </div>
          <div className="st-frow">
            <div className="st-lb">{t('spacer.icon')}</div>
            <div className="st-icon-edit">
              <span className="st-fav">
                <AppIcon icon={app.icon} />
              </span>
              <div className="st-tx">
                <div className="st-tt">
                  <span className="st-nm">{t('spacer.icon')}</span>
                </div>
                <div className="st-ds">{t('appPage.iconDesc')}</div>
              </div>
              <button
                type="button"
                className="btn sm"
                aria-expanded={iconOpen}
                aria-controls="ap-icon-picker"
                onClick={() => setIconOpen(!iconOpen)}
              >
                {iconOpen ? t('general.favicon.collapse') : t('general.favicon.change')}
              </button>
            </div>
          </div>
          {iconOpen && (
            <div className="st-sub" id="ap-icon-picker">
              <IconPicker
                value={iconValue}
                onChange={(srcRef) => {
                  void saveMeta({ icon: { src: srcRef } })
                }}
                onAgentCreate={() => {
                  void copyAsyncText(() => api.agentPrompt(appId, 'icon'))
                    .then(({ ok, text }) => {
                      if (ok) showToast(t('appPage.iconPromptCopied'))
                      else showToast(t('common.copyFailedRetry'), { copyable: true, copyText: text })
                    })
                    .catch(toastError)
                }}
              />
            </div>
          )}
          <AddressRail
            app={app}
            canExpose={ctx.can_expose === true}
            exposing={exposing}
            onExpose={() => void expose()}
            onSave={saveMeta}
          />
          <div className="st-frow">
            <label htmlFor="ap-desc">{t('spacer.desc')}</label>
            <div className="st-field">
              <textarea
                id="ap-desc"
                className="st-inp"
                placeholder={t('appPage.descPlaceholder')}
                value={desc}
                onChange={(e) => setDesc(e.target.value)}
                onBlur={saveDesc}
              />
            </div>
          </div>
        </div>
      </section>

      <PreviewSection
        app={app}
        blockKey={blockKey}
        editing={editing}
        settings={supportsPreview(app)}
        onPreview={openExistingPreview}
        canExpose={ctx.can_expose === true}
        onExpose={expose}
        onSave={saveMeta}
      />

      <WidgetsSection
        app={app}
        unpickable={pickable}
        canPreview={blockKey !== null && !editing}
        onPick={(size) => onPick({ size })}
        onPreview={openExistingPreview}
        onAskRemove={onAskRemove}
        apply={apply}
      />

      {picker !== null && (
        <Picker
          ref={pickerRef}
          app={app}
          size={picker.size}
          sizes={pickableSizes}
          url={regionAddress(app, hostname, secure, origin) ?? ''}
          phone={phone}
          onSaved={saveCrop}
          onClose={() => onPick(null)}
        />
      )}

      <section>
        <SectionHead title={t('notify.title')} meta={t('appPage.notifyMeta')} />
        <div className="st-card">
          <Lead
            icon={<BellIcon />}
            title={t('appPage.notifyTitle')}
            desc={t('appPage.notifyDesc')}
            right={<span className="st-m">{muteStatus(mutedUntil, now)}</span>}
          />
          <div className="st-sub">
            <div className="st-detail-line">
              <label className="st-lb" htmlFor="ap-notify-note">
                {t('appPage.notifyNoteLabel')}
              </label>
              <input
                id="ap-notify-note"
                className="st-inp"
                maxLength={120}
                placeholder={t('appPage.notifyNotePlaceholder')}
                value={notifyNote}
                onChange={(e) => setNotifyNote(e.target.value)}
                onBlur={saveNotifyNote}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') saveNotifyNote()
                }}
              />
            </div>
            <div className="st-detail-line">
              <span className="st-lb">{t('appPage.notifyKeyLabel')}</span>
              {notify.key_hint ? <code className="st-code">{keyHintText(notify.key_hint)}</code> : <span className="st-val">{t('appform.keyHintNone')}</span>}
              <span>{t('appPage.notifyKeyHint')}</span>
            </div>
            <div className="st-detail-line">
              <span className="st-lb">{t('notifyApps.mute')}</span>
              <div className="pn-seg" role="radiogroup" aria-label={t('notifyApps.mute')}>
                {MUTE_SEGMENTS.map((s) => (
                  <button key={s.value} type="button" role="radio" aria-checked={choice === s.value} onClick={() => mute(s.value)}>
                    {s.label}
                  </button>
                ))}
              </div>
            </div>
            <div className="st-actions">
              <button type="button" className="btn sm" disabled={testing} onClick={test}>
                {t('notifyApps.sendTest')}
              </button>
              <button type="button" className="btn sm" onClick={onAskRotate}>
                {t('appPage.rotateKey')}
              </button>
            </div>
            {newKey !== null && (
              <>
                <div className="st-key-new">{newKey}</div>
                <div className="st-actions">
                  <button type="button" className="btn sm" onClick={() => copy(newKey)}>
                    {t('common.copy')}
                  </button>
                  <span className="st-m">{t('appPage.newKeyOnce')}</span>
                </div>
              </>
            )}
          </div>
        </div>
        <Footnote>
          {t('appPage.notifyFootnote')}
        </Footnote>
      </section>

      <section>
        <SectionHead
          title={t('int.title')}
          right={
            <button type="button" className="btn sm" aria-expanded={form !== null} onClick={form === null ? openAdd : () => setForm(null)}>
              {form !== null ? t('bark.collapse') : t('int.addSource')}
            </button>
          }
        />
        <div className="st-card">
          {integrations.length === 0 && (
            <Lead icon={<ApiIcon />} title={t('int.emptyTitle')} desc={t('int.emptyDesc')} />
          )}
          {integrations.map((it, i) => {
            const kind = integrationKindOf(it)
            const kindText = integrationKindLabel(kind)
            const authText = integrationAuthLabel(it)
            const proxyPath = kind === 'api' && (it.url ?? '') !== '' ? `/api/apps/${app.id}/integrations/${encodeURIComponent(it.name)}/proxy/` : ''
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
                    {proxyPath !== '' && <code>{proxyPath}</code>}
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
              <label className="st-detail-line" htmlFor="ap-int-kind">
                <span className="st-lb">{t('int.kindLabel')}</span>
                <select
                  id="ap-int-kind"
                  className="st-inp"
                  value={form.kind}
                  onChange={(e) => {
                    const nextKind = e.target.value as IntegrationKind
                    setFormErr(null)
                    if (nextKind === 'api') {
                      setForm({ ...form, kind: nextKind })
                    } else {
                      setForm({ ...form, kind: nextKind, url: '', authKind: 'none', authName: '', key: '', clearKey: false })
                    }
                  }}
                >
                  <option value="api">{t('int.optApi')}</option>
                  <option value="cli">{t('int.optCli')}</option>
                  <option value="local">{t('int.optLocal')}</option>
                </select>
              </label>
              <label className="st-detail-line" htmlFor="ap-int-name">
                <span className="st-lb">{t('spacer.name')}</span>
                <input
                  id="ap-int-name"
                  className="st-inp"
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  placeholder={form.kind === 'cli' ? t('int.namePlaceholderCli') : form.kind === 'local' ? t('int.namePlaceholderLocal') : t('int.namePlaceholderApi')}
                />
              </label>
              {form.kind === 'api' ? (
                <>
                  <label className="st-detail-line" htmlFor="ap-int-url">
                    <span className="st-lb">{t('int.urlLabel')}</span>
                    <input id="ap-int-url" className="st-inp" value={form.url} onChange={(e) => setForm({ ...form, url: e.target.value })} placeholder={t('int.urlPlaceholder')} />
                  </label>
                  <label className="st-detail-line" htmlFor="ap-int-auth-kind">
                    <span className="st-lb">{t('int.authKind')}</span>
                    <select
                      id="ap-int-auth-kind"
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
                    <label className="st-detail-line" htmlFor="ap-int-auth-name">
                      <span className="st-lb">{form.authKind === 'header' ? t('int.headerName') : t('int.paramName')}</span>
                      <input
                        id="ap-int-auth-name"
                        className="st-inp"
                        value={form.authName}
                        onChange={(e) => setForm({ ...form, authName: e.target.value })}
                        placeholder={form.authKind === 'header' ? t('int.headerPlaceholder') : t('int.paramPlaceholder')}
                      />
                    </label>
                  )}
                  {form.authKind !== 'none' && (
                    <label className="st-detail-line" htmlFor="ap-int-key">
                      <span className="st-lb">{t('int.apiKey')}</span>
                      <input
                        id="ap-int-key"
                        type="password"
                        autoComplete="new-password"
                        className="st-inp"
                        value={form.key}
                        disabled={form.clearKey}
                        onChange={(e) => setForm({ ...form, key: e.target.value })}
                        placeholder={form.keyHint !== '' ? t('int.keyKeepPlaceholder', { hint: form.keyHint }) : t('int.keyCreatePlaceholder')}
                      />
                    </label>
                  )}
                  {form.keyHint !== '' && form.authKind !== 'none' && (
                    <label className="st-detail-line ap-int-clear" htmlFor="ap-int-clear-key">
                      <span className="st-lb">{t('int.keyAction')}</span>
                      <span className="ap-int-clear-row">
                        <input
                          id="ap-int-clear-key"
                          type="checkbox"
                          checked={form.clearKey}
                          onChange={(e) => setForm({ ...form, clearKey: e.target.checked, key: e.target.checked ? '' : form.key })}
                        />
                        <span>{t('int.clearKey', { hint: form.keyHint })}</span>
                      </span>
                    </label>
                  )}
                </>
              ) : (
                <label className="st-detail-line" htmlFor="ap-int-target">
                  <span className="st-lb">{form.kind === 'cli' ? t('int.targetCli') : t('int.targetLocal')}</span>
                  <input
                    id="ap-int-target"
                    className="st-inp"
                    value={form.target}
                    onChange={(e) => setForm({ ...form, target: e.target.value })}
                    placeholder={form.kind === 'cli' ? t('int.targetPlaceholderCli') : t('int.targetPlaceholderLocal')}
                  />
                </label>
              )}
              <label className="st-detail-line" htmlFor="ap-int-note">
                <span className="st-lb">{t('spacer.desc')}</span>
                <input id="ap-int-note" className="st-inp" value={form.note} onChange={(e) => setForm({ ...form, note: e.target.value })} />
              </label>
              {formErr !== null && (
                <div className="st-detail-line">
                  <span className="st-fe">{formErr}</span>
                </div>
              )}
              <div className="st-actions">
                <button type="button" className="btn sm pri" onClick={saveForm}>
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

      <section>
        <div className="st-card">
          <Lead icon={<InfoIcon />} title={t('appPage.infoTitle')} desc={t('appPage.infoDesc')} onClick={() => setInfoOpen(!infoOpen)} open={infoOpen} />
          {infoOpen && (
            <div className="st-info-grid">
              <dl className="st-kv">
                <dt>App ID</dt>
                <dd>
                  <div className="st-vv">
                    <code className="st-code">{app.id}</code>
                    <CopyButton text={app.id} label={t('appPage.copyAppId')} />
                  </div>
                </dd>
                {infoRows(ctx, now).map((r) => (
                  <Fragment key={r.label}>
                    <dt>{r.label}</dt>
                    <dd>{r.text}</dd>
                  </Fragment>
                ))}
              </dl>
            </div>
          )}
        </div>
      </section>

      <section>
        <div className="st-card">
          <div className="st-danger-zone">
            <div className="st-tx">
              <div className="st-tt ap-bad">
                <span className="st-nm">{t('appform.delete.title')}</span>
              </div>
              <div className="st-ds">{t('appPage.deleteDesc')}</div>
            </div>
            <button
              type="button"
              className="btn danger"
              disabled={editing}
              title={editing ? t('appPage.deleteEditingBlocked') : undefined}
              onClick={onAskDelete}
            >
              {t('appform.delete.title')}
            </button>
          </div>
        </div>
      </section>
    </>
  )
}
