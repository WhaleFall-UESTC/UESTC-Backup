import { ref } from 'vue'
import * as api from '../api'
import type { RunRecord, Task } from '../api'

export const tasks = ref<Task[]>([])
export const taskQuery = ref('')
export const tasksError = ref('')

export async function loadTasks() {
  tasksError.value = ''
  try {
    tasks.value = await api.listTasks()
  } catch (e) {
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
