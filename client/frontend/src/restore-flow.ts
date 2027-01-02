import { computed, ref, watch, watchPostEffect, type Ref } from 'vue'
import * as api from './api'
import { ApiError, ErrCode, type ArchiveInfo, type ArchiveRecord, type Snapshot } from './api'
import type { ArchiveSelection } from './components/ArchiveTree.vue'
import { displayPath } from './task-target'
import { displayPathError } from './display-path'
import { fmtSize } from './format'
import { notify } from './store/notices'
import { currentJob, lastJob } from './store/jobs'
import { loadSettings, settings } from './store/settings'

type Step = 'password' | 'version' | 'files' | 'options'
type View = 'pick' | 'remote' | 'flow' | 'progress'
type JobKind = 'restore' | 'verify'
type Repository = Awaited<ReturnType<typeof api.openLocalRepository>>
type Source =
  | { kind: 'archive'; path: string; name: string; source: string; info: ArchiveInfo }
  | { kind: 'local_repository' | 'remote_repository'; repository: Repository; source: string }

const baseName = (path: string) => path.replace(/[\\/]+$/, '').split(/[\\/]/).pop() || path
const errorMessage = (error: unknown) => displayPathError(error instanceof Error ? error.message : String(error))
const errorCode = (error: unknown) => error instanceof ApiError ? error.code : undefined
const wrongPassword = '口令不对，请重新输入'

function busyTip() {
  notify('warn', '有作业正在进行', '请等作业结束后重试')
}

