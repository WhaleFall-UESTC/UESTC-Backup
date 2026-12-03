import { ref } from 'vue'
import * as api from '../api'
import type { Task } from '../api'

export const tasks = ref<Task[]>([])
export const taskQuery = ref('')

export async function loadTasks() {
  tasks.value = await api.listTasks()
}

export function taskByName(name: string): Task | undefined {
  return tasks.value.find((t) => t.name === name)
}

// 任务上次运行的结果，只记这次打开程序以来的，重开程序就没了；运行记录落盘是 S10 的事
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

export function recordRun(name: string, run: TaskRun) {
  const prev = lastRuns.value[name]
  // 成功（含带跳过的成功）才刷新“上次成功备份”，失败和取消留着上一次的
  lastRuns.value[name] = { ...run, okAt: run.state === 'ok' || run.state === 'warn' ? run.at : prev?.okAt }
}
