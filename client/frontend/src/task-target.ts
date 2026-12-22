export type TargetKind = 'archive' | 'local_repository' | 'remote_repository'

export function targetKind(task: { target_kind?: string }): TargetKind {
  if (task.target_kind === 'local_repository' || task.target_kind === 'remote_repository') return task.target_kind
  return 'archive'
}

export const targetLabels: Record<TargetKind, string> = {
  archive: '单文件归档',
  local_repository: '本地仓库',
  remote_repository: '远端仓库',
}
