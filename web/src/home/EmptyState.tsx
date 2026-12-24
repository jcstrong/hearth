import { t, useLocale } from '../i18n'
import { api } from '../lib/api'
import { copyAsyncText } from '../lib/clipboard'
import { toastError } from '../panels/revert'
import { openSettings, showToast } from '../state/store'

function copyPublishPrompt(): void {
  void copyAsyncText(() => api.agentConnect().then((info) => info.publish_prompt))
    .then(({ ok, text }) => {
      if (ok) showToast(t('home.empty.promptCopied'))
      else showToast(t('common.copyFailedRetry'), { copyable: true, copyText: text })
    })
    .catch(toastError)
}

/**
 * Shown in the grid when there is no placed block while not editing: one
 * m-size card (visual direction §10.5). The slot is positioned by the caller,
 * like a tile.
 */
export function EmptyState({ left, top, width, height }: { left: number; top: number; width: number; height: number }) {
  useLocale()
  return (
    <div
      className="slot empty"
      style={{ transform: `translate(${left}px, ${top}px)`, width, height }}
    >
      <div className="t w">
        <h2>{t('home.empty.title')}</h2>
        <p>{t('home.empty.desc')}</p>
        <div className="acts">
          <button type="button" className="btn pri" onClick={copyPublishPrompt}>
            {t('home.empty.copyPublish')}
          </button>
          <button type="button" className="btn" onClick={() => openSettings({ page: 'general' })}>
            {t('home.empty.openSettings')}
          </button>
        </div>
      </div>
    </div>
  )
}
