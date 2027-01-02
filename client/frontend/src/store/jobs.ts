import { ref } from 'vue'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import { activeTarget } from './account'
import * as api from '../api'
import type { Snapshot } from '../api'
import { fmtSize, fmtDur, kindLabel } from '../format'
import { displayPathError } from '../display-path'
import { loadTasks, recordRun, tasks } from './tasks'
import { loadHistory } from './history'
import { notify } from './notices'

// 同一时间只有一个作业，current 是它的最新快照；结束的那一帧交给记录和通知，然后清掉
export const currentJob = ref<Snapshot | null>(null)
export const lastJob = ref<Snapshot | null>(null)

export const verifyJobs = new Map<string, api.Task>()

function apply(s: Snapshot, owner = '') {
  // 作业在后台继续运行。丢弃其他账号的进度和结束事件，避免将结果写到同名任务上
  if (owner !== activeTarget.value) return
  if (s.state === 'running') {
    currentJob.value = s
    return
  }
  if (currentJob.value?.id === s.id) currentJob.value = null
  lastJob.value = s
  // 手动备份成功会把任务从待解锁变成已授权或监视中，卡片上的状态要跟着刷新
  if (s.kind === 'backup' && tasks.value.some((t) => t.id === s.task_id && (t.schedule || t.realtime))) {
    loadTasks().catch((e) => notify('warn', '计划状态读不出来', e instanceof Error ? e.message : String(e)))
  }
  recordFinished(s)
  announce(s)
  if (s.result?.credential_warning) notify('warn', '定时备份口令未保存', s.result.credential_warning)
  loadHistory().catch((e) => notify('warn', '运行记录读不出来', e instanceof Error ? e.message : String(e)))
}

// 备份的结果记到任务名下，首页的状态药丸用它；校验和还原没有对应的任务。
// Go 的 nil 切片过 JSON 是 null，skips 要兜一层；取消的作业没有 Result，单独记状态
function recordFinished(s: Snapshot) {
  if (s.kind !== 'backup' || !s.task) return
  if (s.state === 'cancelled') {
    recordRun(s.task_id, { state: 'cancel', at: Date.now() })
    return
  }
  const r = s.result
  if (!r) return
  const skips = (r.skips ?? []).map((k) => ({ path: k.path, reason: k.reason }))
  recordRun(s.task_id, {
    state: s.state === 'failed' ? 'fail' : skips.length > 0 ? 'warn' : r.code !== 0 ? 'fail' : 'ok',
    at: Date.now(),
    durationNs: r.duration,
    error: r.code === 0 ? undefined : r.message,
    skips,
  })
}

// 结束的通知。失败正文是引擎的错误原文，翻成中文是后面单独的 PR
function announce(s: Snapshot) {
  const kind = kindLabel(s.kind)
  const subject = s.task ? `「${s.task}」` : '归档'
  const r = s.result
  if (s.state === 'cancelled') {
    const detail = s.task ? `已取消${subject}的${kind}` : `已取消${kind}作业`
    notify('cancel', `${kind}已取消`, detail)
    return
  }
  if (!r) return
  const excluded = r.excluded?.length ? `排除 ${r.excluded.length} 项` : ''
  if (r.skipped > 0 && s.state === 'done') {
    const detail = s.kind === 'backup' ? `${r.skipped} 项读取失败` : `跳过 ${r.skipped} 个文件`
    notify('warn', `${kind}完成，有跳过`, [`${subject}：${detail}`, excluded].filter(Boolean).join('，'), r.skips, r.excluded)
  } else if (r.code !== 0) {
    notify('fail', `${kind}失败`, [`${subject}：${displayPathError(r.message ?? '')}`, excluded].filter(Boolean).join('，'), r.skips, r.excluded)
  } else if (r.retention_warning) {
    notify('warn', '备份完成，清理未完成', [`${subject}已删除 ${r.expired_versions ?? 0} 版`, r.retention_warning, excluded].filter(Boolean).join('，'), undefined, r.excluded)
  } else if (r.message) {
    notify('warn', `${kind}完成，但记录未保存`, [r.message, excluded].filter(Boolean).join('，'), undefined, r.excluded)
  } else {
    const title = s.kind === 'backup' ? '备份完成' : s.kind === 'verify' ? '校验通过' : '还原完成'
    const upload = r.uploaded_manifests ? `上传 ${r.uploaded_blocks ?? 0} 个数据块、${r.uploaded_manifests} 份版本清单` : ''
    const expired = r.expired_versions ? `已删除 ${r.expired_versions} 个到期版本` : ''
    const detail = `${subject}：${r.files} 个文件，${fmtSize(r.bytes)}，用时 ${fmtDur(r.duration / 1e9)}`
    notify('ok', title, [detail, upload, expired, excluded].filter(Boolean).join('，'), undefined, r.excluded)
  }
}

let inited = false

// 订阅作业事件并恢复进行中的作业，App 挂载时调用一次
export function initJobs() {
  if (inited) return
  inited = true
  EventsOn('schedule:error', (message: string, owner: string) => {
    if (owner === activeTarget.value) notify('fail', '自动备份无法运行', displayPathError(message))
  })
  EventsOn('job:progress', apply)
  EventsOn('job:finished', apply)
}

let latestRequest = 0

export function loadJobs() {
  const request = ++latestRequest
  currentJob.value = null
  lastJob.value = null
  verifyJobs.clear()
  api.getJobs().then((snaps) => {
    // 恢复查询和事件在赛跑，已经有更新的快照就别盖掉
    if (request !== latestRequest || currentJob.value || lastJob.value) return
    const running = snaps.find((s) => s.state === 'running')
    if (running) currentJob.value = running
    else if (!lastJob.value && snaps.length) lastJob.value = snaps[snaps.length - 1]
  }).catch((e) => {
    if (request === latestRequest) notify('warn', '作业状态读不出来', e instanceof Error ? e.message : String(e))
  })
}
