import { useEffect } from 'react'
import { HomeScreen } from '../home/HomeScreen'
import { useViewportWidth } from '../home/geometry'
import { panelMode, panelSide } from '../grid/device'
import { useNotificationEntry } from '../notify/useNotificationEntry'
import { loadAll, startSync, useStore } from '../state/store'
import { Overlays } from './Overlays'
import { useDeviceSync } from './device'

export function App() {
  const boot = useStore((s) => s.boot)
  const editing = useStore((s) => s.edit !== null)
  const panel = useStore((s) => s.ui.panel)
  const device = useStore((s) => s.device)
  const width = useViewportWidth()
  useDeviceSync()
  useNotificationEntry()
  useEffect(() => startSync(), [])

  // How a panel that belongs to the home screen (the edit panels) is shown —
  // beside it, which then leaves room for it, or in its place — and on which
  // edge. The stylesheets key on the two attributes.
  const mode = panel !== null ? panelMode(device.cls, device.orientation, width) : null
  const side = mode === 'side' ? panelSide(device.rail) : null

  return (
    <div
      className={editing ? 'app editing' : 'app'}
      data-panel={mode ?? undefined}
      data-side={side ?? undefined}
    >
      {boot === 'error' ? <BootError /> : <HomeScreen />}
      <Overlays />
    </div>
  )
}

function BootError() {
  const err = useStore((s) => s.bootError)
  return (
    <div className="boot-error" role="alert">
      <h1>无法加载主屏</h1>
      <p>{err?.message}</p>
      {err?.fix_hint && <p>{err.fix_hint}</p>}
      <button type="button" className="btn pri" onClick={() => void loadAll()}>
        重试
      </button>
    </div>
  )
}
