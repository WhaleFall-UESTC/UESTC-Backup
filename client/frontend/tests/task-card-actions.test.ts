import assert from 'node:assert/strict'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createSSRApp, type Component } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { createServer, type ViteDevServer } from 'vite'
import { currentPage, openRestoreTask, restoreTaskID } from '../src/store/nav.ts'

let server: ViteDevServer
let TaskCard: Component
let TaskActionsDialog: Component
let DeleteTaskDialog: Component

const task = {
  id: '1',
  name: 'Weekly Docs',
  source: 'D:\\Docs',
  destination: 'E:\\Backup\\weekly.dbkp',
  algorithm: 'none',
  encrypted: false,
}

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    server: { middlewareMode: true, ws: false },
    appType: 'custom',
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  TaskActionsDialog = (await server.ssrLoadModule('/src/components/TaskActionsDialog.vue')).default
  TaskCard = (await server.ssrLoadModule('/src/components/TaskCard.vue')).default
  DeleteTaskDialog = (await server.ssrLoadModule('/src/components/DeleteTaskDialog.vue')).default
})

afterEach(() => {
  currentPage.value = 'home'
  restoreTaskID.value = ''
})

after(async () => {
  await server.close()
})

test('任务卡片还原入口记住任务，供还原页直接打开', () => {
  openRestoreTask(task.id)

  assert.equal(currentPage.value, 'restore')
  assert.equal(restoreTaskID.value, task.id)
})

test('任务卡片的源和归档路径都是可打开按钮', async () => {
  const html = await renderToString(createSSRApp(TaskCard, { task }))

  assert.match(html, /aria-label="打开源目录"/)
  assert.match(html, /aria-label="打开归档所在目录"/)
  assert.match(html, /D:\\Docs/)
  assert.match(html, /E:\\Backup\\weekly\.dbkp/)
})

