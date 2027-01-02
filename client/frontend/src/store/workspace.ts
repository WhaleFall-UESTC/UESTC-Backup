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
  // 仓库地址一变就同步清空旧页面，避免切换账号后短暂显示上一个用户的任务
  watch(activeTarget, switchWorkspace, { flush: 'sync' })
  initJobs()
  EventsOn('account:expired', (owner: string) => {
    // 事件可能在切换账号后才送到，旧账号的过期通知不能清掉新登录
    if (owner !== activeTarget.value) return
    clearAccount()
    notify('warn', '登录已过期，请重新登录')
  })
  try {
    await restoreAccount()
  } finally {
    // 启动时若一直处于游客状态，地址从未改变，监听器不会触发，需要主动加载游客任务
    if (!activeTarget.value) switchWorkspace()
  }
}
