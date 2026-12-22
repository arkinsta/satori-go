const no = () => { throw new Error('not available while capturing') }
export const compute = no, parseCss = no, decodeWoff2 = no, initSync = no
export class ShapingFont { constructor() { no() } }
export class Resvg { render() { return { asPng: () => Buffer.alloc(0), pixels: Buffer.alloc(0), width: 0, height: 0 } } }
export default function sharp() {
  const result = Promise.resolve(Buffer.alloc(4))
  const chain = new Proxy(result, {
    get: (_, key) => key === 'toBuffer' ? async (o) => o?.resolveWithObject ? { data: Buffer.alloc(4), info: { width: 1, height: 1 } } : Buffer.alloc(4) : () => chain,
  })
  return chain
}
