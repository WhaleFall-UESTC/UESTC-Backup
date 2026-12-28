import { watch } from 'vue'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import { restoreAccount } from '../api'
import { activeTarget, clearAccount } from './account'
import { history, loadHistory } from './history'
import { initJobs, loadJobs } from './jobs'
import { closeModal, modalBusy } from './modal'
import { currentPage, editingName, editorSeq, historyTaskID, restoreTaskID } from './nav'
import { dismissAll, notify } from './notices'
import { lastRuns, loadTasks, taskQuery, tasks } from './tasks'

// 先清掉上一账号的页面和缓存，再并行读取当前空间。读取失败也不能保留旧列表。
function switchWorkspace() {
  tasks.value = []
  taskQuery.value = ''
  lastRuns.value = {}
  history.value = []
  editingName.value = historyTaskID.value = restoreTaskID.value = ''
  currentPage.value = 'home'
  editorSeq.value++
  modalBusy.value = false
  closeModal()
  dismissAll()
  loadJobs()
  loadTasks().catch((e) => notify('fail', '任务文件读不出来', e instanceof Error ? e.message : String(e)))
  loadHistory().catch((e) => notify('fail', '运行记录读不出来', e instanceof Error ? e.message : String(e)))
}

export async function initWorkspace() {
  watch(activeTarget, switchWorkspace, { flush: 'sync' })
  initJobs()
  EventsOn('account:expired', (owner: string) => {
    if (owner !== activeTarget.value) return
    clearAccount()
    notify('warn', '登录已过期，请重新登录')
  })
  try {
    await restoreAccount()
  } finally {
    if (!activeTarget.value) switchWorkspace()
  }
}
