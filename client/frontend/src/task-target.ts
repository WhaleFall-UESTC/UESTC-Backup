import { displayPath as displayLocalPath } from './display-path'

export type TargetKind = 'archive' | 'local_repository' | 'remote_repository'

export function targetKind(task: { target_kind?: string }): TargetKind {
  if (task.target_kind === 'local_repository' || task.target_kind === 'remote_repository') return task.target_kind
  return 'archive'
}

// 仓库始终加密，归档看任务标记
export function needsPassword(task: { target_kind?: string; encrypted?: boolean }): boolean {
  return targetKind(task) !== 'archive' || !!task.encrypted
}

export const targetLabels: Record<TargetKind, string> = {
  archive: '单文件归档',
  local_repository: '本地仓库',
  remote_repository: '远端仓库',
}

export function retentionPolicy(mode: string, amount: number | '') {
  if (mode === 'all') return { mode, value: 0 }
  if (mode !== 'count' && mode !== 'days') return null
  // 上限与 Go 端的 MaxInt32 一致。无效输入要阻止保存，不能把空值当作保留零版
  if (!amount || !Number.isInteger(amount) || amount < 1 || amount > 2147483647) return null
  return { mode, value: amount }
}

export function displayPath(path: string) {
  if (!path.startsWith('https://')) return displayLocalPath(path)
  // 界面只显示仓库 ID 的前八位，实际访问和权限判断仍使用完整地址
  const id = /\/repos\/([a-z0-9_-]+)$/.exec(path)?.[1]
  return id ? '远端仓库 · ' + id.slice(0, 8) : '远端仓库'
}
