import { AppIcon } from '../icon/AppIcon'
import { t, useLocale } from '../i18n'
import type { HomeApp } from '../lib/types'
import { noAddressMessage, resolveOpenTarget } from '../lib/open'
import { appSource } from '../lib/source'
import { shortUrl } from '../panels/format'

/**
 * The preview content while there are no widgets (M3): an app card in the m
 * size (visual direction §10.2). Logo 56, name 20/600, under it where the app
 * came from (the tag the「添加应用」panel uses, then the container or the
 * process and port), description 13 (two lines at most), the address 11 in
 * t3. The status shows once the server reports one (M4). Sized by its parent;
 * Preview scales the whole card.
 */
export function AppCard({ app }: { app: HomeApp }) {
  useLocale()
  // The address a click opens, as this page would open it.
  const target = resolveOpenTarget(app, window.location.hostname, window.location.protocol === 'https:', window.location.origin)
  const source = appSource(app)
  const status = app.health === 'up' ? 'up' : app.health === 'down' ? 'down' : undefined
  return (
    <div className="appcard" data-status={status}>
      <div className="ac-logo">
        <AppIcon icon={app.icon} />
      </div>
      <div className="ac-text">
        <div className="ac-name">{app.name}</div>
        {source.tag !== '' && (
          <div className="ac-src">
            <span className={source.tag === 'Docker' ? 'tag dk' : 'tag'}>{source.tag}</span>
            {source.meta !== '' && <span className="ac-src-meta">{source.meta}</span>}
          </div>
        )}
        {status === 'up' && (
          <div className="ac-status">
            <i className="dot" />
            {t('status.up')}
          </div>
        )}
        {status === 'down' && (
          <div className="ac-status">
            <i className="dot ac-down" />
            {t('status.down')}
          </div>
        )}
        {app.description && <div className="ac-desc">{app.description}</div>}
        <div className="ac-url">{'url' in target ? shortUrl(target.url) : noAddressMessage()}</div>
      </div>
    </div>
  )
}
