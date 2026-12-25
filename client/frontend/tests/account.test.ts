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
