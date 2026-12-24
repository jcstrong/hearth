import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
// Stylesheets first: later files (home.css and the other batches' css) win ties.
import './design/base.css'
import './styles/topbar.css'
import './styles/tile.css'
import './styles/widget.css'
import './styles/menu.css'
import './styles/toast.css'
import './styles/edit.css'
import './styles/v1.css'
import { App } from './app/App'
import { syncDevice } from './app/device'
import './styles/safe-area.css'
import { installTheme } from './design/theme'
import { initLocale } from './i18n'
import { getState, subscribe } from './state/store'

async function main(): Promise<void> {
  if (import.meta.env.VITE_MOCK === '1') {
    // Dev only: the whole branch (and the mock, with its test vectors) is
    // removed from production builds.
    const { installMock } = await import('./lib/mock')
    installMock()
    const { installMockPush } = await import('./lib/mock-push')
    installMockPush()
  }
  installTheme(document.documentElement, { getTheme: () => getState().theme, subscribe })
  initLocale()
  // What kind of screen this is decides the layout; know it before the first render.
  syncDevice()
  createRoot(document.getElementById('root') as HTMLElement).render(
    <StrictMode>
      <App />
    </StrictMode>,
  )
}

void main()
