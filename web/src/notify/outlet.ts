// Words for the ways a notification goes out, as the bell and the
// notification page use them. Pure: nothing here touches the DOM or the store.

/** What the lists call a way out; an older server's own word when it is none Hearth knows. */
export function outletLabel(outlet: string | undefined): string | undefined {
  switch (outlet) {
    case 'bark':
      return 'Bark'
    case 'webpush':
      return 'Web Push'
    default:
      return outlet || undefined
  }
}

/**
 * The way and the device a failed delivery went to, "Bark · iphone"; null
 * when the server named neither (it may be older than these two fields).
 */
export function failureSource(failure: { outlet?: string; device?: string } | null | undefined): string | null {
  if (!failure) return null
  const parts = [outletLabel(failure.outlet), failure.device?.trim() || undefined].filter((p): p is string => p !== undefined && p !== '')
  return parts.length > 0 ? parts.join(' · ') : null
}
