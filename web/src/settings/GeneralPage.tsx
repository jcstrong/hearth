import { useEffect, useState, type KeyboardEvent } from 'react'
import { HearthLogo } from '../home/Topbar'
import { TimeMachineIcon } from '../home/icons'
import { api } from '../lib/api'
import { copyAsyncText, copyText } from '../lib/clipboard'
import type { AgentConnectInfo } from '../lib/types'
import { toastError } from '../panels/revert'
import { closeSettings, setState, setUI, showToast, useStore } from '../state/store'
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
  }, [settings?.display_name])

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
        showToast('已保存')
      })
      .catch(toastError)
  }
  const saveFavicon = (favicon: string): void => {
    void api
      .setSettings({ favicon })
      .then((res) => {
        setState({ settings: res.result })
        showToast('已更换 Favicon')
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
        if (ok) showToast('已复制接入指令')
        else showToast('复制失败，点此重试复制', { copyable: true, copyText: connect.connect_prompt })
      })
      return
    }
    void copyAsyncText(() => api.agentConnect().then((info) => info.connect_prompt))
      .then(({ ok, text }) => {
        if (ok) showToast('已复制接入指令')
        else showToast('复制失败，点此重试复制', { copyable: true, copyText: text })
      })
      .catch(toastError)
  }

  const copyCommand = (cmd: string): void => {
    void copyText(cmd).then((ok) => {
      if (ok) showToast('已复制命令')
      else showToast('复制失败，点此重试复制', { copyable: true, copyText: cmd })
    })
  }

  return (
    <>
      <section>
        <SectionHead title="主屏" meta="更改自动保存" />
        <div className="st-card st-form">
          <div className="st-frow">
            <label htmlFor="st-display-name">主屏名称</label>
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
            <div className="st-lb">Favicon</div>
            <div className="st-icon-edit">
              <span className="st-fav">{custom ? <img src={href} alt="" /> : <HearthLogo />}</span>
              <div className="st-tx">
                <div className="st-tt">
                  <span className="st-nm">{custom ? '自定义图标' : 'Hearth 图标'}</span>
                </div>
                <div className="st-ds">浏览器标签页上显示的图标</div>
              </div>
              <button
                type="button"
                className="btn sm"
                aria-expanded={iconOpen}
                aria-controls="st-favicon-picker"
                onClick={() => setIconOpen(!iconOpen)}
              >
                {iconOpen ? '收起' : '更换'}
              </button>
            </div>
          </div>
          {iconOpen && (
            <div className="st-frow" id="st-favicon-picker">
              <div className="st-lb" />
              <IconPicker value={favicon} onChange={saveFavicon} />
            </div>
          )}
        </div>
      </section>
      <section>
        <SectionHead title="连接 AI Agent" meta="MCP / CLI / SSH" />
        <div className="st-card">
          <Lead
            icon={<CodeIcon />}
            title="连接 AI Agent"
            desc="把接入指令发给 Claude Code 等 Agent，自动完成本机或跨机 SSH 免密连接与 MCP 挂载"
          />
          <div className="st-sub">
            <div className="st-actions">
              <button type="button" className="btn pri" onClick={copyConnectPrompt}>
                <CopyIcon />
                复制接入指令（发给你的 Agent 自动配置）
              </button>
            </div>
            <details className="st-agent-details">
              <summary>手动配置命令（MCP / Skill）</summary>
              {connect ? (
                <div className="st-agent-cmds">
                  <div className="st-agent-cmd">
                    <span className="st-lb">本机 MCP</span>
                    <code className="st-code">{connect.mcp_command_local}</code>
                    <button
                      type="button"
                      className="btn sm icon-only"
                      aria-label="复制本机 MCP 命令"
                      title="复制本机 MCP 命令"
                      onClick={() => copyCommand(connect.mcp_command_local)}
                    >
                      <CopyIcon />
                    </button>
                  </div>
                  <div className="st-agent-cmd">
                    <span className="st-lb">跨机 SSH</span>
                    <code className="st-code">{connect.mcp_command_ssh}</code>
                    <button
                      type="button"
                      className="btn sm icon-only"
                      aria-label="复制跨机 SSH MCP 命令"
                      title="复制跨机 SSH MCP 命令"
                      onClick={() => copyCommand(connect.mcp_command_ssh)}
                    >
                      <CopyIcon />
                    </button>
                  </div>
                  <div className="st-agent-cmd">
                    <span className="st-lb">内置 Skill</span>
                    <code className="st-code">{connect.skill_command}</code>
                    <button
                      type="button"
                      className="btn sm icon-only"
                      aria-label="复制 Skill 命令"
                      title="复制 Skill 命令"
                      onClick={() => copyCommand(connect.skill_command)}
                    >
                      <CopyIcon />
                    </button>
                  </div>
                </div>
              ) : (
                <p className="st-note">加载中…</p>
              )}
            </details>
          </div>
        </div>
      </section>
      <section>
        <SectionHead title="外观" meta="编辑主屏时也能打开" />
        <div className="st-card">
          <Lead
            icon={<SlidersIcon />}
            title="外观"
            pill={look ? <span className="st-pill acc">{modeLabel(look.mode)}</span> : undefined}
            desc={look ? lookSummary(look, schemeName(theme?.palettes ?? [], look.scheme)) : undefined}
            onClick={openAppearance}
          />
        </div>
      </section>
      <Footnote>配色、卡片形态、圆角与间距都在这里改。夜间是手动模式：选了才生效，不随系统切换。</Footnote>
      <section>
        <SectionHead title="布局快照" meta="编辑主屏时也能打开" />
        <div className="st-card">
          <Lead
            icon={<TimeMachineIcon />}
            title="布局快照"
            desc="主屏停止变动 10 分钟后自动留档，随时预览并一键还原"
            right={
              <LeadRight>
                <button type="button" className="btn sm" onClick={openSnapshots}>
                  查看快照
                </button>
              </LeadRight>
            }
          />
        </div>
      </section>
      <section>
        <SectionHead title="关于" />
        <div className="st-card">
          <div className="st-info-grid">
            <dl className="st-kv">
              <dt>版本</dt>
              <dd>{system?.version ?? ''}</dd>
              <dt>主机名</dt>
              <dd>{system?.hostname ?? ''}</dd>
            </dl>
          </div>
        </div>
      </section>
    </>
  )
}
