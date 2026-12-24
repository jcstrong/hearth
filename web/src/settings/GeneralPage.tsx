import { useEffect, useState, type KeyboardEvent } from 'react'
import { HearthLogo } from '../home/Topbar'
import { TimeMachineIcon } from '../home/icons'
import { ENABLED_LOCALES, LOCALE_NATIVE_NAMES, normalizeLocaleSetting, syncLocaleFromSettings, t, useLocale } from '../i18n'
import { api } from '../lib/api'
import { copyAsyncText, copyText } from '../lib/clipboard'
import type { AgentConnectInfo } from '../lib/types'
import { toastError } from '../panels/revert'
import { closeSettings, refreshOnLocaleChange, setState, setUI, showToast, useStore } from '../state/store'
import { IconPicker } from './IconPicker'
import { CodeIcon, CopyIcon, SlidersIcon } from './icons'
import { lookSummary, modeLabel } from './look'
import { Footnote, Lead, LeadRight, SectionHead } from './parts'
import { nameHint, schemeName } from './shell'

/**
 * 设置 › 通用: the home screen's name and favicon in one card, the way into
 * the appearance panel, and the About block. The name is saved on blur or
 * Enter, the favicon through the icon picker; both write via PUT /api/settings
 * and land in the store.
 */
export function GeneralPage() {
  const locale = useLocale()
  const settings = useStore((s) => s.settings)
  const system = useStore((s) => s.system)
  const theme = useStore((s) => s.theme)
  const [name, setName] = useState(() => settings?.display_name ?? '')
  // Whether the icon picker is open in a row under the Favicon row.
  const [iconOpen, setIconOpen] = useState(false)
  const [connect, setConnect] = useState<AgentConnectInfo | null>(null)

  useEffect(() => {
    let live = true
    api
      .agentConnect()
      .then((info) => {
        if (live) setConnect(info)
      })
      .catch(() => {})
    return () => {
      live = false
    }
  }, [settings?.display_name, locale])

  // An outside change (a revert in the change log, another tab) refreshes the
  // field; typing is not clobbered because the value only moves when it differs.
  useEffect(() => {
    setName(settings?.display_name ?? '')
  }, [settings?.display_name])

  const saveName = (): void => {
    if ((settings?.display_name ?? '') === name) return
    void api
      .setSettings({ display_name: name })
      .then((res) => {
        setState({ settings: res.result })
        showToast(t('common.saved'))
      })
      .catch(toastError)
  }
  const saveFavicon = (favicon: string): void => {
    void api
      .setSettings({ favicon })
      .then((res) => {
        setState({ settings: res.result })
        showToast(t('general.favicon.saved'))
      })
      .catch(toastError)
  }
  const saveLocale = (nextLocale: string): void => {
    if (normalizeLocaleSetting(settings?.locale) === normalizeLocaleSetting(nextLocale)) return
    void api
      .setSettings({ locale: nextLocale })
      .then((res) => {
        setState({ settings: res.result })
        const { changed } = syncLocaleFromSettings(res.result.locale)
        if (changed) refreshOnLocaleChange()
        showToast(t('common.saved'))
      })
      .catch(toastError)
  }

  // A favicon that was set is shown by the address the browser tab uses; the default one has no address of its own.
  const favicon = settings?.favicon ?? ''
  const href = settings?.favicon_href ?? ''
  const custom = favicon !== '' && href !== ''
  const look = theme?.params

  // The appearance panel is the one the top bar opens; it takes the focus over from the closing window.
  const openAppearance = (): void => {
    closeSettings()
    setUI({ panel: 'appearance' })
  }
  const openSnapshots = (): void => {
    closeSettings()
    setUI({ panel: 'snapshots' })
  }

  const copyConnectPrompt = (): void => {
    if (connect) {
      void copyText(connect.connect_prompt).then((ok) => {
        if (ok) showToast(t('general.agent.copied'))
        else showToast(t('common.copyFailedRetry'), { copyable: true, copyText: connect.connect_prompt })
      })
      return
    }
    void copyAsyncText(() => api.agentConnect().then((info) => info.connect_prompt))
      .then(({ ok, text }) => {
        if (ok) showToast(t('general.agent.copied'))
        else showToast(t('common.copyFailedRetry'), { copyable: true, copyText: text })
      })
      .catch(toastError)
  }

  const localeSetting = normalizeLocaleSetting(settings?.locale)

  return (
    <>
      <section>
        <SectionHead title={t('general.section.home')} meta={t('general.section.homeMeta')} />
        <div className="st-card st-form">
          <div className="st-frow">
            <label htmlFor="st-display-name">{t('general.displayName')}</label>
            <div className="st-field">
              <input
                id="st-display-name"
                className="st-inp"
                maxLength={40}
                autoComplete="off"
                value={name}
                onChange={(e) => setName(e.target.value)}
                onBlur={saveName}
                onKeyDown={(e: KeyboardEvent<HTMLInputElement>) => {
                  if (e.key === 'Enter') saveName()
                }}
              />
              <div className="st-subhint">{nameHint(system?.hostname)}</div>
            </div>
          </div>
          <div className="st-frow">
            <div className="st-lb">{t('general.favicon')}</div>
            <div className="st-icon-edit">
              <span className="st-fav">{custom ? <img src={href} alt="" /> : <HearthLogo />}</span>
              <div className="st-tx">
                <div className="st-tt">
                  <span className="st-nm">{custom ? t('general.favicon.custom') : t('general.favicon.default')}</span>
                </div>
                <div className="st-ds">{t('general.favicon.desc')}</div>
              </div>
              <button
                type="button"
                className="btn sm"
                aria-expanded={iconOpen}
                aria-controls="st-favicon-picker"
                onClick={() => setIconOpen(!iconOpen)}
              >
                {iconOpen ? t('general.favicon.collapse') : t('general.favicon.change')}
              </button>
            </div>
          </div>
          {iconOpen && (
            <div className="st-frow" id="st-favicon-picker">
              <div className="st-lb" />
              <IconPicker value={favicon} onChange={saveFavicon} />
            </div>
          )}
          <div className="st-frow">
            <label htmlFor="st-locale">{t('general.lang.label')}</label>
            <div className="st-field">
              <select id="st-locale" className="st-inp" value={localeSetting} onChange={(e) => saveLocale(e.target.value)}>
                <option value="auto">{t('general.lang.auto')}</option>
                {ENABLED_LOCALES.map((loc) => (
                  <option key={loc} value={loc}>
                    {LOCALE_NATIVE_NAMES[loc]}
                  </option>
                ))}
              </select>
              <div className="st-subhint">
                {localeSetting === 'auto'
                  ? t('general.lang.autoHint', { name: LOCALE_NATIVE_NAMES[locale] })
                  : t('general.lang.syncHint')}
              </div>
            </div>
          </div>
        </div>
      </section>
      <section>
        <SectionHead title={t('general.section.appearance')} meta={t('general.section.openInEdit')} />
        <div className="st-card">
          <Lead
            icon={<SlidersIcon />}
            title={t('general.section.appearance')}
            pill={look ? <span className="st-pill acc">{modeLabel(look.mode)}</span> : undefined}
            desc={look ? lookSummary(look, schemeName(theme?.palettes ?? [], look.scheme)) : undefined}
            onClick={openAppearance}
          />
        </div>
      </section>
      <Footnote>{t('general.appearance.footnote')}</Footnote>
      <section>
        <SectionHead title={t('general.section.snapshots')} meta={t('general.section.openInEdit')} />
        <div className="st-card">
          <Lead
            icon={<TimeMachineIcon />}
            title={t('general.section.snapshots')}
            desc={t('general.snapshots.desc')}
            right={
              <LeadRight>
                <button type="button" className="btn sm" onClick={openSnapshots}>
                  {t('general.snapshots.view')}
                </button>
              </LeadRight>
            }
          />
        </div>
      </section>
      <section>
        <SectionHead title={t('general.section.agent')} meta="MCP / CLI / SSH" />
        <div className="st-card">
          <Lead
            icon={<CodeIcon />}
            title={t('general.section.agent')}
            desc={t('general.agent.desc')}
            end
            right={
              <LeadRight>
                <button type="button" className="btn sm pri" onClick={copyConnectPrompt}>
                  <CopyIcon />
                  {t('general.agent.copy')}
                </button>
              </LeadRight>
            }
          />
        </div>
      </section>
      <section>
        <SectionHead title={t('general.section.about')} />
        <div className="st-card">
          <div className="st-info-grid">
            <dl className="st-kv">
              <dt>{t('general.about.version')}</dt>
              <dd>{system?.version ?? ''}</dd>
              <dt>{t('general.about.hostname')}</dt>
              <dd>{system?.hostname ?? ''}</dd>
            </dl>
          </div>
        </div>
      </section>
    </>
  )
}
