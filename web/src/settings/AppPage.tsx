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
import { tierFor } from '../grid/device'
import { openPreview } from '../home/keyboard'
import { AppIcon } from '../icon/AppIcon'
import { api } from '../lib/api'
import { copyText } from '../lib/clipboard'
import { openApp } from '../lib/open'
import type { AppContext, AppMetaPatch, HomeApp, Integration, IntegrationAuthKind, WidgetDecl, WidgetSize } from '../lib/types'
import { servesSize, widgetFor } from '../lib/widget'
import { errorLine, revertAndRefresh, toastError } from '../panels/revert'
import { onServerEvent, openSettings, refreshApps, showToast, useStore } from '../state/store'
import { Picker, type PickerHandle, type PickerSave } from '../widget/Picker'
import './app-page.css'
import {
  DELETE_CONFIRM_TITLE,
  ROTATE_CONFIRM,
  ROTATE_CONFIRM_TITLE,
  deleteConfirmBody,
  heroMeta,
  infoRows,
  integrationAuthLabel,
  keyHintText,
  kindLabel,
  lanRow,
  muteChoice,
  muteStatus,
  muteUntil as muteUntilOf,
  mutedUntilOf,
  removeIntegration,
  replaceIntegration,
  sourceLabel,
  validIntegration,
  validLinkName,
  validLinkUrl,
  type MuteChoice,
} from './appform'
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
  { value: 'off', label: '关闭' },
  { value: '1h', label: '1 小时' },
  { value: '8h', label: '8 小时' },
  { value: 'forever', label: '直到取消' },
] as const

/** Copies and says so; a copy that did not work says that too. */
function copy(text: string): void {
  void copyText(text).then((ok) => showToast(ok ? '已复制' : '复制失败，请手动复制'))
}

