import { useEffect } from 'react'
import { applyHead, displayName } from '../lib/favicon'
import { useStore } from '../state/store'

/**
 * Keeps the tab in step with settings and system info (batch plan §3.1):
 * link[rel=icon] points at favicon_href (created when missing; /logo.svg
 * while settings have not loaded), and the title is the home screen's name.
 * Called from the Topbar, so it runs from the moment the screen is drawn.
 */
export function useHeadSync(): void {
  const settings = useStore((s) => s.settings)
  const system = useStore((s) => s.system)
  useEffect(() => {
    applyHead(document, settings?.favicon_href || '/logo.svg', displayName(settings, system))
  }, [settings, system])
}
