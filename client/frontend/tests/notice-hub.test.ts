import assert from 'node:assert/strict'
import { after, afterEach, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createSSRApp, type Component } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { createServer, type ViteDevServer } from 'vite'

let server: ViteDevServer
let NoticeHub: Component
let store: typeof import('../src/store/notices.ts')

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    server: { middlewareMode: true },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  NoticeHub = (await server.ssrLoadModule('/src/components/NoticeHub.vue')).default
  store = await server.ssrLoadModule('/src/store/notices.ts')
})

beforeEach(() => {
  store.dismissAll()
  store.hubOpen.value = false
})

afterEach(() => {
  store.dismissAll()
  store.hubOpen.value = false
})

after(async () => {
  await server.close()
})

test('打开历史面板时同一条通知只显示一次', async () => {
  store.notify('ok', 'unique-notice')

  const closed = await renderToString(createSSRApp(NoticeHub))
  assert.equal(closed.split('unique-notice').length - 1, 1)
  assert.equal(closed.includes('floating'), true)

  store.hubOpen.value = true
  const opened = await renderToString(createSSRApp(NoticeHub))
  assert.equal(opened.split('unique-notice').length - 1, 1)
  assert.equal(opened.includes('floating'), false)
})
