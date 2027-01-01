import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createSSRApp, type Component } from 'vue'
import { renderToString } from 'vue/server-renderer'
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

test('三种目标都显示文件变化时备份，归档附覆盖提示，按版数保留时提示版本增多', async () => {
  const Options = (await server.ssrLoadModule('/src/components/AutoRunOptions.vue')).default
  const props = { interval: '', realtime: true, encrypted: false, countRetention: false, saved: null }
  for (const kind of ['archive', 'local_repository', 'remote_repository']) {
    const html = await renderToString(createSSRApp(Options, { ...props, kind }))
    assert.match(html, /文件变化时备份/)
    assert.match(html, /type="checkbox"/)
    assert.match(html, /应用没开时的变化/)
  }
  const archive = await renderToString(createSSRApp(Options, { ...props, kind: 'archive' }))
  assert.match(archive, /覆盖同一份归档/)
  assert.match(archive, /定时备份仅适用于增量仓库/)
  assert.doesNotMatch(archive, /凭据管理器|手动备份一次/)
  const local = await renderToString(createSSRApp(Options, { ...props, kind: 'local_repository', countRetention: true }))
  assert.match(local, /保留最近 N 版/)
  assert.doesNotMatch(local, /覆盖同一份归档/)
  const off = await renderToString(createSSRApp(Options, { ...props, kind: 'local_repository', realtime: false }))
  assert.doesNotMatch(off, /应用没开时的变化|保留最近 N 版|凭据管理器|手动备份一次/)
  // 加密归档开了实时也要口令，提示和定时共用
  const encrypted = await renderToString(createSSRApp(Options, { ...props, kind: 'archive', encrypted: true }))
  assert.match(encrypted, /手动备份一次/)
})

const task = { id: '1', name: 'Notes', source: 'D:\\Docs', destination: 'E:\\Backup\\notes.dbkp', algorithm: 'none', encrypted: false }

test('首页卡片和表格显示实时备份是监视中还是待解锁', async () => {
  const TaskCard = (await server.ssrLoadModule('/src/components/TaskCard.vue')).default as Component
  const TaskTable = (await server.ssrLoadModule('/src/components/TaskTable.vue')).default as Component
  const store = await server.ssrLoadModule('/src/store/tasks.ts')
  const live = { ...task, id: '9', realtime: true, target_kind: 'local_repository', destination: 'E:\\Backup' }
  const reply = (locked: string[]) => async () =>
    ({ code: 0, tasks: [], locked_schedules: locked, saved_schedules: [], can_save_schedule_credential: false })
  Object.defineProperty(globalThis, 'window', { value: { go: { main: { App: { ListTasks: reply([]) } } } }, configurable: true })
  try {
    await store.loadTasks()
    assert.match(await renderToString(createSSRApp(TaskCard, { task: live })), /实时备份.*监视中/s)
    assert.match(await renderToString(createSSRApp(TaskTable, { tasks: [live] })), /实时备份 监视中/)
    Object.defineProperty(globalThis, 'window', { value: { go: { main: { App: { ListTasks: reply(['9']) } } } }, configurable: true })
    await store.loadTasks()
    assert.match(await renderToString(createSSRApp(TaskCard, { task: live })), /实时备份.*待解锁/s)
    assert.match(await renderToString(createSSRApp(TaskTable, { tasks: [live] })), /实时备份 待解锁/)
    assert.doesNotMatch(await renderToString(createSSRApp(TaskCard, { task })), /实时备份/)
  } finally {
    Reflect.deleteProperty(globalThis, 'window')
    store.tasks.value = []
  }
})

test('运行记录把实时、定时和手动备份分开标', async () => {
  const HistoryList = (await server.ssrLoadModule('/src/components/HistoryList.vue')).default
  const run = { time: 0, kind: 'backup', state: 'done', files: 1, bytes: 1, skipped: 0, duration: 1, code: 0 }
  const html = await renderToString(createSSRApp(HistoryList, { records: [
    { ...run, id: 'a', trigger: 'realtime' }, { ...run, id: 'b', trigger: 'scheduled' }, { ...run, id: 'c' },
  ] }))
  assert.match(html, /实时备份 — 成功/)
  assert.match(html, /定时备份 — 成功/)
  assert.match(html, /手动备份 — 成功/)
})

test('首页对没有口令的定时和实时任务给出提醒，解锁后消失', async () => {
  const HomePage = (await server.ssrLoadModule('/src/pages/HomePage.vue')).default as Component
  const store = await server.ssrLoadModule('/src/store/tasks.ts')
  const live = { ...task, id: '9', realtime: true, target_kind: 'remote_repository', destination: 'https://example.test/repos/x' }
  const daily = { ...task, id: '8', name: 'DDIA', target_kind: 'local_repository', destination: 'E:\\DDIA', schedule: { interval: 'day', next_run: 0 } }
  const reply = (locked: string[]) => async () =>
    ({ code: 0, tasks: [live, daily], locked_schedules: locked, saved_schedules: [], can_save_schedule_credential: false })
  Object.defineProperty(globalThis, 'window', { value: { go: { main: { App: { ListTasks: reply(['9', '8']) } } } }, configurable: true })
  try {
    await store.loadTasks()
    const html = await renderToString(createSSRApp(HomePage))
    assert.match(html, /class="alert tone-warn[^"]*"[^>]*role="alert"/)
    assert.match(html, /请立即手动备份并输入口令/)
    assert.match(html, /「Notes」、「DDIA」/)
    Object.defineProperty(globalThis, 'window', { value: { go: { main: { App: { ListTasks: reply([]) } } } }, configurable: true })
    await store.loadTasks()
    assert.doesNotMatch(await renderToString(createSSRApp(HomePage)), /手动备份并输入口令/)
  } finally {
    Reflect.deleteProperty(globalThis, 'window')
    store.tasks.value = []
  }
})

test('realtime 随任务存进去，口令只替需要口令的自动备份任务保存', async () => {
  let added: Record<string, unknown> | undefined
  const App = { AddTask: async (t: Record<string, unknown>) => { added = t; return { code: 0 } } }
  Object.defineProperty(globalThis, 'window', { value: { go: { main: { App } } }, configurable: true })
  try {
    const api = await server.ssrLoadModule('/src/api/index.ts')
    const { tasks } = await server.ssrLoadModule('/wailsjs/go/models.ts')
    const store = await server.ssrLoadModule('/src/store/tasks.ts')
    await api.addTask(new tasks.Task({ id: '', name: 'x', realtime: true }))
    assert.equal(added?.realtime, true)
    store.canSaveScheduleCredential.value = true
    const archive = { id: 'a', target_kind: 'archive', encrypted: true, realtime: true }
    const plain = { id: 'p', target_kind: 'archive', encrypted: false, realtime: true }
    const scheduled = { id: 's', target_kind: 'local_repository', schedule: { interval: 'day', next_run: 0 } }
    assert.equal(store.savesCredential(archive as never), true)
    assert.equal(store.savesCredential(plain as never), false)
    assert.equal(store.savesCredential(scheduled as never), true)
    assert.equal(store.savesCredential({ id: 'm', target_kind: 'archive', encrypted: false } as never), false)
  } finally {
    Reflect.deleteProperty(globalThis, 'window')
  }
})
