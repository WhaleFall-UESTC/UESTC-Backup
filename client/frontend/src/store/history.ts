import { ref } from 'vue'
import * as api from '../api'
import type { RunRecord, Task } from '../api'
import { applyHistory } from './tasks'

export const history = ref<RunRecord[]>([])
export const historyLoading = ref(false)
export const historyError = ref('')

let latestRequest = 0

// 读取和首页状态校准共用一次请求，后发的响应不会盖掉先发的旧结果
export async function loadHistory(): Promise<RunRecord[]> {
  const request = ++latestRequest
  historyLoading.value = true
  historyError.value = ''
  try {
    const records = await api.listHistory()
    if (request === latestRequest) {
      history.value = records
      applyHistory(records)
    }
    return records
  } catch (e) {
    if (request === latestRequest) historyError.value = e instanceof Error ? e.message : String(e)
    throw e
  } finally {
    if (request === latestRequest) historyLoading.value = false
  }
}

export function historyForTask(task: Task): RunRecord[] {
  return history.value.filter((r) => {
    if (r.kind === 'backup') {
      return (task.id && r.task_id === task.id) || (!r.task_id && r.task === task.name)
    }
    return r.archive === task.destination
  })
}
