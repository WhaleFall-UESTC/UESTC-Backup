import assert from 'node:assert/strict'
import { after, afterEach, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { effectScope, nextTick, ref } from 'vue'
import { createServer, type ViteDevServer } from 'vite'
import type { useRestoreFlow as createFlow } from '../src/restore-flow'

let server: ViteDevServer
let useRestoreFlow: typeof createFlow
let jobs: typeof import('../src/store/jobs')
let dismissAll: typeof import('../src/store/notices').dismissAll
let ErrCode: typeof import('../src/api').ErrCode
let scope: ReturnType<typeof effectScope>

const archive = 'E:/backup/weekly.dbkp'
const local = 'E:/backup'
const remote = 'https://backup.example/repos/team'
const records = [{ path: 'notes.txt', kind: 1, size: 42, mod_time: '2026-12-23' }]
const only = ['notes.txt']
const versions = [
  { id: 'old', created_at: '2026-12-23' },
  { id: 'new', created_at: '2026-12-24' },
]
const expired = { code: 11, message: '请重新登录' }
const unlocked = { code: 0, records }

function repository(path: string) {
  return { code: 0, path, versions }
}

function bindings() {
  return {
    GetSettings: async () => ({ code: 0, settings: { restore_conflict: 2 } }),
    InspectArchive: async () => ({ code: 0, encrypted: false }),
    BrowseArchive: async (_path: string, _password: string) => unlocked,
    OpenLocalRepository: async (path: string) => repository(path),
    OpenRemoteRepository: async (path: string) => repository(path),
    DeleteRepositoryVersion: async (_path: string, id: string, _password: string) => ({ code: 0, id }),
    BrowseRepository: async (_path: string, _version: string, _password: string) => unlocked,
    StartRepositoryVerify: async (_path: string, _version: string, _password: string) => ({ code: 0, job_id: 'verify' }),
    StartRepositoryRestore: async (..._args: unknown[]) => ({ code: 0, job_id: 'restore' }),
    StartRestore: async (..._args: unknown[]) => ({ code: 0, job_id: 'restore' }),
    CancelJob: async (_id: string) => ({ code: 0 }),
  }
}

let app: ReturnType<typeof bindings>

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    server: { middlewareMode: true, ws: false },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  useRestoreFlow = (await server.ssrLoadModule('/src/restore-flow.ts')).useRestoreFlow
  dismissAll = (await server.ssrLoadModule('/src/store/notices.ts')).dismissAll
  ErrCode = (await server.ssrLoadModule('/src/api/index.ts')).ErrCode
  jobs = await server.ssrLoadModule('/src/store/jobs.ts') as typeof jobs
})

beforeEach(() => {
  app = bindings()
  Object.defineProperty(globalThis, 'window', { value: { go: { main: { App: app } } }, configurable: true })
  scope = effectScope()
  jobs.currentJob.value = jobs.lastJob.value = null
})

afterEach(() => {
  scope?.stop()
  dismissAll?.()
  Reflect.deleteProperty(globalThis, 'window')
})

after(async () => {
  await server.close()
})

function wizard(confirm = (_path: string) => true, visible = ref(true)) {
  return scope.run(() => useRestoreFlow(confirm, visible))!
}

async function finish(id: string, kind: string, state: string, code = 0) {
  jobs.currentJob.value = null
  jobs.lastJob.value = {
    id, kind, state, task: '', task_id: '', phase: '', path: '',
    done_files: 1, total_files: 1, done_bytes: 42, total_bytes: 42,
    result: state === 'cancelled' ? undefined : {
      code, message: '作业失败', files: 1, bytes: 42, skipped: 0, renamed: 0, duration: 0, skips: [], unsupported: [],
    },
  }
  await new Promise<void>((resolve) => setImmediate(resolve))
}

async function chooseVersion(flow: ReturnType<typeof wizard>, path = local, original = '') {
  await flow.openRepository(path, path === remote, original)
  assert.equal(flow.step.value, 'password')
  flow.password.value = 'pass'
  await flow.next()
  assert.equal(flow.step.value, 'version')
}