export function AppPage({ appId }: { appId: string }) {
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
        showToast(said, changeId ? { actionLabel: '撤销', timeout: UNDO_MS, onAction: () => undo(changeId, false) } : {})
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
        showToast(`已删除「${name}」`)
      })
      .catch(toastError)
  }

  if (ctx === null)
    return (
      <div className="st-page-app">
        <p className="st-note">{error ?? '加载中…'}</p>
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
                  取消
                </button>
                <button
                  type="button"
                  className={confirm.kind === 'rotate' ? 'btn pri' : 'btn danger'}
                  onClick={confirm.kind === 'delete' ? doDelete : confirm.kind === 'rotate' ? doRotate : () => removeWidget(confirm.decl)}
                >
                  {confirm.kind === 'rotate' ? '重新生成' : confirm.kind === 'delete' ? '删除' : '移除'}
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
  ask.kind === 'delete' ? DELETE_CONFIRM_TITLE : ask.kind === 'rotate' ? ROTATE_CONFIRM_TITLE : '移除组件'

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
  name: string
  url: string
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
  const [infoOpen, setInfoOpen] = useState(false)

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
  const [url, setUrl] = useState(app.url ?? '')
  const [urlErr, setUrlErr] = useState(false)
  useEffect(() => setUrl(app.url ?? ''), [app.url])
  const [localUrl, setLocalUrl] = useState(app.local_url ?? '')
  const [localUrlErr, setLocalUrlErr] = useState(false)
  useEffect(() => setLocalUrl(app.local_url ?? ''), [app.local_url])
  const [remoteUrl, setRemoteUrl] = useState(app.remote_url ?? '')
  const [remoteUrlErr, setRemoteUrlErr] = useState(false)
  useEffect(() => setRemoteUrl(app.remote_url ?? ''), [app.remote_url])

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
          showToast('已保存')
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
  const saveUrl = (): void => {
    const t = url.trim()
    if (!validLinkUrl(t)) {
      setUrlErr(true)
      return
    }
    setUrlErr(false)
    if (t !== (app.url ?? '')) void saveMeta({ url: t })
  }
  const saveAddr = (field: 'local_url' | 'remote_url', raw: string, current: string, setErr: (b: boolean) => void): void => {
    const t = raw.trim()
    if (t !== '' && !validLinkUrl(t)) {
      setErr(true)
      return
    }
    setErr(false)
    if (t !== current) void saveMeta({ [field]: t })
  }
  const saveLocalUrl = (): void => saveAddr('local_url', localUrl, app.local_url ?? '', setLocalUrlErr)
  const saveRemoteUrl = (): void => saveAddr('remote_url', remoteUrl, app.remote_url ?? '', setRemoteUrlErr)
  const iconValue = app.icon.type === 'emoji' ? (app.icon.emoji ?? '') : (app.icon.src ?? '')

  // ---- 地址

  const [exposing, setExposing] = useState(false)
  const expose = (): void => {
    if (exposing) return
    setExposing(true)
    void api
      .exposeApp(appId)
      .then((res) => {
        showToast(`已暴露：${res.remote_url ?? ''}`)
        setCtx((c) => (c !== null && c.app.id === appId ? { ...c, app: res } : c))
        void reload()
      })
      .catch(toastError)
      .finally(() => setExposing(false))
  }
  const lan = lanRow(app, window.location.hostname)

  // ---- 集成的 API

  const [form, setForm] = useState<IntForm | null>(null)
  const [formErr, setFormErr] = useState<string | null>(null)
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
      clearKey: false,
      keyHint: '',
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
      authKind: it.auth_kind ? it.auth_kind : it.key_hint ? 'bearer' : 'none',
      authName: it.auth_name ?? '',
      key: '',
      clearKey: false,
      keyHint: it.key_hint ?? '',
    })
  }
  const saveForm = (): void => {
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
    if (form.authKind !== 'none') {
      if (key !== '') item.key = key
      else if (form.clearKey && form.keyHint !== '') item.clear_key = true
    } else if (form.keyHint !== '') {
      item.clear_key = true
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
        showToast('已保存')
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
        if (failed) showToast(`发送失败：${failed.error ?? ''}`, { copyable: true })
        else showToast(`已发送到 ${res.deliveries.length} 台设备`)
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
    if (decl !== null && kindOf(decl) !== 'embed') return `${size.toUpperCase()} 已是${sourceText(kindOf(decl))}组件；先移除它`
    if (regionAddress(app, hostname, secure, origin) === null) return '这个应用没有可以框选的地址；先在「预览」里填预览地址'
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
  const saveCrop = async ({ size, crop }: PickerSave): Promise<void> => {
    try {
      const existing = app.widgets.find((w) => kindOf(w) === 'embed' && servesSize(w, size)) ?? null
      let registered: string | undefined
      if (existing === null) {
        const decl = regionDecl(app, size, regionAddress(app, hostname, secure, origin) ?? '')
        const res = await api.putWidget(appId, decl.name, {
          source: 'embed',
          sizes: decl.sizes,
          refresh: decl.refresh,
          embed: { url: decl.embed?.url ?? '' },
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
        `已保存到 ${size.toUpperCase()} 卡`,
        undoOf ? { actionLabel: '撤销', timeout: UNDO_MS, onAction: () => undo(undoOf.id, undoOf.cascade) } : {},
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
          <button type="button" className="btn sm" onClick={() => openApp(app, (m) => void showToast(m))}>
            打开应用
            <ExternalIcon />
          </button>
        </div>
      </div>

      <section>
        <SectionHead title="基本信息" meta="更改自动保存" />
        <div className="st-card st-form">
          <div className="st-frow">
            <label htmlFor="ap-name">名称</label>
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
              {nameErr && <div className="st-fe">名称需要 1–40 个字</div>}
            </div>
          </div>
          <div className="st-frow">
            <div className="st-lb">图标</div>
            <div className="st-icon-edit">
              <span className="st-fav">
                <AppIcon icon={app.icon} />
              </span>
              <div className="st-tx">
                <div className="st-tt">
                  <span className="st-nm">应用图标</span>
                </div>
                <div className="st-ds">支持上传、图标库或首字图标</div>
              </div>
              <button
                type="button"
                className="btn sm"
                aria-expanded={iconOpen}
                aria-controls="ap-icon-picker"
                onClick={() => setIconOpen(!iconOpen)}
              >
                {iconOpen ? '收起' : '更换'}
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
              />
            </div>
          )}
          <div className="st-frow">
            <label htmlFor="ap-desc">说明</label>
            <div className="st-field">
              <textarea
                id="ap-desc"
                className="st-inp"
                placeholder="简短说明这个应用的用途，文字会显示在预览中"
                value={desc}
                onChange={(e) => setDesc(e.target.value)}
                onBlur={saveDesc}
              />
            </div>
          </div>
          {app.kind !== 'builtin' && (app.kind === 'link' || app.source === 'discovered') && (app.source === 'discovered' || !!app.local_url || !!app.remote_url) && (
            <>
              <div className="st-frow">
                <label htmlFor="ap-local-url">局域网地址</label>
                <div className="st-field st-fld">
                  <div className="st-vv">
                    <input
                      id="ap-local-url"
                      className="st-inp"
                      placeholder="http://192.168.1.10:8123/"
                      value={localUrl}
                      aria-invalid={localUrlErr || undefined}
                      onChange={(e) => {
                        setLocalUrl(e.target.value)
                        setLocalUrlErr(false)
                      }}
                      onBlur={saveLocalUrl}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') saveLocalUrl()
                      }}
                    />
                    {localUrl.trim() !== '' && <CopyButton text={localUrl.trim()} label="复制局域网地址" />}
                  </div>
                  {localUrlErr && <div className="st-fe">填完整的 http(s) 地址，例如 http://192.168.1.10:8123/</div>}
                  {lan.kind === 'address' && <div className="st-subhint">经 Hearth 访问端口：{lan.address}</div>}
                </div>
              </div>
              <div className="st-frow">
                <label htmlFor="ap-remote-url">远程地址</label>
                <div className="st-field st-fld">
                  <div className="st-vv">
                    <input
                      id="ap-remote-url"
                      className="st-inp"
                      placeholder="http://100.x.x.x:8123/"
                      value={remoteUrl}
                      aria-invalid={remoteUrlErr || undefined}
                      onChange={(e) => {
                        setRemoteUrl(e.target.value)
                        setRemoteUrlErr(false)
                      }}
                      onBlur={saveRemoteUrl}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') saveRemoteUrl()
                      }}
                    />
                    {remoteUrl.trim() !== '' && <CopyButton text={remoteUrl.trim()} label="复制远程地址" />}
                    {ctx.can_expose === true && (
                      <button type="button" className="btn sm" disabled={exposing} onClick={expose}>
                        {exposing ? '正在暴露…' : '暴露到 tailnet'}
                      </button>
                    )}
                  </div>
                  {remoteUrlErr && <div className="st-fe">填完整的 http(s) 地址，例如 http://100.90.80.9:8123/</div>}
                </div>
              </div>
            </>
          )}
          {app.kind === 'link' && app.source !== 'discovered' && !app.local_url && !app.remote_url && (
            <div className="st-frow">
              <label htmlFor="ap-url">打开地址</label>
              <div className="st-field st-fld">
                <div className="st-vv">
                  <input
                    id="ap-url"
                    className="st-inp"
                    placeholder="http://192.168.1.10:8096/"
                    value={url}
                    aria-invalid={urlErr || undefined}
                    onChange={(e) => {
                      setUrl(e.target.value)
                      setUrlErr(false)
                    }}
                    onBlur={saveUrl}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') saveUrl()
                    }}
                  />
                  {url.trim() !== '' && <CopyButton text={url.trim()} label="复制打开地址" />}
                </div>
                {urlErr && <div className="st-fe">填完整的 http(s) 地址，例如 http://192.168.1.10:8096/</div>}
              </div>
            </div>
          )}
          {app.kind !== 'builtin' && app.kind !== 'link' && app.source !== 'discovered' && (
            <>
              <div className="st-frow">
                <span className="st-lb">局域网地址</span>
                <div className="st-field st-vv">
                  {lan.kind === 'address' ? (
                    <>
                      <code className="st-code">{lan.address}</code>
                      <CopyButton text={lan.address} label="复制局域网地址" />
                    </>
                  ) : (
                    <span>{lan.text}</span>
                  )}
                </div>
              </div>
              <div className="st-frow">
                <span className="st-lb">远程地址</span>
                <div className="st-field st-vv">
                  {app.remote_url ? (
                    <>
                      <code className="st-code">{app.remote_url}</code>
                      <CopyButton text={app.remote_url} label="复制远程地址" />
                    </>
                  ) : (
                    <span>未暴露</span>
                  )}
                  {ctx.can_expose === true && (
                    <button type="button" className="btn sm" disabled={exposing} onClick={expose}>
                      {exposing ? '正在暴露…' : '暴露到 tailnet'}
                    </button>
                  )}
                </div>
              </div>
            </>
          )}
        </div>
      </section>

      <PreviewSection
        app={app}
        blockKey={blockKey}
        editing={editing}
        settings={supportsPreview(app)}
        integrations={integrations}
        appPrompt={ctx.prompt}
        onPreview={openExistingPreview}
        onSave={saveMeta}
      />

      <WidgetsSection
        app={app}
        unpickable={pickable}
        canPreview={blockKey !== null && !editing}
        integrations={integrations}
        appPrompt={ctx.prompt}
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

      {app.kind !== 'builtin' && (
        <section>
          <SectionHead title="通知" meta="Web Push + Bark" />
          <div className="st-card">
            <Lead
              icon={<BellIcon />}
              title="通知与静音"
              desc="静音后不再推送，通知仍会记入通知中心"
              right={<span className="st-m">{muteStatus(mutedUntil, now)}</span>}
            />
            <div className="st-sub">
              <div className="st-detail-line">
                <span className="st-lb">通知 key</span>
                {notify.key_hint ? <code className="st-code">{keyHintText(notify.key_hint)}</code> : <span className="st-val">无</span>}
                <span>只显示前 4 位；完整值只在生成时显示一次，之后查不到</span>
              </div>
              <div className="st-detail-line">
                <span className="st-lb">静音</span>
                <div className="pn-seg" role="radiogroup" aria-label="静音">
                  {MUTE_SEGMENTS.map((s) => (
                    <button key={s.value} type="button" role="radio" aria-checked={choice === s.value} onClick={() => mute(s.value)}>
                      {s.label}
                    </button>
                  ))}
                </div>
              </div>
              <div className="st-actions">
                <button type="button" className="btn sm" disabled={testing} onClick={test}>
                  发送测试通知
                </button>
                <button type="button" className="btn sm" onClick={onAskRotate}>
                  重新生成 key
                </button>
              </div>
              {newKey !== null && (
                <>
                  <div className="st-key-new">{newKey}</div>
                  <div className="st-actions">
                    <button type="button" className="btn sm" onClick={() => copy(newKey)}>
                      复制
                    </button>
                    <span className="st-m">只显示这一次，请交给对应网页或脚本</span>
                  </div>
                </>
              )}
            </div>
          </div>
          <Footnote>
            网页、脚本和 agent 用这个 key 调 Hearth 的通知入口。重新生成会让旧 key 立即失效，还在用它的地方会开始收到 401，所以会先确认一次。
          </Footnote>
        </section>
      )}

      <section>
        <SectionHead
          title="集成的 API"
          right={
            <button type="button" className="btn sm" aria-expanded={form !== null} onClick={form === null ? openAdd : () => setForm(null)}>
              {form !== null ? '收起' : '添加 API'}
            </button>
          }
        />
        <div className="st-card">
          {integrations.length === 0 && (
            <Lead icon={<ApiIcon />} title="还没有登记" desc="把上游 API 地址和密钥托管在这里，agent 开发组件和预览时不用硬编码密钥" />
          )}
          {integrations.map((it, i) => {
            const authText = integrationAuthLabel(it)
            const proxyPath = `/api/apps/${app.id}/integrations/${encodeURIComponent(it.name)}/proxy/`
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
                    {(it.url ?? '') !== '' && <code>{proxyPath}</code>}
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
              <label className="st-detail-line" htmlFor="ap-int-name">
                <span className="st-lb">名称</span>
                <input id="ap-int-name" className="st-inp" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="例如 plex 或 immich" />
              </label>
              <label className="st-detail-line" htmlFor="ap-int-url">
                <span className="st-lb">地址</span>
                <input id="ap-int-url" className="st-inp" value={form.url} onChange={(e) => setForm({ ...form, url: e.target.value })} placeholder="https://或http:// 根地址（不含 ?）" />
              </label>
              <label className="st-detail-line" htmlFor="ap-int-auth-kind">
                <span className="st-lb">鉴权方式</span>
                <select
                  id="ap-int-auth-kind"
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
                <label className="st-detail-line" htmlFor="ap-int-auth-name">
                  <span className="st-lb">{form.authKind === 'header' ? '请求头名' : '参数名'}</span>
                  <input
                    id="ap-int-auth-name"
                    className="st-inp"
                    value={form.authName}
                    onChange={(e) => setForm({ ...form, authName: e.target.value })}
                    placeholder={form.authKind === 'header' ? '例如 X-Api-Key 或 X-Plex-Token' : '例如 X-Plex-Token'}
                  />
                </label>
              )}
              {form.authKind !== 'none' && (
                <label className="st-detail-line" htmlFor="ap-int-key">
                  <span className="st-lb">API 密钥</span>
                  <input
                    id="ap-int-key"
                    type="password"
                    autoComplete="new-password"
                    className="st-inp"
                    value={form.key}
                    disabled={form.clearKey}
                    onChange={(e) => setForm({ ...form, key: e.target.value })}
                    placeholder={form.keyHint !== '' ? `已保存 ${form.keyHint}；留空保持不变` : '仅服务端保存，保存后只显示掩码'}
                  />
                </label>
              )}
              {form.keyHint !== '' && form.authKind !== 'none' && (
                <label className="st-detail-line ap-int-clear" htmlFor="ap-int-clear-key">
                  <span className="st-lb">密钥操作</span>
                  <span className="ap-int-clear-row">
                    <input
                      id="ap-int-clear-key"
                      type="checkbox"
                      checked={form.clearKey}
                      onChange={(e) => setForm({ ...form, clearKey: e.target.checked, key: e.target.checked ? '' : form.key })}
                    />
                    <span>清除已保存密钥（{form.keyHint}）</span>
                  </span>
                </label>
              )}
              <label className="st-detail-line" htmlFor="ap-int-note">
                <span className="st-lb">说明</span>
                <input id="ap-int-note" className="st-inp" value={form.note} onChange={(e) => setForm({ ...form, note: e.target.value })} />
              </label>
              {formErr !== null && (
                <div className="st-detail-line">
                  <span className="st-fe">{formErr}</span>
                </div>
              )}
              <div className="st-actions">
                <button type="button" className="btn sm pri" onClick={saveForm}>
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

      <section>
        <div className="st-card">
          <Lead icon={<InfoIcon />} title="应用信息" desc="App ID、来源、代码目录、版本与健康" onClick={() => setInfoOpen(!infoOpen)} open={infoOpen} />
          {infoOpen && (
            <div className="st-info-grid">
              <dl className="st-kv">
                <dt>App ID</dt>
                <dd>
                  <div className="st-vv">
                    <code className="st-code">{app.id}</code>
                    <CopyButton text={app.id} label="复制 App ID" />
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
              <div className="st-tt">
                <span className="st-nm">继续制作或修改这个应用</span>
              </div>
              <div className="st-ds">复制完整应用上下文给 agent，包含组件、预览与集成约定</div>
            </div>
            <button type="button" className="btn pri" onClick={() => copy(ctx.prompt)}>
              复制给 agent 的提示词
            </button>
          </div>
          {app.kind !== 'builtin' && (
            <div className="st-danger-zone">
              <div className="st-tx">
                <div className="st-tt ap-bad">
                  <span className="st-nm">删除应用</span>
                </div>
                <div className="st-ds">移除主屏上的所有位置与 Hearth 配置，不影响应用自己的程序和文件</div>
              </div>
              <button
                type="button"
                className="btn danger"
                disabled={editing}
                title={editing ? '编辑主屏时不能删除应用' : undefined}
                onClick={onAskDelete}
              >
                删除应用
              </button>
            </div>
          )}
        </div>
      </section>
    </>
  )
}
