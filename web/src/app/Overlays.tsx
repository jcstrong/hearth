import { BoardMenu } from '../home/BoardMenu'
import { ContextMenu } from '../home/ContextMenu'
import { EdgeRail, Search } from '../home/EdgeRail'
import { Preview } from '../home/Preview'
import { useGlobalKeys } from '../home/keyboard'
import { ChangeBanner } from '../panels/ChangeBanner'
import { PanelHost } from '../panels/PanelHost'
import { LibraryPanel, LibraryMenu } from '../edit/LibraryPanel'
import { useEditKeys } from '../edit/useEditKeys'
import { BellPanel } from '../notify/BellPanel'
import { SettingsDialog } from '../settings/SettingsDialog'
import { Toast } from './Toast'

/**
 * Everything that floats above the home screen. Each piece decides itself
 * whether it is open. The shortcut column of a phone held sideways is not an
 * overlay in the sense of covering something — the home screen leaves room
 * for it — but it lives outside <main>, so it is mounted here too.
 */
export function Overlays() {
  useGlobalKeys()
  useEditKeys()
  return (
    <>
      <EdgeRail />
      <ContextMenu />
      <BoardMenu />
      <LibraryMenu />
      <Preview />
      <PanelHost />
      <LibraryPanel />
      <BellPanel />
      <SettingsDialog />
      <Search />
      <ChangeBanner />
      <Toast />
    </>
  )
}
