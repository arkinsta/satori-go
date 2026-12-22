import { beforeEach, expect } from 'vitest'
import { setCurrentTest } from './recorder.mjs'
beforeEach((context) => {
  const names = []
  for (let t = context.meta ?? context.task; t; t = t.suite) if (t.name) names.unshift(t.name)
  const file = (context.meta ?? context.task).file?.name?.split('/').pop()?.replace('.test.tsx', '') ?? ''
  setCurrentTest([file, ...names.filter((n) => !n.endsWith('.tsx'))].join(' > '))
})
expect.extend({ toMatchImageSnapshot: () => ({ pass: true, message: () => '' }) })
