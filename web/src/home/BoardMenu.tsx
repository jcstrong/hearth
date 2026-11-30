import { enterEdit, closeBoardMenu, useStore } from '../state/store'
import { MenuShell, type MenuClose } from './ContextMenu'
import { refocus } from './keyboard'

/**
 * The menu of an empty spot of the board, opened by a long press on a touch
 * screen. It is the way into editing where there is no edit button: a phone
 * held sideways has no top bar.
 */
export function BoardMenu() {
  const menu = useStore((s) => s.ui.boardMenu)
  if (!menu) return null
  const close: MenuClose = (restoreFocus, opener) => {
    closeBoardMenu()
    if (restoreFocus) refocus(opener)
  }
  return (
    <MenuShell x={menu.x} y={menu.y} label="主屏" close={close}>
      <button
        type="button"
        role="menuitem"
        className="mi"
        onClick={() => {
          closeBoardMenu()
          enterEdit()
        }}
      >
        编辑主屏
      </button>
    </MenuShell>
  )
}
