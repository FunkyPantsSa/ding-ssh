import {createHash, webcrypto} from 'node:crypto'
import {afterEach, expect, it, vi} from 'vitest'
import {sha256Hex} from './sha256'

afterEach(() => vi.unstubAllGlobals())

it.each([0, 3, 55, 56, 63, 64, 65, 119, 120, 1024, (1 << 20) + 1])('hashes %i bytes on an HTTP origin without SubtleCrypto', async length => {
  vi.stubGlobal('crypto', {})
  const data = Uint8Array.from({length}, (_, index) => index % 251)
  await expect(sha256Hex(data.buffer)).resolves.toBe(createHash('sha256').update(data).digest('hex'))
})

it('keeps secure-origin and HTTP-origin font identities consistent', async () => {
  const data = new TextEncoder().encode('font bytes').buffer
  vi.stubGlobal('crypto', webcrypto)
  const secure = await sha256Hex(data)
  vi.stubGlobal('crypto', {})
  await expect(sha256Hex(data)).resolves.toBe(secure)
})
