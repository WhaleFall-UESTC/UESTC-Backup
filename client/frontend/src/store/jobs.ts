import { ref } from 'vue'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import * as api from '../api'
import type { Snapshot } from '../api'
import { ErrCode } from '../api'
import { fmtSize, fmtDur } from '../format'
import { recordRun } from './tasks'
import { notify } from './notices'

// 同一时间只有一个作业，current 是它的最新快照；结束的那一帧交给记录和通知，然后清掉
export const currentJob = ref<Snapshot | null>(null)

// 作业名：备份用任务名，其余的没有名字
export function jobName(s: Snapshot): string {
  return s.task
}

function apply(s: Snapshot) {
  if (s.state === 'running') {
    currentJob.value = s
    return
  }
  currentJob.value = null
  recordFinished(s)
  announce(s)
}

// 备份的结果记到任务名下，首页的状态药丸用它；校验和还原没有对应的任务
function recordFinished(s: Snapshot) {
  if (s.kind !== 'backup' || !s.task || !s.result) return
  const r = s.result
  recordRun(s.task, {
    state: r.code === 0 ? (r.skipped > 0 ? 'warn' : 'ok') : s.state === 'cancelled' ? 'cancel' : 'fail',
    at: Date.now(),
    durationNs: r.duration,
    error: r.code === 0 ? undefined : r.message,
    skips: r.skips.map((k) => ({ path: k.path, reason: k.reason })),
  })
}

// 结束的通知。失败正文是引擎的错误原文，翻成中文是后面单独的 PR
function announce(s: Snapshot) {
  const r = s.result
  if (s.state === 'cancelled') {
    notify('cancel', `${kindName(s)}已取消`, `已取消「${s.task}」的${kindName(s)}，没有留下半截归档。`)
    return
  }
  if (!r) return
  if (r.code === 0 && r.skipped > 0) {
    notify('warn', '备份完成，有跳过', `「${s.task}」跳过了 ${r.skipped} 个文件。`, r.skips)
  } else if (r.code !== 0) {
    if (r.code === ErrCode.JobBusy) {
      notify('warn', '有作业正在进行', '等它结束再来。')
    } else {
      notify('fail', `${kindName(s)}失败`, `「${s.task}」：${r.message}`)
    }
  } else {
    notify('ok', backupDoneTitle(s), `「${s.task}」：${r.files} 个文件，${fmtSize(r.bytes)}，用时 ${fmtDur(r.duration / 1e9)}。`)
  }
}

function kindName(s: Snapshot): string {
  return { backup: '备份', verify: '校验', restore: '还原' }[s.kind] ?? s.kind
}

function backupDoneTitle(s: Snapshot): string {
  return s.kind === 'backup' ? '备份完成' : '校验通过'
}

let inited = false

// 订阅作业事件并恢复进行中的作业，App 挂载时调用一次
export function initJobs() {
  if (inited) return
  inited = true
  EventsOn('job:progress', (s: Snapshot) => apply(s))
  EventsOn('job:finished', (s: Snapshot) => apply(s))
  api.getJobs().then((snaps) => {
    // 恢复查询和事件在赛跑，已经有更新的快照就别盖掉
    if (currentJob.value) return
    currentJob.value = snaps.find((s) => s.state === 'running') ?? null
  })
}
