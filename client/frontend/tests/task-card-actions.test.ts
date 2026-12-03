import assert from 'node:assert/strict'
import { after, afterEach, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createSSRApp, type Component } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { createServer, type ViteDevServer } from 'vite'
import { currentPage, openRestoreTask, restoreTaskID } from '../src/store/nav.ts'

let server: ViteDevServer
let TaskCard: Component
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

test('删除弹窗默认保留归档，并允许选择一起删除', async () => {
  const html = await renderToString(createSSRApp(DeleteTaskDialog, { task }))

  assert.match(html, /确定删除/)
  assert.match(html, /type="checkbox"/)
  assert.match(html, /同时删除归档文件/)
  assert.match(html, /E:\\Backup\\weekly\.dbkp/)
  assert.doesNotMatch(html, /checked/)
})
