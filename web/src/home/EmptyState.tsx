import { api } from '../lib/api'
import { copyAsyncText } from '../lib/clipboard'
import { toastError } from '../panels/revert'
import { openSettings, showToast } from '../state/store'

function copyPublishPrompt(): void {
  void copyAsyncText(() => api.agentConnect().then((info) => info.publish_prompt))
    .then(({ ok, text }) => {
      if (ok) showToast('已复制给 Agent 的提示词')
      else showToast('复制失败，点此重试复制', { copyable: true, copyText: text })
    })
    .catch(toastError)
}

/**
 * Shown in the grid when there is no placed block while not editing: one
 * m-size card (visual direction §10.5). The slot is positioned by the caller,
 * like a tile.
 */
export function EmptyState({ left, top, width, height }: { left: number; top: number; width: number; height: number }) {
  return (
    <div
      className="slot empty"
      style={{ transform: `translate(${left}px, ${top}px)`, width, height }}
    >
      <div className="t w">
        <h2>还没有应用</h2>
        <p>复制提示词给你的 AI Agent 发布第一个应用，或先打开设置连接 Agent</p>
        <div className="acts">
          <button type="button" className="btn pri" onClick={copyPublishPrompt}>
            复制给 Agent 发布首个应用
          </button>
          <button type="button" className="btn" onClick={() => openSettings({ page: 'general' })}>
            打开设置连接 Agent
          </button>
        </div>
      </div>
    </div>
  )
}
