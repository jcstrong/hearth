import { AppIcon } from '../icon/AppIcon'
import type { HomeApp } from '../lib/types'
import { NO_ADDRESS_MESSAGE, resolveOpenTarget } from '../lib/open'
import { shortUrl } from '../panels/format'

/**
 * The preview content while there are no widgets (M3): an app card in the m
 * size (visual direction §10.2). Logo 56, name 20/600, description 13 (two
 * lines at most), the address 11 in t3. The status shows once the server
 * reports one (M4). Sized by its parent; Preview scales the whole card.
 */
export function AppCard({ app }: { app: HomeApp }) {
  // The address a click opens, as this page would open it.
  const target = resolveOpenTarget(app, window.location.hostname, window.location.protocol === 'https:', window.location.origin)
  return (
    <div className="appcard">
      <div className="ac-logo">
        <AppIcon icon={app.icon} />
      </div>
      <div className="ac-text">
        <div className="ac-name">{app.name}</div>
        {app.health === 'up' && (
          <div className="ac-status">
            <i className="dot" />
            运行中
          </div>
        )}
        {app.health === 'down' && (
          <div className="ac-status">
            <i className="dot ac-down" />
            已停止
          </div>
        )}
        {app.description && <div className="ac-desc">{app.description}</div>}
        <div className="ac-url">{'url' in target ? shortUrl(target.url) : NO_ADDRESS_MESSAGE}</div>
      </div>
    </div>
  )
}
