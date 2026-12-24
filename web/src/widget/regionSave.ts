import { t } from '../i18n'
import { api } from '../lib/api'
import type { HomeApp, WidgetCrop, WidgetSize } from '../lib/types'
import { isEmbed, servesSize, widgetFor } from '../lib/widget'
import { revertAndRefresh, toastError } from '../panels/revert'
import { validLinkUrl } from '../settings/appform'
import { regionAddress } from '../settings/preview'
import { regionDecl, regionName } from '../settings/widgetrows'
import { refreshApps, showToast } from '../state/store'

// Framing a region from the preview: which sizes can be framed now, and what
// it takes to save one. The same steps as the app page's (settings/AppPage
// does them from its own「组件」section): a size without a page region gets
// one declared first, then its crop is written; 撤销 takes the crop back — or,
// for a region declared here, the declaration too, with what followed it.

/** How long the 撤销 of a framed region stays to be taken. */
export const UNDO_MS = 10_000

const SIZE_ORDER: readonly WidgetSize[] = ['s', 'm', 'l', 'xl']

/**
 * The sizes a page region can be framed on now: those nothing serves and those
 * a page region serves — not those a template or a page of the app's own
 * serves — and none at all for an app without an address to frame on.
 */
export function pickableSizes(app: HomeApp, pageHostname: string, secure: boolean, pageOrigin?: string): WidgetSize[] {
  if (regionAddress(app, pageHostname, secure, pageOrigin) === null) return []
  return SIZE_ORDER.filter((size) => {
    const decl = widgetFor(app, size)
    return decl === null || isEmbed(decl)
  })
}

/**
 * Saves the region of `size`. Says so, with 撤销; what goes wrong is said
 * too. Resolves to whether it was saved.
 */
export async function saveRegion(
  app: HomeApp,
  size: WidgetSize,
  crop: WidgetCrop,
  pageHostname: string,
  secure: boolean,
  pageOrigin?: string,
  framedUrl?: string,
): Promise<boolean> {
  try {
    const existing = app.widgets.find((w) => isEmbed(w) && servesSize(w, size)) ?? null
    const targetUrl = framedUrl || (regionAddress(app, pageHostname, secure, pageOrigin) ?? '')
    let registered: string | undefined
    if (existing === null) {
      const decl = regionDecl(app, size, targetUrl)
      const res = await api.putWidget(app.id, decl.name, {
        source: 'embed',
        sizes: decl.sizes,
        refresh: decl.refresh,
        embed: { url: decl.embed?.url ?? '' },
      })
      registered = res.change_id
    } else if (targetUrl !== '' && validLinkUrl(targetUrl) && existing.embed?.url !== targetUrl) {
      const res = await api.putWidget(app.id, existing.name, {
        source: 'embed',
        sizes: existing.sizes,
        refresh: existing.refresh,
        embed: {
          url: targetUrl,
          ...(existing.embed?.preview_only ? { preview_only: true } : null),
        },
      })
      registered = res.change_id
    }
    const res = await api.putCrop(app.id, existing?.name ?? regionName(app, size), { size, crop })
    await refreshApps()
    const cropped = res.change_id
    const undoOf = registered !== undefined ? { id: registered, cascade: true } : cropped ? { id: cropped, cascade: false } : null
    showToast(
      t('widget.regionSaved', { size: size.toUpperCase() }),
      undoOf
        ? { actionLabel: t('menu.undo'), timeout: UNDO_MS, onAction: () => void revertAndRefresh(undoOf.id, undoOf.cascade).catch(toastError) }
        : {},
    )
    return true
  } catch (e) {
    toastError(e)
    return false
  }
}