export function useRestoreFlow(confirmOverwrite: (target: string) => boolean, visible: Ref<boolean>) {
  const source = ref<Source | null>(null)
  const view = ref<View>('pick')
  const step = ref<Step>('files')
  const loading = ref(false)
  const password = ref('')
  const passwordError = ref('')
  const versionID = ref('')
  const verifyStatus = ref<{ text: string; failed: boolean } | null>(null)
  const records = ref<ArchiveRecord[]>([])
  const selection = ref<ArchiveSelection>({ only: [], files: 0, bytes: 0 })
  const treeError = ref('')
  const where = ref<'original' | 'other'>('other')
  const target = ref('')
  const targetError = ref('')
  const conflict = ref(settings.value.restore_conflict)
  const remoteTarget = ref('')
  const remoteLoginPath = ref('')
  const remotePickerKey = ref(0)
  const job = ref<{ kind: JobKind; id: string; finished?: Snapshot } | null>(null)
  const logLines = ref<string[]>([])
  let successShown = false

  const archive = computed(() => source.value?.kind === 'archive' ? source.value : null)
  const repository = computed(() => source.value && source.value.kind !== 'archive' ? source.value.repository : null)
  const originalSource = computed(() => source.value?.source ?? '')
  const destination = computed(() => where.value === 'original' ? originalSource.value : target.value.trim())
  const remotePath = computed(() => source.value?.kind === 'remote_repository' ? source.value.repository.path : '')
  const versions = computed(() => [...(repository.value?.versions ?? [])].sort(
    (a, b) => Date.parse(b.created_at) - Date.parse(a.created_at) || a.id.localeCompare(b.id),
  ))
  const restoreName = computed(() => repository.value ? baseName(repository.value.path) : archive.value?.name)
  const steps = computed(() => {
    const list: { key: Step; label: string }[] = []
    if (repository.value || archive.value?.info.encrypted) list.push({ key: 'password', label: '口令' })
    if (repository.value) list.push({ key: 'version', label: '版本' })
    list.push({ key: 'files', label: '选文件' }, { key: 'options', label: '选项' })
    return list
  })
  const stepIndex = computed(() => steps.value.findIndex(({ key }) => key === step.value))
  const jobId = computed(() => job.value?.id ?? '')
  const displayJob = computed(() => {
    const id = jobId.value
    if (!id) return null
    if (job.value?.finished) return job.value.finished
    if (lastJob.value?.id === id) return lastJob.value
    return currentJob.value?.id === id ? currentJob.value : null
  })
  const verifying = computed(() => job.value?.kind === 'verify')
  const starting = computed(() => job.value !== null && !displayJob.value)
  const running = computed(() => starting.value || displayJob.value?.state === 'running')
  const canRetryPassword = computed(() => !!source.value && displayJob.value?.result?.code === ErrCode.WrongPassword)

  watchPostEffect(() => {
    if (visible.value && view.value === 'progress' && displayJob.value?.state === 'done' && !verifying.value) {
      successShown = true
    }
  })
  watch(visible, (show) => {
    if (!show && successShown) backToSources()
  }, { flush: 'sync' })

  function canOpenSource() {
    if (loading.value) return false
    if (!currentJob.value) return true
    busyTip()
    return false
  }

  function clearFiles() {
    records.value = []
    selectFiles({ only: [], files: 0, bytes: 0 })
  }

  function clearJob() {
    job.value = null
    logLines.value = []
    successShown = false
  }

  function setSource(value: Source | null) {
    source.value = value
    clearFiles()
    clearJob()
    password.value = ''
    passwordError.value = ''
    verifyStatus.value = null
    versionID.value = versions.value[0]?.id ?? ''
    target.value = ''
    targetError.value = ''
    where.value = value?.source ? 'original' : 'other'
    conflict.value = settings.value.restore_conflict
    remoteTarget.value = ''
    remoteLoginPath.value = ''
    view.value = value ? 'flow' : 'pick'
    if (repository.value) step.value = versionID.value ? 'password' : 'version'
    else step.value = archive.value?.info.encrypted ? 'password' : 'files'
  }

  function backToSources() {
    if (!loading.value) setSource(null)
  }

  function openRemote() {
    if (!canOpenSource()) return
    setSource(null)
    view.value = 'remote'
  }

  function handleRemoteLogin(code: number | undefined, path: string, message: string) {
    if (code !== ErrCode.RemoteLoginRequired || !path) return false
    setSource(null)
    remoteLoginPath.value = path
    remotePickerKey.value++
    view.value = 'remote'
    notify('warn', '需要登录远端仓库', message)
    return true
  }

  async function openArchive(path: string, original = '', name = '') {
    if (!canOpenSource()) return
    loading.value = true
    try {
      await loadSettings().catch((e) => notify('warn', '设置读不出来', errorMessage(e)))
      const info = await api.inspectArchive(path)
      setSource({ kind: 'archive', path, source: original, name: name || baseName(path), info })
      if (!info.encrypted) await loadRecords()
    } catch (e) {
      notify('fail', '归档不存在或无法读取', errorMessage(e))
    } finally {
      loading.value = false
    }
  }

  async function openRepository(path: string, remote = false, original = '') {
    if (!path || !canOpenSource()) return
    loading.value = true
    try {
      const info = remote ? await api.openRemoteRepository(path) : await api.openLocalRepository(path)
      setSource({ kind: remote ? 'remote_repository' : 'local_repository', repository: info, source: original })
    } catch (e) {
      if (!handleRemoteLogin(errorCode(e), remote ? path : '', errorMessage(e))) {
        notify('fail', '无法打开仓库', errorMessage(e))
      }
    } finally {
      loading.value = false
    }
  }

  function retryPassword() {
    clearJob()
    clearFiles()
    password.value = ''
    passwordError.value = wrongPassword
    verifyStatus.value = null
    view.value = 'flow'
    step.value = 'password'
  }

  async function deleteRemoteVersion(id: string) {
    const path = remotePath.value
    if (!path || !id || id !== versionID.value || step.value !== 'version' || !canOpenSource()) return
    loading.value = true
    try {
      await api.deleteRepositoryVersion(path, id, password.value)
      notify('ok', '已删除远端版本', id)
    } catch (e) {
      const code = errorCode(e)
      if (handleRemoteLogin(code, path, errorMessage(e))) return
      if (code === ErrCode.WrongPassword) return retryPassword()
      notify('fail', '无法删除版本', errorMessage(e))
      // 所选版本可能已在另一台设备上删除。这时也要重新拉取列表，不能继续显示失效的版本
      if (code !== ErrCode.InvalidArgument) return
    } finally {
      loading.value = false
    }

    const key = password.value
    const original = source.value?.source ?? ''
    setSource(null)
    await openRepository(path, true, original)
    // 只在原仓库仍有可选版本时沿用口令，避免把旧口令带到其他仓库
    if (remotePath.value === path && versionID.value) {
      password.value = key
      step.value = 'version'
    }
  }

  async function loadRecords() {
    const selected = source.value
    if (!selected) return
    loading.value = true
    clearFiles()
    passwordError.value = ''
    try {
      records.value = selected.kind === 'archive'
        ? await api.browseArchive(selected.path, password.value)
        : await api.browseRepository(selected.repository.path, versionID.value, password.value)
      step.value = 'files'
    } catch (e) {
      const code = errorCode(e)
      const message = errorMessage(e)
      if (handleRemoteLogin(code, remotePath.value, message)) return
      if (code === ErrCode.WrongPassword) retryPassword()
      else if (code === ErrCode.JobBusy) {
        verifyStatus.value = null
        busyTip()
      } else if (selected.kind !== 'archive') verifyStatus.value = { text: message, failed: true }
      else if (selected.info.encrypted) passwordError.value = message
      else {
        setSource(null)
        notify('fail', '无法读取归档文件列表', message)
      }
    } finally {
      loading.value = false
    }
  }

  function selectFiles(value: ArchiveSelection) {
    selection.value = value
    treeError.value = ''
  }

  async function next() {
    if (view.value !== 'flow' || loading.value || !source.value) return
    switch (step.value) {
      case 'version': {
        const repo = repository.value
        if (!repo || !versionID.value || !canOpenSource()) return
        verifyStatus.value = null
        if (remotePath.value) {
          await loadRecords()
          return
        }
        await startJob('verify', () => api.startRepositoryVerify(repo.path, versionID.value, password.value))
        return
      }
      case 'password':
        if (!password.value) passwordError.value = '请输入口令'
        else if (repository.value) step.value = 'version'
        else await loadRecords()
        return
      case 'files':
        if (!selection.value.files) treeError.value = '至少选一个文件'
        else step.value = 'options'
        return
      case 'options':
        await startRestore(source.value)
    }
  }

  function goStep(key: Step) {
    if (view.value !== 'flow' || loading.value) return
    const index = steps.value.findIndex((s) => s.key === key)
    if (index < 0 || index > stepIndex.value) return
    step.value = key
    verifyStatus.value = null
  }

  function prev() {
    if (stepIndex.value === 0) backToSources()
    else if (stepIndex.value > 0) goStep(steps.value[stepIndex.value - 1].key)
  }

  async function startRestore(selected: Source) {
    if (!canOpenSource()) return
    const dst = destination.value
    if (!dst) {
      targetError.value = where.value === 'original'
        ? (selected.kind === 'archive' ? '这份归档没有记录原位置，请另选目录' : '这个任务没有记录原位置，请另选目录')
        : '请选择目标目录'
      return
    }
    if (conflict.value === 1 && !confirmOverwrite(dst)) return
    const { only } = selection.value
    await startJob('restore', () => selected.kind === 'archive'
      ? api.startRestore(selected.path, dst, password.value, conflict.value, only)
      : api.startRepositoryRestore(selected.repository.path, versionID.value, { dst, password: password.value, conflict: conflict.value, only }))
  }

  async function startJob(kind: JobKind, launch: () => Promise<string>) {
    loading.value = true
    job.value = { kind, id: '' }
    logLines.value = []
    view.value = 'progress'
    let id: string
    try {
      id = await launch()
    } catch (e) {
      clearJob()
      view.value = 'flow'
      const code = errorCode(e)
      const message = errorMessage(e)
      if (handleRemoteLogin(code, remotePath.value, message)) return
      if (code === ErrCode.WrongPassword) retryPassword()
      else if (code === ErrCode.JobBusy) busyTip()
      else if (kind === 'verify') verifyStatus.value = { text: '校验启动失败：' + message, failed: true }
      else notify('fail', '还原启动失败', message)
      return
    } finally {
      loading.value = false
    }
    job.value.id = id
  }

  // lastJob 只留最近一次结果，收到当前作业的结束快照后立即认领
  watch(displayJob, (snapshot) => {
    if (!snapshot || !job.value || job.value.finished) return
    if (snapshot.state === 'running') {
      const line = snapshot.path ? snapshot.phase + ' ' + displayPath(snapshot.path) : snapshot.phase
      if (!line.trim() || logLines.value.at(-1) === line) return
      logLines.value.push(line)
      if (logLines.value.length > 200) logLines.value.shift()
      return
    }
    const result = snapshot.result
    if (result && handleRemoteLogin(result.code, remotePath.value, result.message)) return
    if (job.value.kind === 'restore') {
      job.value.finished = snapshot
      return
    }
    clearJob()
    view.value = 'flow'
    if (snapshot.state === 'done' && result?.code === 0) {
      verifyStatus.value = { text: '校验通过，' + result.files + ' 个文件，' + fmtSize(result.bytes), failed: false }
      void loadRecords()
    } else if (result?.code === ErrCode.WrongPassword) retryPassword()
    else if (snapshot.state === 'cancelled') verifyStatus.value = { text: '已取消校验', failed: false }
    else verifyStatus.value = { text: '校验失败：' + (result?.message || '无法校验此版本'), failed: true }
  }, { flush: 'sync' })

  async function cancel() {
    if (!jobId.value || !running.value) return
    await api.cancelJob(jobId.value).catch((e) => notify('fail', '取消失败', errorMessage(e)))
  }

  function again() {
    clearJob()
    if (source.value) {
      view.value = 'flow'
      step.value = 'options'
    } else backToSources()
  }

  function showRunning() {
    const snapshot = currentJob.value
    if (snapshot?.kind !== 'restore') return false
    job.value = { kind: 'restore', id: snapshot.id }
    view.value = 'progress'
    return true
  }

  return {
    view, step, steps, stepIndex, archive, repository, originalSource, destination, versionID, versions, verifyStatus,
    loading, password, passwordError, records, treeError, where, target, targetError, conflict,
    remoteTarget, remotePath, remoteLoginPath, remotePickerKey, restoreName, deleteRemoteVersion,
    displayJob, starting, running, verifying, jobId, logLines, canRetryPassword,
    canOpenSource, openArchive, openRepository, openRemote, backToSources, selectFiles,
    next, prev, goStep, retryPassword, again, cancel, showRunning,
  }
}
