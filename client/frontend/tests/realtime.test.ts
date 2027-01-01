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

test('三种目标都显示定时周期和实时开关', async () => {
  const Options = (await server.ssrLoadModule('/src/components/AutoRunOptions.vue')).default
  const props = { interval: 'day', realtime: true, encrypted: false, countRetention: false, saved: null, unlocked: false }
  for (const kind of ['archive', 'local_repository', 'remote_repository']) {
    const html = await renderToString(createSSRApp(Options, { ...props, kind }))
    assert.match(html, /<option[^>]*value=""[^>]*>停用<\/option>/)
    assert.match(html, /<option[^>]*value="hour"[^>]*>每小时<\/option>/)
    assert.match(html, /<option(?=[^>]*value="day")(?=[^>]*selected)[^>]*>每天<\/option>/)
    assert.match(html, /<option[^>]*value="week"[^>]*>每周<\/option>/)
    assert.match(html, /<input(?=[^>]*type="checkbox")(?=[^>]*checked)[^>]*>/)
    assert.doesNotMatch(html, /应用没开时的变化|覆盖同一份归档|定时备份仅适用于增量仓库/)
  }
  const plain = await renderToString(createSSRApp(Options, { ...props, kind: 'archive' }))
  assert.doesNotMatch(plain, /凭据管理器|手动备份/)

  const store = await server.ssrLoadModule('/src/store/tasks.ts')
  store.canSaveScheduleCredential.value = true
  try {
    const credentialHint = '手动备份成功后，口令将保存到 Windows 凭据管理器'
    const encrypted = { ...props, kind: 'archive', encrypted: true }
    const locked = await renderToString(createSSRApp(Options, { ...encrypted, realtime: false }))
    assert.match(locked, /role="alert"/)
    assert.ok(locked.includes(credentialHint + '</p>'))
    const ready = await renderToString(createSSRApp(Options, { ...encrypted, unlocked: true }))
    assert.doesNotMatch(ready, /role="alert"/)
    assert.ok(ready.includes(credentialHint + '</p>'))
    const off = await renderToString(createSSRApp(Options, { ...encrypted, interval: '', realtime: false }))
    assert.doesNotMatch(off, /role="alert"|凭据管理器|手动备份/)
  } finally {
    store.canSaveScheduleCredential.value = false
  }
})

test('dbkp 的保留策略只有默认选中的覆盖', async () => {
  const Options = (await server.ssrLoadModule('/src/components/RetentionOptions.vue')).default
  const html = await renderToString(createSSRApp(Options, { mode: 'count', amount: 5, path: 'A.dbkp', archive: true }))
  assert.match(html, /<input(?=[^>]*type="radio")(?=[^>]*checked)[^>]*>覆盖/)
  assert.doesNotMatch(html, /保留全部|最近 N 版|最近 N 天|预览到期版本/)
})

const task = { id: '1', name: 'Notes', source: 'D:\\Docs', destination: 'E:\\Backup\\notes.dbkp', algorithm: 'none', encrypted: false }
const remote = { ...task, id: '9', realtime: true, target_kind: 'remote_repository', destination: 'https://example.test/repos/x' }
const daily = { ...task, id: '8', name: 'DDIA', target_kind: 'local_repository', destination: 'E:\\DDIA', schedule: { interval: 'day', next_run: 0 } }
const reply = (tasks: object[], locked: string[]) => async () =>
  ({ code: 0, tasks, locked_schedules: locked, saved_schedules: [], can_save_schedule_credential: false })
const lockList = (tasks: object[], locked: string[]) =>
  ({ value: { go: { main: { App: { ListTasks: reply(tasks, locked) } } } }, configurable: true })

test('首页卡片只用图标表明实时备份，待解锁时提醒手动备份', async () => {
  const TaskCard = (await server.ssrLoadModule('/src/components/TaskCard.vue')).default as Component
  const TaskTable = (await server.ssrLoadModule('/src/components/TaskTable.vue')).default as Component
  const store = await server.ssrLoadModule('/src/store/tasks.ts')
  const list = [remote, daily]
  Object.defineProperty(globalThis, 'window', lockList(list, []))
  try {
    await store.loadTasks()
    const unlocked = await renderToString(createSSRApp(TaskCard, { task: remote }))
    assert.match(unlocked, /aria-label="实时备份".*#i-zap/s)
    assert.doesNotMatch(unlocked, /监视中|alert-triangle/)
    const open = await renderToString(createSSRApp(TaskTable, { tasks: list }))
    assert.match(open, /实时备份 (?:<!---->)?监视中/)
    assert.doesNotMatch(open, /alert-triangle/)
    Object.defineProperty(globalThis, 'window', lockList(list, ['9', '8']))
    await store.loadTasks()
    const card = await renderToString(createSSRApp(TaskCard, { task: remote }))
    assert.match(card, /#i-alert-triangle.*手动备份并输入口令/s)
    const scheduled = await renderToString(createSSRApp(TaskCard, { task: daily }))
    assert.match(scheduled, /下次定时备份/)
    assert.match(scheduled, /#i-alert-triangle.*手动备份并输入口令/s)
    assert.doesNotMatch(scheduled, /待解锁|已授权/)
    const table = await renderToString(createSSRApp(TaskTable, { tasks: list }))
    assert.match(table, /实时备份 <svg[^>]*><use[^>]*alert-triangle[^>]*><\/use><\/svg>待解锁/)
    assert.match(table, /下次定时备份 <svg[^>]*><use[^>]*alert-triangle[^>]*><\/use><\/svg>[^<]*待解锁/)
    assert.doesNotMatch(await renderToString(createSSRApp(TaskCard, { task })), /alert-triangle/)
  } finally {
    Reflect.deleteProperty(globalThis, 'window')
    store.tasks.value = []
  }
})

test('hasCredential 只在要口令、开了自动备份且没待解锁的任务上为真', async () => {
  const store = await server.ssrLoadModule('/src/store/tasks.ts')
  const plain = { ...task, id: 'p', realtime: true }
  const manual = { ...task, id: 'm', target_kind: 'remote_repository', destination: 'https://example.test/repos/y' }
  const list = [remote, plain, manual]
  Object.defineProperty(globalThis, 'window', lockList(list, ['9']))
  try {
    await store.loadTasks()
    assert.equal(store.hasCredential(remote), false)
    Object.defineProperty(globalThis, 'window', lockList(list, []))
    await store.loadTasks()
    assert.equal(store.hasCredential(remote), true)
    assert.equal(store.hasCredential(plain), false)
    assert.equal(store.hasCredential(manual), false)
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
