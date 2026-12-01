import { afterEach, describe, test } from 'node:test'
import assert from 'node:assert/strict'
import { copyAsyncText } from './clipboard'

const prevWindow = Object.getOwnPropertyDescriptor(globalThis, 'window')
const prevNavigator = Object.getOwnPropertyDescriptor(globalThis, 'navigator')
const prevDocument = Object.getOwnPropertyDescriptor(globalThis, 'document')
const prevClipboardItem = Object.getOwnPropertyDescriptor(globalThis, 'ClipboardItem')

function setGlobal(key: string, value: unknown): void {
  Object.defineProperty(globalThis, key, { value, configurable: true, writable: true })
}

function restoreGlobal(key: string, desc: PropertyDescriptor | undefined): void {
  if (desc) Object.defineProperty(globalThis, key, desc)
  else Reflect.deleteProperty(globalThis, key)
}

afterEach(() => {
  restoreGlobal('window', prevWindow)
  restoreGlobal('navigator', prevNavigator)
  restoreGlobal('document', prevDocument)
  restoreGlobal('ClipboardItem', prevClipboardItem)
})

describe('copyAsyncText', () => {
  test('falls back to legacy copy outside secure context and returns fetched text', async () => {
    let copied = false
    setGlobal('window', { isSecureContext: false })
    setGlobal('navigator', {})
    setGlobal('document', {
      activeElement: null,
      body: { appendChild() {} },
      createElement() {
        return {
          value: '',
          style: {},
          setAttribute() {},
          select() {},
          remove() {},
        }
      },
      execCommand(cmd: string) {
        copied = cmd === 'copy'
        return false
      },
    })

    const res = await copyAsyncText(async () => 'hello prompt')
    assert.equal(copied, true)
    assert.deepEqual(res, { ok: false, text: 'hello prompt' })
  })

  test('uses ClipboardItem in secure context to preserve user gesture', async () => {
    let wroteItems = 0
    class MockClipboardItem {
      data: Record<string, unknown>
      constructor(data: Record<string, unknown>) {
        this.data = data
      }
    }
    setGlobal('ClipboardItem', MockClipboardItem)
    setGlobal('window', { isSecureContext: true })
    setGlobal('navigator', {
      clipboard: {
        async write(items: unknown[]) {
          wroteItems = items.length
        },
      },
    })

    const res = await copyAsyncText(async () => 'secure prompt')
    assert.equal(wroteItems, 1)
    assert.deepEqual(res, { ok: true, text: 'secure prompt' })
  })
})