test('任务类型排在自动备份和加密标签前', async () => {
  const kinds = ['archive', 'local_repository', 'remote_repository']
  const icons = ['#i-archive', '#i-folder', '#i-database']
  const names = ['单文件归档', '本地仓库', '远端仓库']
  const intervals = ['hour', 'day', 'week']
  const periods = ['1 小时', '1 天', '1 周']
  for (const [index, target_kind] of kinds.entries()) {
    for (const scheduled of [false, true]) {
      for (const realtime of [false, true]) {
        const html = await renderToString(createSSRApp(TaskCard, {
          task: {
            ...task, target_kind, realtime, encrypted: realtime, algorithm: 'lz77',
            schedule: scheduled ? { interval: intervals[index], next_run: 1760000000 } : undefined,
          },
        }))
        const heading = html.match(/<h3 class="task-name">([^]*?)<\/h3>/)?.[1] ?? ''
        const badges = [...heading.matchAll(/<span class="tag">([^]*?)<\/span>/g)].map((match) => match[1])
        assert.ok(badges[0]?.includes(icons[index]), heading)
        assert.match(badges[0], new RegExp(`aria-label="${names[index]}"><title>${names[index]}</title>`))
        assert.equal(badges.length, 1 + Number(scheduled) + 2 * Number(realtime))
        if (scheduled) {
          assert.match(badges[1], /aria-label="定时备份"><title>定时备份<\/title>.*#i-clock/s)
          assert.ok(badges[1].endsWith(periods[index]), badges[1])
        }
        if (realtime) {
          assert.match(badges.at(-2) ?? '', /aria-label="实时备份"><title>实时备份<\/title>.*#i-zap.*<\/svg>$/s)
          assert.match(badges.at(-1) ?? '', /aria-label="已加密"><title>已加密<\/title>.*#i-lock.*<\/svg>$/s)
        }
        assert.doesNotMatch(html, /LZ77|用时|监视中|已授权/)
      }
    }
  }
})

test('只缩写系统主目录的完整路径段', async () => {
  const { displayPath, setHomePath, copyFullPath } = await server.ssrLoadModule('/src/display-path.ts')
  const home = 'C:\\Users\\Alice'
  setHomePath(home)
  try {
    assert.equal(displayPath(home), '~')
    assert.equal(displayPath('c:/users/alice/Downloads/a.b'), '~/Downloads/a.b')
    for (const path of [
      home + '2\\Docs', 'C:\\Users\\Bob\\Docs', 'D:\\Users\\Alice\\Docs',
      'https://example.test/repos/alice', home + '\\..\\Bob\\Docs',
    ]) assert.equal(displayPath(path), path)
    const source = home + '\\Docs'
    const html = await renderToString(createSSRApp(TaskCard, { task: { ...task, source } }))
    assert.match(html, /aria-label="打开源目录">~\\Docs<\/button>/)
    let copied: string | undefined
    copyFullPath({
      clipboardData: { setData: (type: string, value: string) => {
        assert.equal(type, 'text/plain')
        copied = value
      } },
      preventDefault() {},
    }, source)
    assert.equal(copied, source)

    setHomePath('/home/alice/')
    assert.equal(displayPath('/home/alice/docs'), '~/docs')
    assert.equal(displayPath('/home/Alice/docs'), '/home/Alice/docs')
  } finally {
    setHomePath('')
  }
})

test('删除弹窗默认保留归档，并允许选择一起删除', async () => {
  const html = await renderToString(createSSRApp(DeleteTaskDialog, { task }))

  assert.match(html, /确定删除/)
  assert.match(html, /type="checkbox"/)
  assert.match(html, /同时删除归档文件/)
  assert.match(html, /E:\\Backup\\weekly\.dbkp/)
  assert.doesNotMatch(html, /checked/)
})

test('本地仓库任务可打开仓库，不提供归档校验或删除', async () => {
  const local = { ...task, target_kind: 'local_repository', destination: 'E:\\Backup' }
  const actions = await renderToString(createSSRApp(TaskActionsDialog, { task: local }))
  assert.match(actions, /打开本地仓库/)
  assert.doesNotMatch(actions, /校验备份/)
  const removal = await renderToString(createSSRApp(DeleteTaskDialog, { task: local }))
  assert.doesNotMatch(removal, /type="checkbox"/)
  const card = await renderToString(createSSRApp(TaskCard, { task: local }))
  assert.match(card, /aria-label="打开本地仓库目录"/)
})

test('远端仓库标识只以文本显示', async () => {
  const { displayPath } = await server.ssrLoadModule('/src/task-target.ts')
  assert.equal(displayPath('https://backup.example/repos/0123456789abcdef'), '远端仓库 · 01234567')
  assert.equal(displayPath('https://backup.example/private'), '远端仓库')
  const remote = { ...task, target_kind: 'remote_repository', destination: 'storage:团队/weekly' }
  const card = await renderToString(createSSRApp(TaskCard, { task: remote }))
  assert.match(card, /storage:团队\/weekly/)
  assert.doesNotMatch(card, /打开(?:归档所在目录|本地仓库目录)/)
  const actions = await renderToString(createSSRApp(TaskActionsDialog, { task: remote }))
  assert.match(actions, /打开远端仓库/)
  assert.doesNotMatch(actions, /还原|打开本地仓库|校验备份/)
})

test('远端版本删除确认框标明仓库和指定版本，提示不会删除任务', async () => {
  const Dialog = (await server.ssrLoadModule('/src/components/DeleteVersionDialog.vue')).default
  const path = 'https://backup.example/repos/weekly'
  const version = { id: 'a'.repeat(32), created_at: '2026-12-25T08:00:00Z' }
  const html = await renderToString(createSSRApp(Dialog, { path, version }))
  assert.doesNotMatch(html, /backup\.example/)
  assert.match(html, /远端仓库 · weekly/)
  assert.ok(html.includes(version.id))
  assert.ok(html.includes(version.created_at))
  assert.match(html, /任务和其他版本会保留/)
  assert.match(html, /取消/)
  assert.match(html, /确认删除/)
})

test('远端备份登录后单独输入仓库口令', async () => {
  const PasswordDialog = (await server.ssrLoadModule('/src/components/PasswordDialog.vue')).default
  const remote = { ...task, target_kind: 'remote_repository', destination: 'https://backup.example/repos/team' }
  const unlocked = await renderToString(createSSRApp(PasswordDialog, { task: remote, verb: '备份' }))
  assert.match(unlocked, /仓库口令/)
  assert.match(unlocked, /开始备份/)
  assert.doesNotMatch(unlocked, /remote-server|登录密码|归档是加密的/)
})

test('仓库保留策略默认保留全部，按版数或天数时只接受正整数', async () => {
  const { retentionPolicy } = await server.ssrLoadModule('/src/task-target.ts')
  assert.deepEqual(retentionPolicy('all', ''), { mode: 'all', value: 0 })
  for (const mode of ['count', 'days']) {
    assert.deepEqual(retentionPolicy(mode, 2), { mode, value: 2 })
    for (const n of ['', 0, -1, 0.5, NaN, Infinity, 2147483648]) {
      assert.equal(retentionPolicy(mode, n), null)
    }
  }
  const Options = (await server.ssrLoadModule('/src/components/RetentionOptions.vue')).default
  const props = { path: '/repo', mode: 'all', amount: '' }
  const html = await renderToString(createSSRApp(Options, props))
  assert.match(html, /保留全部/)
  assert.match(html, /最近 N 版/)
  assert.match(html, /最近 N 天/)
  assert.doesNotMatch(html, /预览到期版本/)
  const days = await renderToString(createSSRApp(Options, { ...props, mode: 'days', amount: 7 }))
  assert.match(days, /24 小时/)
  assert.match(days, /预览到期版本/)
})

test('编辑和还原共用登录状态，隐藏服务地址和凭据', async () => {
  const RemoteTarget = (await server.ssrLoadModule('/src/components/RemoteTarget.vue')).default
  const destination = 'https://backup.example:8443/repos/team-1'
  const form = await renderToString(createSSRApp(RemoteTarget, { modelValue: destination }))
  assert.match(form, /登录或注册/)
  assert.doesNotMatch(form, /backup\.example|type="password"|证书/)
  const { account } = await server.ssrLoadModule('/src/store/account.ts')
  account.value = { profile: { username: 'alice', email: 'alice@example.org', avatar: '😅' }, targets: [destination] }
  const RestorePage = (await server.ssrLoadModule('/src/pages/RestorePage.vue')).default
  const { tasks } = await server.ssrLoadModule('/src/store/tasks.ts')
  tasks.value = [{ ...task, destination, target_kind: 'remote_repository' }]
  try {
    const html = await renderToString(createSSRApp(RestorePage))
    assert.doesNotMatch(html, /backup\.example/)
    assert.match(html, /远端仓库 · team-1/)
    const select = await renderToString(createSSRApp(RemoteTarget, { modelValue: destination }))
    assert.match(select, /team-1/)
    assert.match(select, /alice/)
    assert.doesNotMatch(select, /backup\.example|type="password"|证书/)
    const card = (await server.ssrLoadModule('/src/components/AccountCard.vue')).default
    const sidebar = await renderToString(createSSRApp(card))
    assert.match(sidebar, /😅/)
    assert.match(sidebar, /alice@example.org/)
    assert.match(html, /href="#i-database".*Weekly Docs/s)
    assert.match(html, /<button[^>]*restore-source[^>]*>[^]*?#i-database[^]*?从远端仓库还原/)
  } finally {
    account.value = null
    tasks.value = []
  }
})

test('任务还原入口按目标类型区分归档和本地仓库图标', async () => {
  const RestorePage = (await server.ssrLoadModule('/src/pages/RestorePage.vue')).default
  const { tasks } = await server.ssrLoadModule('/src/store/tasks.ts')
  tasks.value = [task, { ...task, id: '2', name: 'Local Backup', target_kind: 'local_repository' }]
  try {
    const html = await renderToString(createSSRApp(RestorePage))
    const cards = html.split('class="card pick hoverable archive-card"')
    assert.match(cards[1], /href="#i-archive".*Weekly Docs/s)
    assert.match(cards[2], /href="#i-folder".*Local Backup/s)
  } finally {
    tasks.value = []
  }
})

test('有定时计划的任务沿用立即备份口令框', async () => {
  const PasswordDialog = (await server.ssrLoadModule('/src/components/PasswordDialog.vue')).default
  const scheduled = { ...task, target_kind: 'local_repository', schedule: { interval: 'day' } }
  const manual = await renderToString(createSSRApp(PasswordDialog, { task: scheduled, verb: '备份' }))
  assert.match(manual, /开始备份/)
  assert.doesNotMatch(manual, /凭据管理器|type="checkbox"/)
})

test('缺失仓库弹窗显示目标、重建后果和两个可选操作', async () => {
  const dialog = (await server.ssrLoadModule('/src/components/MissingRepositoryDialog.vue')).default
  const { setHomePath } = await server.ssrLoadModule('/src/display-path.ts')
  const home = 'C:\\Users\\Alice'
  setHomePath(home)
  try {
    const html = await renderToString(createSSRApp(dialog, { destination: home + '\\Backup' }))
    assert.match(html, /找不到本地备份仓库/)
    assert.match(html, /~\\Backup/)
    assert.doesNotMatch(html, /Users/)
    assert.match(html, /旧版本也会丢失/)
    assert.match(html, />取消<\/button>.*>新建仓库并备份<\/button>/s)
  } finally {
    setHomePath('')
  }
})
