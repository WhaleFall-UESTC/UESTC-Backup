import { ref } from 'vue'
import * as api from '../api'
import type { RunRecord, Task } from '../api'
import { fmtTime } from '../format'
import { needsPassword } from '../task-target'

export const tasks = ref<Task[]>([])
export const taskQuery = ref('')
export const tasksError = ref('')
const lockedSchedules = ref<string[]>([])
export const savedSchedules = ref<string[]>([])
export const canSaveScheduleCredential = ref(false)
let latestRequest = 0

export function scheduleStatus(task: Task): string {
  if (!task.schedule) return ''
  const next = fmtTime(task.schedule.next_run)
  if (lockedSchedules.value.includes(task.id)) return `${next} · 待解锁`
  return savedSchedules.value.includes(task.id) ? `${next} · 已授权` : next
}

// 待解锁的列表定时和实时共用，后端按任务 ID 给
export function realtimeStatus(task: Task): string {
  return lockedSchedules.value.includes(task.id) ? '待解锁' : '监视中'
}

// 待解锁的定时和实时共用，后端按任务 ID 给
export function isLocked(task: Task): boolean {
  return lockedSchedules.value.includes(task.id)
}

export const unlockHint = '请立即手动备份并输入口令，否则自动备份不会生效'

// 任务现在有没有可用的自动备份口令：不要口令的任务没有口令，手动备份也只给开了定时或实时的任务记口令
export function hasCredential(task: Task): boolean {
  return needsPassword(task) && (!!task.schedule || !!task.realtime) && !isLocked(task)
}

// 自动备份要口令的任务，Windows 上手动备份成功后顺手把口令存进凭据管理器
export function savesCredential(task: Task): boolean {
  return canSaveScheduleCredential.value && (!!task.schedule || !!task.realtime) && needsPassword(task)
}

export async function loadTasks() {
  const request = ++latestRequest
  tasksError.value = ''
  try {
    const result = await api.listTasks()
    if (request !== latestRequest) return
    tasks.value = result.tasks
    lockedSchedules.value = result.locked_schedules
    savedSchedules.value = result.saved_schedules
    canSaveScheduleCredential.value = result.can_save_schedule_credential
  } catch (e) {
    if (request !== latestRequest) return
    tasksError.value = e instanceof Error ? e.message : String(e)
    throw e
  }
}

export function taskByName(name: string): Task | undefined {
  return tasks.value.find((t) => t.name === name)
}

// 任务上次运行的结果从 history.json 恢复；作业结束事件先更新一次，随后用持久化记录校准
export type RunState = 'ok' | 'warn' | 'fail' | 'cancel'

export interface TaskRun {
  state: RunState
  at: number
  okAt?: number
  durationNs?: number
  error?: string
  skips?: { path: string; reason: string }[]
}

export const lastRuns = ref<Record<string, TaskRun>>({})

function putRun(target: Record<string, TaskRun>, taskID: string, run: TaskRun) {
  const prev = target[taskID]
  // 成功（含带跳过的成功）才刷新“上次成功备份”，失败和取消留着上一次的
  target[taskID] = { ...run, okAt: run.state === 'ok' || run.state === 'warn' ? run.at : prev?.okAt }
}

export function recordRun(taskID: string, run: TaskRun) {
  putRun(lastRuns.value, taskID, run)
}

export function lastRunForTask(task: Task): TaskRun | undefined {
  return lastRuns.value[task.id]
}

// 记录已经按时间倒序，倒着合并后最后一次写入的就是最新结果
export function applyHistory(records: RunRecord[]) {
  const next: Record<string, TaskRun> = {}
  for (let i = records.length - 1; i >= 0; i--) {
    const r = records[i]
    if (r.kind !== 'backup' || !r.task_id) continue
    const state: RunState = r.state === 'cancelled' ? 'cancel' : r.state === 'failed' ? 'fail' : r.skipped > 0 ? 'warn' : r.code !== 0 ? 'fail' : 'ok'
    putRun(next, r.task_id, {
      state,
      at: r.time,
      durationNs: r.duration,
      error: r.error,
      skips: r.skips ?? [],
    })
  }
  lastRuns.value = next
}
