// Replaces test/utils.tsx: only the SVG is needed, not images.
import { beforeAll } from 'vitest'
import { join } from 'node:path'
import { readFile } from 'node:fs/promises'
export const getDynamicAsset = (text) => readFile(join(process.cwd(), 'test/assets', text))
export const loadDynamicAsset = async (code, text) => [{
  name: `satori_${code}_fallback_${text}`, data: await getDynamicAsset(text), weight: 400, style: 'normal',
  lang: code === 'unknown' ? undefined : code.split('|')[0],
}]
export function initFonts(callback) {
  beforeAll(async () => callback([{ name: 'Roboto', data: await getDynamicAsset('Roboto-Regular.ttf'), weight: 400, style: 'normal' }]))
}
export const toImage = async () => Buffer.alloc(0)
