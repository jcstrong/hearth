import type { HomeApp } from '../lib/types'
import type { SettingsRoute } from '../state/store'

// Pure helpers of the settings window's left column and title (batch plan
// §3.3). Nothing here touches the DOM or the store.

/** The icon of a Hearth entry; the apps show their own icon instead. */
export type SideIcon = 'general' | 'notify' | 'network' | 'diagnostics'

export interface SideEntry {
  route: SettingsRoute
  label: string
  app?: HomeApp
  icon?: SideIcon
}
export interface SideGroup {
  label: string
  entries: SideEntry[]
}

/** The left column: the Hearth group, each entry with its icon, then every app (builtin included) with its own icon, by name, zh-Hans-CN collation. */
export function sideEntries(apps: HomeApp[]): SideGroup[] {
  return [
    {
      label: 'Hearth',
      entries: [
        { route: { page: 'general' }, label: '通用', icon: 'general' },
        { route: { page: 'notify' }, label: '通知', icon: 'notify' },
        { route: { page: 'network' }, label: '网络与远程访问', icon: 'network' },
        { route: { page: 'diagnostics' }, label: '诊断', icon: 'diagnostics' },
      ],
    },
    {
      label: '应用',
      entries: [...apps]
        .sort((a, b) => a.name.localeCompare(b.name, 'zh-Hans-CN'))
        .map((app) => ({ route: { page: 'app' as const, appId: app.id }, label: app.name, app })),
    },
  ]
}

/** The right pane's title (batch plan §3.3); a missing app is just 「应用」. */
export function titleFor(route: SettingsRoute, apps: HomeApp[]): string {
  switch (route.page) {
    case 'general':
      return '通用'
    case 'notify':
      return '通知'
    case 'network':
      return '网络与远程访问'
    case 'diagnostics':
      return '诊断'
    case 'app':
      return apps.find((a) => a.id === route.appId)?.name ?? '应用'
    case 'spacer':
      return '把留白块变成应用'
    case 'manual':
      return '手动添加应用'
  }
}

/** Which view the phone opens on (batch plan §3.3): general starts at the list. */
export function initialView(route: SettingsRoute): 'list' | 'detail' {
  return route.page === 'general' ? 'list' : 'detail'
}

/** Same page and, for app / spacer, the same id / key. */
export function routeEquals(a: SettingsRoute | null, b: SettingsRoute | null): boolean {
  if (a === b) return true
  if (!a || !b || a.page !== b.page) return false
  if (a.page === 'app' && b.page === 'app') return a.appId === b.appId
  if (a.page === 'spacer' && b.page === 'spacer') return a.key === b.key
  return true
}
