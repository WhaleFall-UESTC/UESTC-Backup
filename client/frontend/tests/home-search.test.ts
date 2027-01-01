import assert from 'node:assert/strict'
import { after, afterEach, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createSSRApp, type Component } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { createServer, type ViteDevServer } from 'vite'

let server: ViteDevServer
let HomePage: Component
let store: typeof import('../src/store/tasks.ts')

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    server: { middlewareMode: true, ws: false },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  HomePage = (await server.ssrLoadModule('/src/pages/HomePage.vue')).default
  store = await server.ssrLoadModule('/src/store/tasks.ts')
})

beforeEach(() => {
  store.taskQuery.value = ''
  store.tasks.value = [
    { id: '1', name: 'Weekly Docs', source: 'D:\\Docs', destination: 'E:\\Backup\\weekly.dbkp', algorithm: 'none', encrypted: false },
    { id: '2', name: '照片备份', source: 'D:\\Photos', destination: 'E:\\Backup\\photos.dbkp', algorithm: 'none', encrypted: false },
  ]
})

afterEach(() => {
  store.taskQuery.value = ''
  store.tasks.value = []
})

after(async () => {
  await server.close()
})

test('英文任务搜索不区分大小写并随查询即时更新', async () => {
  const all = await renderToString(createSSRApp(HomePage))
  assert.match(all, /Weekly Docs/)
  assert.match(all, /照片备份/)

  store.taskQuery.value = 'WEEK'
  const html = await renderToString(createSSRApp(HomePage))

  assert.match(html, /Weekly Docs/)
  assert.doesNotMatch(html, /照片备份/)
})

test('中文任务搜索仍然即时筛选', async () => {
  store.taskQuery.value = '照片'
  const html = await renderToString(createSSRApp(HomePage))

  assert.match(html, /照片备份/)
  assert.doesNotMatch(html, /Weekly Docs/)
})

test('目标缩写后仍可按完整路径搜索', async () => {
  const { setHomePath } = await server.ssrLoadModule('/src/display-path.ts')
  setHomePath('E:\\Backup')
  try {
    store.taskQuery.value = 'E:\\Backup\\weekly'
    const html = await renderToString(createSSRApp(HomePage))
    assert.match(html, /~\\weekly\.dbkp/)
    assert.doesNotMatch(html, /照片备份/)
  } finally {
    setHomePath('')
  }
})
