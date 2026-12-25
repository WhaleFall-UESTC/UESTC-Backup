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
    server: { middlewareMode: true, ws: false },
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

test('全部关闭后通知弹窗一起收起', async () => {
  store.notify('ok', '第一条')
  store.notify('warn', '第二条')
  store.hubOpen.value = true

  store.dismissAll()
  const html = await renderToString(createSSRApp(NoticeHub))

  assert.equal(store.hubOpen.value, false)
  assert.equal(store.noticeToast.value, 0)
  assert.equal(store.notices.value.length, 0)
  assert.equal(html.includes('hub-panel'), false)
})

test('通知自动收起后铃铛清除红点，历史仍可查阅', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  store.notify('ok', '备份完成')
  assert.match(await renderToString(createSSRApp(NoticeHub)), /hub-badge/)

  t.mock.timers.tick(5000)
  assert.doesNotMatch(await renderToString(createSSRApp(NoticeHub)), /hub-badge/)
  store.hubOpen.value = true
  assert.match(await renderToString(createSSRApp(NoticeHub)), /备份完成/)
})

test('远端备份失败时显示恢复提示，漏读记录不覆盖上次成功时间', async (t) => {
  const jobs = await server.ssrLoadModule('/src/store/jobs.ts')
  const tasks = await server.ssrLoadModule('/src/store/tasks.ts')
  const handlers = new Map<string, (event: unknown) => void>()
  const runtime = { EventsOnMultiple: (name: string, fn: (event: unknown) => void) => handlers.set(name, fn) }
  const App = { GetJobs: async () => [], ListHistory: async () => ({ code: 0, history: [] }) }
  Object.defineProperty(globalThis, 'window', { value: { runtime, go: { main: { App } } }, configurable: true })
  t.after(() => Reflect.deleteProperty(globalThis, 'window'))
  jobs.initJobs()
  const finish = handlers.get('job:finished')!
  for (const [code, message] of [
    [5, '远端服务暂不可用，请检查网络和服务状态后重试'],
    [5, '远端仓库空间不足，请释放空间后重试'],
    [11, '会话已过期，请重新登录'],
    [8, '仓库口令无效，请重新解锁后重试'],
  ] as const) {
    tasks.recordRun('remote', { state: 'ok', at: 123 })
    const result = { code, message, skipped: 1, skips: [{ path: 'busy.txt', reason: 'busy' }] }
    finish({ kind: 'backup', task: '远端', task_id: 'remote', state: 'failed', result })
    assert.equal(tasks.lastRuns.value.remote.state, 'fail')
    assert.equal(tasks.lastRuns.value.remote.okAt, 123)
    const html = await renderToString(createSSRApp(NoticeHub))
    assert.match(html, /备份失败/)
    assert.ok(html.includes(message))
    assert.doesNotMatch(html, /备份完成/)
  }
})
