// Records the website sections of Satori's fidelity suite as fixtures.
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import satori, { setCurrentTest } from './recorder.mjs'

const dir = join(process.env.SATORI_DIR!, 'test/fidelity')
const { cases } = await import(pathToFileURL(join(dir, 'cases.ts')).href)
const { loadFonts, readSnapshot, toSatori } = await import(pathToFileURL(join(dir, 'snapshot.ts')).href)
for (const { name, fonts } of cases) {
  const snapshot = readSnapshot(name)
  setCurrentTest(`website > ${name}`)
  try {
    await satori(toSatori(snapshot), {
      width: snapshot.width, height: snapshot.height, fonts: loadFonts(fonts),
      graphemeImages: snapshot.emoji, onStyleError() {},
    })
  } catch (error) {
    console.error(name, error)
  }
}
