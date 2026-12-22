// Runs Satori's test suite with the recorder. See ../README.md.
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
const here = import.meta.dirname
const recorder = join(here, 'recorder.mjs')
export default {
  root: process.env.SATORI_DIR,
  plugins: [
    {
      name: 'record',
      enforce: 'pre',
      resolveId(id, importer) {
        // Tests that import internal modules only need them to load.
        if (/layout\/pkg\/layout\.js$|^sharp$|^@resvg\/resvg-js$/.test(id)) return join(here, 'stubs.mjs')
        if (id === '@shuding/opentype.js') return join(process.env.SATORI_DIR, 'node_modules/@shuding/opentype.js/dist/opentype.module.js')
        if (!importer?.includes('/test/')) return
        if (/src\/jsx\/jsx-(dev-)?runtime(\.js)?$/.test(id)) return join(process.env.SATORI_DIR, 'src/jsx/jsx-runtime.ts')
        if (/^\.\.?\/(\.\.\/)?src\/index(\.js)?$/.test(id)) return recorder
        if (/^\.\/utils(\.js)?$/.test(id)) return join(here, 'utils.mjs')
      },
      load(id) {
        if (id.endsWith('.wasm')) return `export default Uint8Array.from(Buffer.from('${readFileSync(id).toString('base64')}', 'base64'))`
      },
    },
  ],
  test: {
    include: ['test/*.test.tsx'],
    exclude: ['**/canvas.test.tsx', '**/layout.test.tsx', '**/node_modules/**'],
    setupFiles: [join(here, 'setup.mjs')],
    threads: true,
    minThreads: 1,
    maxThreads: 4,
    testTimeout: 20000,
  },
  server: { fs: { strict: false } },
}
