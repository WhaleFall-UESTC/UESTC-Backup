import { ref } from 'vue'
import * as api from '../api'
import type { RunRecord, Task } from '../api'
import { applyHistory } from './tasks'

export const history = ref<RunRecord[]>([])
export const historyLoading = ref(false)
export const historyError = ref('')

let latestRequest = 0

// 切换账号后会重新请求历史。只采用最后一次请求的结果，旧请求即使更晚返回也不能覆盖当前列表
export async function loadHistory(): Promise<RunRecord[]> {
  const request = ++latestRequest
  historyLoading.value = true
  historyError.value = ''
  try {
    const records = await api.listHistory()
    if (request !== latestRequest) return []
    history.value = records
    applyHistory(records)
    return records
  } catch (e) {
    if (request !== latestRequest) return []
    historyError.value = e instanceof Error ? e.message : String(e)
    throw e
  } finally {
    if (request === latestRequest) historyLoading.value = false
  }
}

export function historyForTask(task: Task): RunRecord[] {
  return history.value.filter((r) => {
    if (r.kind === 'backup') {
      return r.task_id === task.id
    }
    return r.archive === task.destination
  })
}