test('远端版本浏览只读文件清单，切换版本后使用新清单', async () => {
  const calls: string[] = []
  app.StartRepositoryVerify = async () => assert.fail('远端浏览不启动整版校验')
  app.BrowseRepository = async (_path, id) => {
    calls.push(id)
    return { code: 0, records: records.map(record => ({ ...record, path: id + '.txt' })) }
  }
  const flow = wizard()
  await chooseVersion(flow, remote)
  await flow.next()
  assert.equal(flow.step.value, 'files')
  assert.equal(flow.records.value[0].path, 'new.txt')
  assert.equal(flow.verifyStatus.value, null)
  flow.prev()
  flow.versionID.value = 'old'
  await flow.next()
  assert.equal(flow.step.value, 'files')
  assert.equal(flow.records.value[0].path, 'old.txt')
  assert.deepEqual(calls, ['new', 'old'])
})

test('本地仓库后台校验完成后进入文件选择', async () => {
  const visible = ref(true)
  const flow = wizard(undefined, visible)
  await chooseVersion(flow)
  await flow.next()
  visible.value = false
  await nextTick()
  visible.value = true
  assert.equal(flow.view.value, 'progress')
  assert.equal(flow.verifying.value, true)
  assert.equal(flow.running.value, true)
  visible.value = false
  await finish('verify', 'verify', 'done')
  visible.value = true
  assert.equal(flow.step.value, 'files')
  assert.match(flow.verifyStatus.value?.text ?? '', /校验通过/)
})

test('还原向导切页保留口令、勾选、目标和进行中的作业', async () => {
  const visible = ref(true)
  const flow = wizard(undefined, visible)
  app.InspectArchive = async () => ({ code: 0, encrypted: true })
  await flow.openArchive(archive)
  flow.password.value = 'pass'
  visible.value = false
  await nextTick()
  visible.value = true
  assert.equal(flow.step.value, 'password')
  assert.equal(flow.password.value, 'pass')
  await flow.next()
  flow.selectFiles({ only, files: 1, bytes: 42 })
  visible.value = false
  await nextTick()
  visible.value = true
  assert.equal(flow.step.value, 'files')
  await flow.next()
  flow.target.value = 'D:/restored'
  visible.value = false
  await nextTick()
  visible.value = true
  assert.equal(flow.step.value, 'options')
  assert.equal(flow.target.value, 'D:/restored')
  await flow.next()
  visible.value = false
  await nextTick()
  visible.value = true
  assert.equal(flow.view.value, 'progress')
  assert.equal(flow.running.value, true)
})

for (const state of ['done', 'failed', 'cancelled']) {
  test('后台还原完成后切页保留结果，成功页仅显示一次 ' + state, async () => {
    const visible = ref(true)
    const flow = wizard(undefined, visible)
    await flow.openArchive(archive)
    flow.selectFiles({ only, files: 1, bytes: 42 })
    await flow.next()
    flow.target.value = 'D:/restored'
    await flow.next()
    visible.value = false
    await finish('restore', 'restore', state)
    assert.equal(flow.displayJob.value?.state, state)
    visible.value = true
    await nextTick()
    assert.equal(flow.view.value, 'progress')
    assert.equal(flow.displayJob.value?.state, state)
    visible.value = false
    await nextTick()
    visible.value = true
    await nextTick()
    assert.equal(flow.view.value, state === 'done' ? 'pick' : 'progress')
    if (state === 'done') assert.equal(flow.displayJob.value, null)
    else {
      assert.equal(flow.displayJob.value?.state, state)
      flow.again()
      assert.equal(flow.step.value, 'options')
      assert.equal(flow.target.value, 'D:/restored')
    }
  })
}

