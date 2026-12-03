import type { Snapshot } from './api'

// 数字和时间怎么说，照原型的口径
export function fmtSize(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1048576) return `${(n / 1024).toFixed(1)} KB`
  if (n < 1073741824) return `${(n / 1048576).toFixed(1)} MB`
  return `${(n / 1073741824).toFixed(2)} GB`
}

export function fmtDur(seconds: number): string {
  const s = Math.max(1, Math.round(seconds))
  if (s < 60) return `${s} 秒`
  return `${Math.floor(s / 60)} 分 ${s % 60} 秒`
}

export function fmtTime(at: number): string {
  const d = new Date(at)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

export function rel(at: number): string {
  const m = Math.round((Date.now() - at) / 60000)
  if (m < 1) return '刚刚'
  if (m < 60) return `${m} 分钟前`
  if (m < 24 * 60) return `${Math.round(m / 60)} 小时前`
  return `${Math.round(m / 60 / 24)} 天前`
}

export function kindLabel(kind: string): string {
  return ({ backup: '备份', verify: '校验', restore: '还原' } as Record<string, string>)[kind] ?? kind
}

// 压缩、加密两个阶段引擎只发阶段事件，没有数量
export function isIndeterminate(s: Snapshot): boolean {
  return s.phase === '压缩' || s.phase === '加密'
}

export function phaseLine(s: Snapshot): string {
  if (isIndeterminate(s)) return `${s.phase}中…`
  return `${s.phase} ${s.done_files}/${s.total_files} 个文件 · ${fmtSize(s.done_bytes)}/${fmtSize(s.total_bytes)}`
}
