import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer, type ViteDevServer } from 'vite'

let server: ViteDevServer

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    server: { middlewareMode: true, ws: false },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
})

after(async () => {
  await server.close()
})

// 绑定把 omitempty 的布尔变成可选字段：关着的任务没有 realtime，界面按 false 处理
test('任务绑定带上 realtime，关着的是 undefined', async () => {
  const { tasks } = await server.ssrLoadModule('/wailsjs/go/models.ts')
  assert.equal(new tasks.Task({ id: '1', realtime: true }).realtime, true)
  assert.equal(new tasks.Task({ id: '1' }).realtime, undefined)
})
