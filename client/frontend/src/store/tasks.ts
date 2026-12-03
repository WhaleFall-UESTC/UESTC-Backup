import { ref } from 'vue'
import * as api from '../api'
import type { RunRecord, Task } from '../api'

export const tasks = ref<Task[]>([])
export const taskQuery = ref('')

export async function loadTasks() {
  tasks.value = await api.listTasks()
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

function taskIDKey(id: string): string {
  return `id:${id}`
}

function taskNameKey(name: string): string {
  return `name:${name}`
}

function putRun(target: Record<string, TaskRun>, taskID: string | undefined, name: string, run: TaskRun) {
  const prev = (taskID ? target[taskIDKey(taskID)] : undefined) ?? target[taskNameKey(name)]
  // 成功（含带跳过的成功）才刷新“上次成功备份”，失败和取消留着上一次的
  const value = { ...run, okAt: run.state === 'ok' || run.state === 'warn' ? run.at : prev?.okAt }
  if (taskID) target[taskIDKey(taskID)] = value
  target[taskNameKey(name)] = value
}

export function recordRun(taskID: string | undefined, name: string, run: TaskRun) {
  putRun(lastRuns.value, taskID, name, run)
}

export function lastRunForTask(task: Task): TaskRun | undefined {
  return (task.id ? lastRuns.value[taskIDKey(task.id)] : undefined) ?? lastRuns.value[taskNameKey(task.name)]
}

// 记录已经按时间倒序，倒着合并后最后一次写入的就是最新结果
export function applyHistory(records: RunRecord[]) {
  const next: Record<string, TaskRun> = {}
  for (let i = records.length - 1; i >= 0; i--) {
    const r = records[i]
    if (r.kind !== 'backup' || (!r.task_id && !r.task)) continue
    const state: RunState = r.state === 'cancelled' ? 'cancel' : r.state === 'failed' ? 'fail' : r.skipped > 0 ? 'warn' : r.code !== 0 ? 'fail' : 'ok'
    putRun(next, r.task_id, r.task ?? '', {
      state,
      at: r.time,
      durationNs: r.duration,
      error: r.error,
      skips: r.skips ?? [],
    })
  }
  lastRuns.value = next
}