test('任务归档直进文件选择，部分还原沿用原位置，覆盖先确认', async () => {
  const destinations: string[] = []
  const requests: unknown[][] = []
  app.StartRestore = async (...args) => {
    requests.push(args)
    return { code: 0, job_id: 'restore' }
  }
  const flow = wizard((path) => destinations.push(path) === 2)
  await flow.openArchive(archive, 'D:/docs', '每周文档')
  assert.equal(flow.step.value, 'files')
  assert.deepEqual(flow.records.value, records)
  flow.selectFiles({ only, files: 1, bytes: 42 })
  await flow.next()
  flow.conflict.value = 1
  await flow.next()
  assert.equal(flow.step.value, 'options')
  assert.deepEqual(requests, [])
  await flow.next()
  assert.deepEqual(destinations, ['D:/docs', 'D:/docs'])
  assert.deepEqual(requests, [[archive, 'D:/docs', '', 1, only]])
  await finish('restore', 'restore', 'done')
  await finish('unrelated', 'backup', 'done')
  assert.equal(flow.displayJob.value?.state, 'done')
  assert.equal(flow.displayJob.value?.id, 'restore')
})

test('加密归档口令错误后可重试，切换来源清除旧选择', async () => {
  app.InspectArchive = async () => ({ code: 0, encrypted: true })
  app.BrowseArchive = async (_path, password) => password === 'pass'
    ? unlocked
    : { ...unlocked, code: ErrCode.WrongPassword }
  const flow = wizard()
  await flow.openArchive(archive)
  assert.equal(flow.step.value, 'password')
  flow.password.value = 'wrong'
  await flow.next()
  assert.equal(flow.step.value, 'password')
  assert.match(flow.passwordError.value, /口令不对/)
  assert.equal(flow.password.value, '')
  flow.password.value = 'pass'
  await flow.next()
  assert.equal(flow.step.value, 'files')
  flow.selectFiles({ only, files: 1, bytes: 42 })
  await flow.next()
  flow.target.value = 'D:/old'
  flow.conflict.value = 1
  await flow.openRepository(local)
  assert.equal(flow.step.value, 'password')
  assert.equal(flow.target.value, '')
  assert.equal(flow.password.value, '')
  assert.equal(flow.conflict.value, 2)
  assert.deepEqual(flow.records.value, [])
  await flow.next()
  assert.match(flow.passwordError.value, /请输入口令/)
})

test('空仓库停在空版本列表，即使继续也不启动校验', async () => {
  app.OpenLocalRepository = async (path) => ({ ...repository(path), versions: [] })
  app.StartRepositoryVerify = async () => assert.fail('空仓库不应启动校验')
  const flow = wizard()
  await flow.openRepository(local)
  assert.equal(flow.step.value, 'version')
  assert.deepEqual(flow.versions.value, [])
  await flow.next()
  assert.equal(flow.view.value, 'flow')
})

for (const [label, path] of [['本地仓库', local], ['远端仓库', remote]] as const) {
  test(label + '任务默认还原到原位置，切到另选目录时使用手选路径', async () => {
    const confirmed: string[] = []
    const requests: unknown[][] = []
    app.StartRepositoryRestore = async (...args) => {
      requests.push(args)
      return { code: 0, job_id: 'restore' }
    }
    const flow = wizard((dst) => {
      confirmed.push(dst)
      return true
    })
    await chooseVersion(flow, path, 'D:/docs')
    await flow.next()
    await finish('verify', 'verify', 'done')
    assert.equal(flow.step.value, 'files')
    flow.selectFiles({ only, files: 1, bytes: 42 })
    await flow.next()
    assert.equal(flow.step.value, 'options')
    assert.equal(flow.originalSource.value, 'D:/docs')
    assert.equal(flow.where.value, 'original')
    assert.equal(flow.destination.value, 'D:/docs')
    flow.conflict.value = 1
    await flow.next()
    assert.deepEqual(confirmed, ['D:/docs'])
    assert.equal(flow.destination.value, 'D:/docs')
    await finish('restore', 'restore', 'done')
    assert.equal(flow.displayJob.value?.state, 'done')
    assert.equal(flow.destination.value, 'D:/docs')
    flow.again()
    flow.where.value = 'other'
    flow.target.value = ' D:/other '
    assert.equal(flow.destination.value, 'D:/other')
    await flow.next()
    assert.deepEqual(requests, [
      [path, 'new', { dst: 'D:/docs', password: 'pass', conflict: 1, only }],
      [path, 'new', { dst: 'D:/other', password: 'pass', conflict: 1, only }],
    ])
  })
}

