import { t } from '../i18n'
import { toHex } from './cropColor'
import type { Point } from './crop'

// The eyedropper of the picker (widget/Picker.tsx): where it may read a
// colour from, and how it reads one off a screenshot. A page in a frame can
// be read only where the browser lets Hearth into its document — another
// origin is closed, and a page of Hearth's own is sandboxed. Everywhere else
// there are the browser's own eyedropper (Chromium, on HTTPS) and a screenshot
// the user pastes. Pure functions; Picker and the DOM do the rest.

export type EyedropTier = 'page' | 'system' | 'shot'

/** Where the eyedropper reads: the page when it can be, else the browser's own eyedropper when there is one, else a screenshot. */
export const eyedropTier = (pageReadable: boolean, systemEyedropper: boolean): EyedropTier =>
  pageReadable ? 'page' : systemEyedropper ? 'system' : 'shot'

/** What the edge panel says on a page it cannot read: why the edges stay unfilled, and what to do instead. */
export function unreadableHint(tier: EyedropTier): string {
  const how = tier === 'system' ? t('eyedrop.howSystem') : t('eyedrop.howShot')
  return t('eyedrop.unreadable', { how })
}

/**
 * What the eyedropper says on a phone, as a toast: the browser there has no
 * eyedropper that reads the screen, whatever the button promised, so the region
 * is framed on a desktop with Chrome.
 */
export function phoneEyedropHint(): string {
  return t('eyedrop.phoneHint')
}
export const PHONE_EYEDROP_HINT = '浏览器限制，手机端不支持吸管取色；建议在桌面端用 Chrome 浏览器设置'

/** The most pixels a screenshot is kept at; a larger one is scaled down to it. A phone's canvas does not go much beyond it. */
export const SHOT_MAX_AREA = 12_000_000

/** The size a picture of `width` × `height` is kept at: as it is under `maxArea`, else scaled down to it. Never smaller than a pixel, in either direction. */
export function fitImage(width: number, height: number, maxArea = SHOT_MAX_AREA): { width: number; height: number } {
  const w = Math.max(1, Math.floor(width))
  const h = Math.max(1, Math.floor(height))
  if (w * h <= maxArea) return { width: w, height: h }
  const k = Math.sqrt(maxArea / (w * h))
  // A side that rounds up to nothing would leave the other over the limit, so that one is cut to fit.
  const kept = Math.max(1, Math.floor(w * k))
  return { width: kept, height: Math.max(1, Math.min(Math.floor(h * k), Math.floor(maxArea / kept))) }
}

export interface Box {
  left: number
  top: number
  width: number
  height: number
}

/** The pixel of an image of `natural` pixels shown in `shown`, under the pointer position `client`. Outside the image: null. */
export function imagePoint(natural: { width: number; height: number }, shown: Box, client: Point): Point | null {
  if (shown.width <= 0 || shown.height <= 0) return null
  if (client.x < shown.left || client.y < shown.top || client.x >= shown.left + shown.width || client.y >= shown.top + shown.height) return null
  return {
    x: Math.min(natural.width - 1, Math.floor(((client.x - shown.left) / shown.width) * natural.width)),
    y: Math.min(natural.height - 1, Math.floor(((client.y - shown.top) / shown.height) * natural.height)),
  }
}

/** Where the floating eyedropper loupe sits in viewport coordinates, clamped inside the window. */
export function loupePosition(
  client: Point,
  size: { width: number; height: number },
  viewport: { width: number; height: number },
): Point {
  return {
    x: Math.max(10, Math.min(client.x + 16, viewport.width - size.width - 10)),
    y: Math.max(10, Math.min(client.y + 20, viewport.height - size.height - 10)),
  }
}

/** The RGBA of the pixel (`x`, `y`) in `data`, the pixels of an image `width` pixels wide. Outside the image: null. */
export function pixelAtIndex(data: ArrayLike<number>, width: number, x: number, y: number): [number, number, number, number] | null {
  if (!(x >= 0) || !(y >= 0) || x >= width) return null
  const i = (x + y * width) * 4
  if (i + 3 >= data.length) return null
  return [data[i], data[i + 1], data[i + 2], data[i + 3]]
}

/** What a paste or a drop carries; the shape of a DataTransfer. */
export interface TransferLike {
  items?: ArrayLike<{ kind: string; type: string; getAsFile?: () => File | null }> | null
  files?: ArrayLike<Blob> | null
}

const IMAGE_EXT = /\.(png|jpe?g|gif|webp|bmp|avif|heic|heif|svg)$/i

/** A picture by its MIME type, or when the type is missing, by its file name. */
const isImageType = (type: string, name = ''): boolean => type.startsWith('image/') || (type === '' && IMAGE_EXT.test(name))

/** The file name of what was pasted or dropped, where it has one that is a string. */
const fileName = (file: Blob): string => ('name' in file && typeof file.name === 'string' ? file.name : '')

/** The picture in what was pasted or dropped, if there is one. */
export function imageFileFrom(transfer: TransferLike | null | undefined): Blob | null {
  if (!transfer) return null
  const items = transfer.items
  if (items) {
    for (let i = 0; i < items.length; i++) {
      const item = items[i]
      if (item.kind !== 'file') continue
      const file = item.getAsFile?.()
      if (file && isImageType(item.type || file.type, fileName(file))) return file
    }
  }
  const files = transfer.files
  if (files) {
    for (let i = 0; i < files.length; i++) {
      const file = files[i]
      if (isImageType(file.type, fileName(file))) return file
    }
  }
  return null
}

export interface ShotImage {
  /**
   * The picture's pixels, shown as they are (it is put on the page itself)
   * and read for colours. A canvas and not an address: this page's policy
   * lets no picture load from an address the page makes for itself.
   */
  canvas: HTMLCanvasElement
}

/**
 * A decoded picture. Straight from the bytes where the browser can (that
 * road is not one the page's policy stands on); on an older browser through
 * a data address, which the policy does let a picture load from.
 */
function decodePicture(file: Blob): Promise<ImageBitmap | HTMLImageElement> {
  if (typeof createImageBitmap === 'function') return createImageBitmap(file)
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = () => reject(new Error('not a picture'))
    reader.onload = () => {
      const img = new Image()
      img.onload = () => resolve(img)
      img.onerror = () => reject(new Error('not a picture'))
      img.src = String(reader.result)
    }
    reader.readAsDataURL(file)
  })
}

/** Decodes a pasted, dropped or chosen picture for the eyedropper. Rejects when it is not a picture the browser can decode. */
export async function imageShot(file: Blob, maxArea = SHOT_MAX_AREA): Promise<ShotImage> {
  const picture = await decodePicture(file)
  const size = fitImage('naturalWidth' in picture ? picture.naturalWidth : picture.width, 'naturalHeight' in picture ? picture.naturalHeight : picture.height, maxArea)
  const canvas = document.createElement('canvas')
  canvas.width = size.width
  canvas.height = size.height
  const cx = canvas.getContext('2d', { willReadFrequently: true })
  if (!cx) throw new Error('no canvas')
  cx.drawImage(picture, 0, 0, size.width, size.height)
  if ('close' in picture) picture.close()
  return { canvas }
}

/** The colour of a pixel of a screenshot, as hex. Outside it: null. */
export function shotColor(shot: ShotImage, x: number, y: number): string | null {
  const cx = shot.canvas.getContext('2d')
  if (!cx) return null
  const px = pixelAtIndex(cx.getImageData(x, y, 1, 1).data, 1, 0, 0)
  return px ? toHex({ r: px[0], g: px[1], b: px[2] }) : null
}
