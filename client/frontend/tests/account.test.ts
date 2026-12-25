import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'
import { displayPath } from '../src/task-target.ts'

test('hide server addresses in task and history labels', () => {
  assert.equal(displayPath('https://backup.example/repos/0123456789abcdef'), '远端仓库 · 01234567')
  assert.equal(displayPath('/Users/demo/docs'), '/Users/demo/docs')
  assert.equal(displayPath('https://backup.example/private'), '远端仓库')
})

test('global login, profile edits, expiration and logout share a single session', async () => {
  const server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    server: { middlewareMode: true, ws: false },
    appType: 'custom', optimizeDeps: { noDiscovery: true, include: [] },
  })
  const profile = { username: 'alice', email: 'test@example.org', phone: '', avatar: '😅' }
  const targets = ['https://backup.example/repos/team']
  const app = {
    LoginRemote: async (...args: string[]) => {
      assert.deepEqual(args, ['alice', 'example'])
      return { code: 0, profile, targets }
    },
    UpdateProfile: async (changed: typeof profile) => ({ code: 0, profile: changed }),
    ListRemoteRepositories: async () => ({ code: 11, message: '请重新登录' }),
    LogoutRemote: async () => ({ code: 5, message: '离线' }),
  }
  Object.defineProperty(globalThis, 'window', { value: { go: { main: { App: app } } }, configurable: true })
  try {
    const api = await server.ssrLoadModule('/src/api/index.ts')
    const { account } = await server.ssrLoadModule('/src/store/account.ts')
    await api.loginRemote('alice', 'example')
    assert.deepEqual(account.value.targets, targets)
    await api.updateProfile({ ...profile, avatar: '🐳' })
    assert.equal(account.value.profile.avatar, '🐳')
    assert.deepEqual(account.value.targets, targets)
    await assert.rejects(api.listRemoteRepositories())
    assert.equal(account.value, null)
    await api.loginRemote('alice', 'example')
    await assert.rejects(api.logoutRemote())
    assert.equal(account.value, null)
  } finally {
    Reflect.deleteProperty(globalThis, 'window')
    await server.close()
  }
})

test('切换账号清空任务、历史和通知，忽略旧响应和作业事件', async () => {
  const server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    server: { middlewareMode: true, ws: false },
    appType: 'custom', optimizeDeps: { noDiscovery: true, include: [] },
  })
  const pending = Promise.withResolvers<unknown>()
  const history = Promise.withResolvers<unknown>()
  const jobs = Promise.withResolvers<unknown>()
  const callbacks = new Map<string, (...args: unknown[]) => void>()
  const runtime = { EventsOnMultiple: (name: string, cb: (...args: unknown[]) => void) => callbacks.set(name, cb) }
  let user = 'alice'
  const App = {
    GetAccount: async () => ({ code: 0, profile: { username: user }, targets: [user] }),
    ListTasks: async () => user === 'alice' ? pending.promise : { code: 0, tasks: [{ name: user }], locked_schedules: [] },
    ListHistory: async () => user === 'alice' ? history.promise : { code: 0, history: [] },
    GetJobs: async () => user === 'alice' ? jobs.promise : [],
    LogoutRemote: async () => { user = 'guest'; return { code: 0 } },
    LoginRemote: async (name: string) => { user = name; return App.GetAccount() },
  }
  Object.defineProperty(globalThis, 'window', { value: { runtime, go: { main: { App } } }, configurable: true })
  const flush = () => new Promise(resolve => setImmediate(resolve))
  try {
    const { initWorkspace } = await server.ssrLoadModule('/src/store/workspace.ts')
    const api = await server.ssrLoadModule('/src/api/index.ts')
    const tasks = await server.ssrLoadModule('/src/store/tasks.ts')
    const nav = await server.ssrLoadModule('/src/store/nav.ts')
    const events = await server.ssrLoadModule('/src/store/jobs.ts')
    const notices = await server.ssrLoadModule('/src/store/notices.ts')
    const runs = await server.ssrLoadModule('/src/store/history.ts')
    await initWorkspace()
    tasks.tasks.value = [{ name: 'secret' }]
    tasks.taskQuery.value = 'secret'
    tasks.lastRuns.value = { secret: { state: 'ok' } }
    nav.openEditor('secret')
    notices.notify('ok', 'secret')
    await api.logoutRemote()
    await flush()
    assert.equal(nav.currentPage.value, 'home')
    assert.equal(nav.editingName.value, '')
    assert.equal(tasks.taskQuery.value, '')
    assert.equal(notices.notices.value.length, 0)
    assert.equal(tasks.tasks.value[0].name, 'guest')
    await api.loginRemote('bob', 'example')
    pending.resolve({ code: 0, tasks: [{ name: 'secret' }] })
    history.resolve({ code: 0, history: [{ task: 'secret' }] })
    jobs.resolve([{ task: 'secret', state: 'running' }])
    callbacks.get('job:finished')!({ task: 'secret', state: 'done' }, 'alice')
    callbacks.get('account:expired')!('alice')
    callbacks.get('schedule:error')!('secret', 'alice')
    await flush()
    assert.equal(tasks.tasks.value[0].name, 'bob')
    assert.deepEqual(tasks.lastRuns.value, {})
    assert.equal(runs.history.value.length, 0)
    assert.equal(events.currentJob.value, null)
    assert.equal(events.lastJob.value, null)
    assert.equal(notices.notices.value.length, 0)
    user = 'guest'
    callbacks.get('account:expired')!('bob')
    await flush()
    assert.equal(tasks.tasks.value[0].name, 'guest')
    notices.dismissAll()
  } finally {
    Reflect.deleteProperty(globalThis, 'window')
    await server.close()
  }
})
