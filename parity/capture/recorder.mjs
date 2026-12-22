// Stands in for `../src/index.js` of Satori's tests: calls the published
// Satori and records the input, the assets it loaded and the output, as a
// fixture for `go run ./parity`.
import { createHash } from 'node:crypto'
import { mkdirSync, writeFileSync, existsSync } from 'node:fs'
import { join } from 'node:path'
import satori from 'satori'

const out = process.env.SATORI_CAPTURE_DIR
mkdirSync(join(out, 'cases'), { recursive: true })
mkdirSync(join(out, 'fonts'), { recursive: true })

const sha = (data) => createHash('sha256').update(data).digest('hex')
const bytes = (data) =>
  data instanceof ArrayBuffer
    ? Buffer.from(data)
    : Buffer.from(data.buffer, data.byteOffset, data.byteLength)

function saveFont({ data, ...font }) {
  const buffer = bytes(data)
  const file = sha(buffer).slice(0, 16) + '.font'
  const path = join(out, 'fonts', file)
  if (!existsSync(path)) writeFileSync(path, buffer)
  return { ...font, file }
}

const isComponent = (type) =>
  typeof type === 'function' || type?.$$typeof === Symbol.for('react.forward_ref')

// Components are rendered, and values that JSON doesn't have are marked.
async function encode(value) {
  if (value === undefined || typeof value === 'function') return undefined
  if (typeof value === 'bigint') return { $bigint: String(value) }
  if (typeof value === 'number' && !Number.isFinite(value)) return { $num: String(value) }
  if (value === null || typeof value !== 'object') {
    return typeof value === 'symbol' ? undefined : value
  }
  if (value instanceof ArrayBuffer || ArrayBuffer.isView(value)) {
    return { $bytes: bytes(value).toString('base64') }
  }
  if (Array.isArray(value)) {
    return Promise.all(value.map(async (v) => (await encode(v)) ?? null))
  }
  if ('type' in value && 'props' in value) {
    const { type, props, key } = value
    if (isComponent(type)) return encode(await (type.render ?? type)(props))
    return {
      type: type === Symbol.for('react.fragment') ? 'react.fragment' : type,
      ...(key != null && { key }),
      props: await encode(props ?? {}),
    }
  }
  const result = {}
  for (const key of Object.keys(value)) {
    const encoded = await encode(value[key])
    if (encoded !== undefined) result[key] = encoded
  }
  return result
}

const seen = {}
const seenAssets = {}
let current
export const setCurrentTest = (name) => (current = { name, count: 0 })

export default async function recorded(element, options) {
  const test = current ?? { name: 'unknown', count: 0 }
  const name = `${test.name} #${++test.count}`
  const { fonts, loadAdditionalAsset, onNodeDetected, onStyleError, ...rest } = options
  const fixture = { name, lenient: !!onStyleError, fonts: (fonts ?? []).map(saveFont) }
  try {
    fixture.element = await encode(element)
    fixture.options = await encode(rest)
  } catch {}
  const assets = (fixture.assets = {})
  const remote = (fixture.remote = {})
  const originalFetch = globalThis.fetch
  globalThis.fetch = async (url, init) => {
    const response = await originalFetch(url, init)
    // The tests also use partial fakes of responses.
    const read = async (method) => {
      const value = await (response.clone?.() ?? response)[method]()
      return Buffer.from(typeof value === 'string' ? value : new Uint8Array(value))
    }
    const body = await read('arrayBuffer').catch(() => read('text')).catch(() => undefined)
    if (body) {
      seen[String(url?.url ?? url)] = remote[String(url?.url ?? url)] = {
        status: response.status ?? 200,
        type: response.headers?.get('content-type') ?? '',
        data: body.toString('base64'),
      }
    }
    return response
  }
  try {
    const svg = await satori(element, {
      ...options,
      ...(loadAdditionalAsset && {
        loadAdditionalAsset: async (code, segment) => {
          const asset = await loadAdditionalAsset(code, segment)
          seenAssets[`${code}|${segment}`] = assets[`${code}|${segment}`] =
            typeof asset === 'string' ? asset : [asset ?? []].flat().map(saveFont)
          return asset
        },
      }),
    })
    fixture.svg = svg
    return svg
  } catch (error) {
    fixture.error = String(error?.message ?? error)
    throw error
  } finally {
    globalThis.fetch = originalFetch
    if (fixture.element !== undefined) {
      // Satori caches images, so later tests don't load them again.
      const input = JSON.stringify(fixture.element)
      for (const url in seen) if (!remote[url] && input.includes(url)) remote[url] = seen[url]
      if (loadAdditionalAsset) for (const key in seenAssets) assets[key] ??= seenAssets[key]
      const json = JSON.stringify(fixture)
      writeFileSync(join(out, 'cases', sha(name + json).slice(0, 20) + '.json'), json)
    }
  }
}
export { recorded as satori, recorded as render }
