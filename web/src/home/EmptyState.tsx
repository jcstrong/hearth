import { copyText } from '../lib/clipboard'
import { enterEdit, setUI, showToast } from '../state/store'

export const AGENT_DOCS_COMMAND = 'hearth agent-docs'

async function copyCommand(): Promise<void> {
  if (await copyText(AGENT_DOCS_COMMAND)) showToast('已复制')
  else showToast(`复制失败，请手动输入 ${AGENT_DOCS_COMMAND}`)
}

/** 「添加应用」: start editing with the add-app drawer open (batch plan §3.11). */
function addApp(): void {
  if (enterEdit()) setUI({ panel: 'library' })
}

/**
 * Shown in the grid when there is no app at all: one m-size card (visual
 * direction §10.5). The slot is positioned by the caller, like a tile. Two
 * buttons share the bottom row: copy the agent-docs command, or go straight
 * into 「添加应用」.
 */
export function EmptyState({ left, top, width, height }: { left: number; top: number; width: number; height: number }) {
  return (
    <div
      className="slot empty"
      style={{ transform: `translate(${left}px, ${top}px)`, width, height }}
    >
      <div className="t w">
        <h2>还没有应用</h2>
        <p>让你的 agent 运行 {AGENT_DOCS_COMMAND}，按说明发布网页</p>
        <div className="acts">
          <button type="button" className="btn" onClick={() => void copyCommand()}>
            复制命令
          </button>
          <button type="button" className="btn pri" onClick={addApp}>
            添加应用
          </button>
        </div>
      </div>
    </div>
  )
}