test('直接打开仓库时不提供原位置，从任务切回也清除旧原位置', async () => {
  const flow = wizard()
  await flow.openRepository(local, false, 'D:/docs')
  assert.equal(flow.originalSource.value, 'D:/docs')
  assert.equal(flow.where.value, 'original')
  await flow.openRepository(local)
  assert.equal(flow.originalSource.value, '')
  assert.equal(flow.where.value, 'other')
  await flow.openRepository(remote, true)
  assert.equal(flow.originalSource.value, '')
  assert.equal(flow.where.value, 'other')
})

test('远端仓库任务删除版本刷新后保留原位置', async () => {
  const flow = wizard()
  await chooseVersion(flow, remote, 'D:/docs')
  app.OpenRemoteRepository = async (path) => ({ ...repository(path), versions: versions.slice(0, 1) })
  await flow.deleteRemoteVersion('new')
  assert.equal(flow.step.value, 'version')
  assert.equal(flow.originalSource.value, 'D:/docs')
  assert.equal(flow.where.value, 'original')
})

test('仓库只认领当前作业，取消后留在版本，校验通过后按选定版本还原', async () => {
  const calls: unknown[][] = []
  app.CancelJob = async (id) => {
    calls.push(['cancel', id])
    return { code: 0 }
  }
  app.BrowseRepository = async (...args) => {
    calls.push(['browse', ...args])
    return unlocked
  }
  app.StartRepositoryRestore = async (...args) => {
    calls.push(['restore', ...args])
    return { code: 0, job_id: 'restore' }
  }
  const flow = wizard()
  await chooseVersion(flow)
  assert.equal(flow.versionID.value, 'new')
  flow.versionID.value = 'old'
  await flow.next()
  await finish('another-job', 'verify', 'done')
  assert.equal(flow.view.value, 'progress')
  assert.deepEqual(calls, [])
  await flow.cancel()
  await finish('verify', 'verify', 'cancelled')
  assert.equal(flow.step.value, 'version')
  assert.match(flow.verifyStatus.value?.text ?? '', /已取消校验/)
  app.StartRepositoryVerify = async () => {
    await finish('next-verify', 'verify', 'done')
    return { code: 0, job_id: 'next-verify' }
  }
  await flow.next()
  await new Promise<void>((resolve) => setImmediate(resolve))
  assert.equal(flow.step.value, 'files')
  assert.match(flow.verifyStatus.value?.text ?? '', /校验通过/)
  flow.selectFiles({ only, files: 1, bytes: 42 })
  await flow.next()
  flow.target.value = ' D:/restored '
  await flow.next()
  assert.deepEqual(calls, [
    ['cancel', 'verify'],
    ['browse', local, 'old', 'pass'],
    ['restore', local, 'old', { dst: 'D:/restored', password: 'pass', conflict: 2, only }],
  ])
})

test('校验失败留在版本，校验口令错误退回口令步骤', async () => {
  const flow = wizard()
  await chooseVersion(flow)
  await flow.next()
  await finish('verify', 'verify', 'failed', ErrCode.Corrupted)
  assert.equal(flow.step.value, 'version')
  assert.match(flow.verifyStatus.value?.text ?? '', /校验失败/)
  app.StartRepositoryVerify = async () => ({ code: 0, job_id: 'retry' })
  await flow.next()
  await finish('retry', 'verify', 'failed', ErrCode.WrongPassword)
  assert.equal(flow.step.value, 'password')
  assert.match(flow.passwordError.value, /口令不对/)
  assert.equal(flow.password.value, '')
})

test('还原口令错误显示作业结果，重试时保留归档和目标目录', async () => {
  app.InspectArchive = async () => ({ code: 0, encrypted: true })
  const flow = wizard()
  await flow.openArchive(archive)
  flow.password.value = 'pass'
  await flow.next()
  flow.selectFiles({ only, files: 1, bytes: 42 })
  await flow.next()
  flow.target.value = 'D:/restored'
  await flow.next()
  await finish('restore', 'restore', 'failed', ErrCode.WrongPassword)
  assert.equal(flow.displayJob.value?.state, 'failed')
  assert.equal(flow.canRetryPassword.value, true)
  flow.retryPassword()
  assert.equal(flow.step.value, 'password')
  assert.equal(flow.password.value, '')
  assert.equal(flow.target.value, 'D:/restored')
  assert.equal(flow.archive.value?.path, archive)
  assert.deepEqual(flow.records.value, [])
})

