import { useEffect } from 'react'
import { openBell } from './bell'
import { deepLinkId, isTapMessage, withoutDeepLink } from './push'

/**
 * Brings a tap on a push notification home: the bell opens on the
 * notification. A window that is already open hears it from the service
 * worker in a message; otherwise the worker opens Hearth on the deep link
 * /?n=<id>, which is read once here and taken off the address so that a
 * reload does not open the bell again.
 */
export function useNotificationEntry(): void {
  useEffect(() => {
    const deepId = deepLinkId(window.location.search)
    if (deepId !== null) {
      const { pathname, search, hash } = window.location
      window.history.replaceState(window.history.state, '', pathname + withoutDeepLink(search) + hash)
      void openBell(deepId)
    }
    if (!('serviceWorker' in navigator)) return
    const onTap = (event: MessageEvent): void => {
      if (isTapMessage(event.data)) void openBell(event.data.id)
    }
    navigator.serviceWorker.addEventListener('message', onTap)
    return () => navigator.serviceWorker.removeEventListener('message', onTap)
  }, [])
}
