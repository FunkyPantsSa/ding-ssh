import {createHash} from 'node:crypto'
import {expect, it, vi} from 'vitest'
import {customFonts, customFontSizes, customFontChinese, formatFontSize, importCustomFont, validateFontHeader} from './custom-fonts'

it('rejects renamed non-font files and truncated files', () => {
  expect(() => validateFontHeader(new TextEncoder().encode('this is not a font file').buffer)).toThrow('不是字体文件')
  expect(() => validateFontHeader(new ArrayBuffer(4))).toThrow('不是字体文件')
})
it('recognizes supported font signatures', () => {
  for (const signature of [0x00010000, 0x4f54544f, 0x74727565, 0x774f4646, 0x774f4632]) {
    const data = new ArrayBuffer(12)
    new DataView(data).setUint32(0, signature)
    expect(() => validateFontHeader(data)).not.toThrow()
  }
})
it('formats persisted font data sizes including large fonts', () => {
  expect(formatFontSize(200 * 1024 ** 2)).toBe('200.0 MB')
  expect(formatFontSize(2048)).toBe('2.0 KB')
})

it('imports and persists custom fonts on LAN HTTP without SubtleCrypto', async () => {
  const data = new ArrayBuffer(12)
  new DataView(data).setUint32(0, 0x774f4632)
  const file = {name: 'test.woff2', slice: () => ({arrayBuffer: async () => data}), arrayBuffer: async () => data} as unknown as File
  const stored = vi.fn()
  const database = {close: vi.fn(), transaction: () => {
    const transaction = {oncomplete: undefined as (() => void) | undefined, objectStore: () => ({put: (record: unknown, key: string) => {
      stored(record, key)
      queueMicrotask(() => transaction.oncomplete?.())
    }})}
    return transaction
  }}
  vi.stubGlobal('crypto', {})
  vi.stubGlobal('FontFace', class {async load() {return this}})
  vi.stubGlobal('indexedDB', {open: () => {
    const request = {result: database, onsuccess: undefined as (() => void) | undefined}
    queueMicrotask(() => request.onsuccess?.())
    return request
  }})
  const fontProperty = Object.getOwnPropertyDescriptor(document, 'fonts')
  const add = vi.fn()
  Object.defineProperty(document, 'fonts', {configurable: true, value: {add}})
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null)
  try {
    const name = await importCustomFont(file)
    const digest = createHash('sha256').update(new Uint8Array(data)).digest('hex')
    expect(name).toBe(`DingCustom-test.woff2-${digest.slice(0, 12)}`)
    expect(stored).toHaveBeenCalledWith({name, data}, name)
    expect(add).toHaveBeenCalledTimes(2)
    expect(customFonts.value).toContain(name)
  } finally {
    customFonts.value = []
    customFontSizes.value = {}
    customFontChinese.value = {}
    if (fontProperty) Object.defineProperty(document, 'fonts', fontProperty)
    else Reflect.deleteProperty(document, 'fonts')
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  }
})