test('远端只删除确认过的版本，刷新后清空旧选择', async () => {
  const flow = wizard()
  await chooseVersion(flow, remote)
  const requests: string[][] = []
  app.DeleteRepositoryVersion = async (path, id, password) => {
    requests.push([path, id, password])
    return { code: 0, id }
  }
  await flow.deleteRemoteVersion('old')
  assert.deepEqual(requests, [])
  flow.versionID.value = 'old'
  app.OpenRemoteRepository = async (path) => ({ ...repository(path), versions: versions.slice(1) })
  await flow.deleteRemoteVersion('old')
  assert.deepEqual(requests, [[remote, 'old', 'pass']])
  assert.equal(flow.versionID.value, 'new')
  assert.equal(flow.step.value, 'version')
  assert.deepEqual(flow.records.value, [])
  app.OpenRemoteRepository = async (path) => ({ ...repository(path), versions: [] })
  await flow.deleteRemoteVersion('new')
  assert.equal(flow.versionID.value, '')
  assert.equal(flow.password.value, '')
})

test('删除远端版本时口令错误可重试，版本已不存在则刷新', async () => {
  const flow = wizard()
  await chooseVersion(flow, remote)
  app.DeleteRepositoryVersion = async () => ({ code: ErrCode.WrongPassword, id: '' })
  await flow.deleteRemoteVersion('new')
  assert.equal(flow.step.value, 'password')
  assert.equal(flow.password.value, '')
  assert.equal(flow.versions.value.length, 2)
  flow.password.value = 'correct'
  await flow.next()
  app.DeleteRepositoryVersion = async () => ({ code: ErrCode.InvalidArgument, id: '' })
  app.OpenRemoteRepository = async (path) => ({ ...repository(path), versions: versions.slice(0, 1) })
  await flow.deleteRemoteVersion('new')
  assert.equal(flow.versionID.value, 'old')
})

for (const stage of ['open', 'browse', 'start', 'result', 'delete']) {
  test('远端会话过期后保留仓库目标，等待重新登录 ' + stage, async () => {
    const flow = wizard()
    if (stage === 'open') {
      app.OpenRemoteRepository = async (path) => ({ ...repository(path), ...expired })
      await flow.openRepository(remote, true)
    } else if (stage === 'delete') {
      await chooseVersion(flow, remote)
      app.DeleteRepositoryVersion = async () => ({ ...expired, id: '' })
      await flow.deleteRemoteVersion('new')
    } else {
      await chooseVersion(flow, remote)
      if (stage === 'browse') app.BrowseRepository = async () => ({ ...unlocked, ...expired })
      await flow.next()
      if (stage === 'start' || stage === 'result') {
        flow.selectFiles({ only, files: 1, bytes: 42 })
        await flow.next()
        flow.target.value = 'D:/restored'
        if (stage === 'start') app.StartRepositoryRestore = async () => ({ ...expired, job_id: '' })
        await flow.next()
        if (stage === 'result') {
          await finish('restore', 'restore', 'failed', ErrCode.RemoteLoginRequired)
        }
      }
    }
    assert.equal(flow.view.value, 'remote')
    assert.equal(flow.remoteLoginPath.value, remote)
    assert.equal(flow.remoteTarget.value, '')
    assert.equal(flow.password.value, '')
    assert.equal(flow.target.value, '')
    assert.equal(flow.displayJob.value, null)
    assert.deepEqual(flow.records.value, [])
    app.OpenRemoteRepository = async (path) => repository(path)
    await flow.openRepository(remote, true)
    assert.equal(flow.step.value, 'password')
    assert.equal(flow.remoteLoginPath.value, '')
  })
}
