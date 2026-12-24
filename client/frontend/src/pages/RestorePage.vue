<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import * as api from '../api'
import type { ArchiveInfo, ArchiveRecord, Snapshot, Task } from '../api'
import { ApiError, ErrCode } from '../api'
import { targetKind, targetLabels } from '../task-target'
import { currentPage, restoreTaskID } from '../store/nav'
import { tasks } from '../store/tasks'
import { currentJob, lastJob } from '../store/jobs'
import { notify } from '../store/notices'
import { loadSettings, settings } from '../store/settings'
import { fmtDur, fmtSize, fmtTime, isIndeterminate, phaseLine, rel } from '../format'
import ArchiveTree from '../components/ArchiveTree.vue'
import RemoteTarget from '../components/RemoteTarget.vue'
import type { ArchiveSelection } from '../components/ArchiveTree.vue'

type StepKey = 'version' | 'password' | 'files' | 'options'
type View = 'pick' | 'remote' | 'flow' | 'progress'

let lastRestoreJobId = ''

interface SelectedArchive {
  path: string
  name: string
  source: string
  info: ArchiveInfo
}

const view = ref<View>('pick')
const step = ref<StepKey>('files')
const archive = ref<SelectedArchive | null>(null)
const repository = ref<Awaited<ReturnType<typeof api.openLocalRepository>> | null>(null)
const versionID = ref('')
const versions = computed(() => [...(repository.value?.versions ?? [])].sort(
  (a, b) => Date.parse(b.created_at) - Date.parse(a.created_at) || a.id.localeCompare(b.id),
))
const verifyStatus = ref<{ text: string; failed: boolean } | null>(null)
const verifying = ref(false)
const restoreName = computed(() => versionID.value && repository.value ? baseName(repository.value.path) : archive.value?.name)
const password = ref('')
const passwordError = ref('')
const loading = ref(false)
const records = ref<ArchiveRecord[]>([])
const selection = ref<ArchiveSelection>({ only: [], files: 0, bytes: 0 })
const treeError = ref('')
const remoteTarget = ref('')
const targetIcons = { archive: '#i-archive', local_repository: '#i-folder', remote_repository: '#i-database' }
const taskInfo = ref<Record<string, ArchiveInfo | string>>({})
const where = ref<'original' | 'other'>('original')
const target = ref('')
const targetError = ref('')
const conflict = ref(2)
const starting = ref(false)
const jobId = ref('')
const resultSnapshot = ref<Snapshot | null>(null)
const logLines = ref<string[]>([])

const conflicts = [
  { value: 2, label: '跳过', description: '目标里已有的文件不动，只写入没有的。' },
  { value: 1, label: '覆盖', description: '目标里的同名文件会被归档里的盖掉。' },
  { value: 3, label: '改名另存', description: '同名文件另存为新名字，比如 说明.1.md。' },
  { value: 0, label: '目标非空就停', description: '目标目录里已经有文件时不还原，直接报错。' },
]

const displayJob = computed(() => {
  if (currentJob.value?.id === jobId.value) return currentJob.value
  if (resultSnapshot.value?.id === jobId.value) return resultSnapshot.value
  return null
})
const running = computed(() => starting.value || displayJob.value?.state === 'running')
const result = computed(() => displayJob.value?.result ?? null)
const progressPct = computed(() => {
  const j = displayJob.value
  return j && j.total_files ? (j.done_files / j.total_files) * 100 : 0
})
const progressIndeterminate = computed(() => {
  const j = displayJob.value
  return starting.value || (!!j && (!j.total_files || isIndeterminate(j)))
})
const resultTitle = computed(() => {
  const state = displayJob.value?.state
  return state === 'done' ? '还原完成' : state === 'cancelled' ? '已取消' : '还原失败'
})
const resultBadge = computed(() => {
  const state = displayJob.value?.state
  return state === 'done' ? 'ok' : state === 'cancelled' ? 'cancel' : 'fail'
})
const unsupported = computed(() => result.value?.unsupported ?? [])
const busyLabel = computed(() => (loading.value ? '正在处理…' : nextLabel.value))

const steps = computed(() => {
  const list: { key: StepKey; label: string }[] = []
  if (repository.value || archive.value?.info.encrypted) list.push({ key: 'password', label: '口令' })
  if (repository.value) list.push({ key: 'version', label: '版本' })
  list.push({ key: 'files', label: '选文件' }, { key: 'options', label: '选项' })
  return list
})
const stepIndex = computed(() => steps.value.findIndex((s) => s.key === step.value))
const lastStep = computed(() => stepIndex.value === steps.value.length - 1)
const nextLabel = computed(() => (lastStep.value ? '开始还原' : '继续'))
const baseName = (path: string) => path.replace(/[\\/]+$/, '').split(/[\\/]/).pop() || path

function taskInfoText(name: string): string {
  const info = taskInfo.value[name]
  if (!info) return '正在读取归档信息…'
  return typeof info === 'string' ? info : fmtSize(info.size)
}

function busyTip() {
  notify('warn', '有作业正在进行', '等它结束再来。')
}

async function openArchive(path: string, source = '', name = '') {
  if (loading.value) return
  if (currentJob.value) {
    busyTip()
    return
  }
  loading.value = true
  try {
    try {
      await loadSettings()
    } catch (e) {
      notify('warn', '设置读不出来', e instanceof Error ? e.message : String(e))
    }
    const info = await api.inspectArchive(path)
    versionID.value = ''
    repository.value = null
    archive.value = { path, source, name: name || baseName(path), info }
    password.value = ''
    passwordError.value = ''
    records.value = []
    selection.value = { only: [], files: 0, bytes: 0 }
    treeError.value = ''
    where.value = source ? 'original' : 'other'
    target.value = ''
    targetError.value = ''
    conflict.value = settings.value.restore_conflict
    step.value = info.encrypted ? 'password' : 'files'
    view.value = 'flow'
    if (!info.encrypted) await loadRecords('')
  } catch (e) {
    notify('fail', '归档不存在或无法读取', e instanceof Error ? e.message : String(e))
  } finally {
    loading.value = false
  }
}

async function openRepository(path?: string, remote = false) {
  if (loading.value) return
  if (currentJob.value) {
    busyTip()
    return
  }
  loading.value = true
  try {
    const dir = path ?? await api.pickFolder('选择本地仓库目录')
    if (!dir) return
    repository.value = remote ? await api.openRemoteRepository(dir) : await api.openLocalRepository(dir)
    archive.value = null
    versionID.value = versions.value[0]?.id ?? ''
    selection.value = { only: [], files: 0, bytes: 0 }
    treeError.value = ''
    target.value = ''
    targetError.value = ''
    password.value = ''
    where.value = 'other'
    passwordError.value = ''
    records.value = []
    verifyStatus.value = null
    conflict.value = settings.value.restore_conflict
    step.value = versions.value.length ? 'password' : 'version'
    view.value = 'flow'
  } catch (e) {
    if (remote && e instanceof ApiError && e.code === ErrCode.RemoteLoginRequired) {
      loginAgain(path ?? '', e.message)
    } else {
      notify('fail', '无法打开仓库', e instanceof Error ? e.message : String(e))
    }
  } finally {
    loading.value = false
  }
}

function loginAgain(path: string, message: string) {
  password.value = ''
  repository.value = null
  records.value = []
  remoteTarget.value = path
  view.value = 'remote'
  notify('warn', '需要登录远端仓库', message)
}

function openRemote(destination = '') {
  if (loading.value) return
  if (currentJob.value) return busyTip()
  remoteTarget.value = destination
  view.value = 'remote'
}

function openTask(task: Task) {
  const kind = targetKind(task)
  if (kind === 'remote_repository') void openRepository(task.destination, true)
  if (kind === 'local_repository') void openRepository(task.destination)
  if (kind === 'archive') void openArchive(task.destination, task.source, task.name)
}

async function chooseFile() {
  if (loading.value) return
  if (currentJob.value) {
    busyTip()
    return
  }
  const path = await api.pickArchive('选择要还原的 .dbkp 文件')
  if (path) await openArchive(path)
}

async function loadRecords(pw: string) {
  const repo = repository.value
  const current = archive.value
  if (!repo && !current) return
  loading.value = true
  verifyStatus.value = null
  passwordError.value = ''
  try {
    records.value = repo
      ? await api.browseRepository(repo.path, versionID.value, pw)
      : await api.browseArchive(current!.path, pw)
    password.value = pw
    step.value = 'files'
  } catch (e) {
    if (e instanceof ApiError && e.code === ErrCode.JobBusy) {
      busyTip()
    } else if (repo && e instanceof ApiError && e.code === ErrCode.RemoteLoginRequired) {
      loginAgain(repo.path, e.message)
    } else if (e instanceof ApiError && e.code === ErrCode.WrongPassword) {
      passwordError.value = '口令不对，请重新输入'
      step.value = 'password'
    } else if (repo) {
      step.value = 'version'
      verifyStatus.value = { text: e instanceof Error ? e.message : String(e), failed: true }
    } else {
      const message = e instanceof Error ? e.message : String(e)
      if (current?.info.encrypted) {
        passwordError.value = message
      } else {
        view.value = 'pick'
        notify('fail', '无法读取归档文件列表', message)
      }
    }
  } finally {
    loading.value = false
  }
}

function onSelection(value: ArchiveSelection) {
  selection.value = value
  treeError.value = ''
}

async function next() {
  if ((!archive.value && !repository.value) || loading.value) return
  if (step.value === 'version') {
    await verifyVersion()
    return
  }
  if (step.value === 'password') {
    if (!password.value) {
      passwordError.value = '请输入口令'
      return
    }
    if (repository.value) step.value = 'version'
    else await loadRecords(password.value)
    return
  }
  if (step.value === 'files') {
    if (!selection.value.files) {
      treeError.value = '至少选一个文件'
      return
    }
    step.value = 'options'
    return
  }
  if (step.value === 'options') await startRestore()
}

async function chooseTarget() {
  const path = await api.pickFolder('选择还原目标目录')
  if (!path) return
  target.value = path
  targetError.value = ''
}

async function startRestore() {
  const current = archive.value
  const repo = versionID.value ? repository.value : null
  if ((!current && !repo) || loading.value) return
  if (currentJob.value) {
    busyTip()
    return
  }
  const dst = !repo && where.value === 'original' ? current?.source : target.value.trim()
  if (!dst) {
    targetError.value = where.value === 'original' ? '这份归档没有记录原位置，请另选目录' : '请选择目标目录'
    return
  }
  if (conflict.value === 1 && !window.confirm('还原会覆盖目标目录中的同名文件。继续还原？')) return
  await startJob('restore', () => repo
    ? api.startRepositoryRestore(repo.path, versionID.value, { dst, password: password.value, conflict: conflict.value, only: selection.value.only })
    : api.startRestore(current!.path, dst, password.value, conflict.value, selection.value.only))
}

async function verifyVersion() {
  const repo = repository.value
  if (!repo || !versionID.value || loading.value) return
  if (currentJob.value) {
    busyTip()
    return
  }
  verifyStatus.value = null
  await startJob('verify', () => api.startRepositoryVerify(repo.path, versionID.value, password.value))
}

async function startJob(kind: 'restore' | 'verify', launch: () => Promise<string>) {
  loading.value = true
  starting.value = true
  verifying.value = kind === 'verify'
  jobId.value = ''
  resultSnapshot.value = null
  logLines.value = []
  view.value = 'progress'
  try {
    const id = await launch()
    jobId.value = id
    if (kind === 'restore') lastRestoreJobId = id
  } catch (e) {
    starting.value = false
    view.value = 'flow'
    verifying.value = false
    if (e instanceof ApiError && e.code === ErrCode.JobBusy) busyTip()
    else if (repository.value && e instanceof ApiError && e.code === ErrCode.RemoteLoginRequired) loginAgain(repository.value.path, e.message)
    else {
      const message = e instanceof Error ? e.message : String(e)
      if (kind === 'verify') verifyStatus.value = { text: `校验启动失败：${message}`, failed: true }
      else notify('fail', '还原启动失败', message)
    }
  } finally {
    loading.value = false
  }
  syncJob()
}

function cancelRestore() {
  if (jobId.value) api.cancelJob(jobId.value).catch((e: ApiError) => notify('fail', '取消失败', e.message))
}

function again() {
  starting.value = false
  resultSnapshot.value = null
  jobId.value = ''
  logLines.value = []
  view.value = archive.value || repository.value ? 'flow' : 'pick'
  step.value = 'options'
}

function retryPassword() {
  starting.value = false
  resultSnapshot.value = null
  jobId.value = ''
  records.value = []
  selection.value = { only: [], files: 0, bytes: 0 }
  password.value = ''
  passwordError.value = ''
  view.value = archive.value || repository.value ? 'flow' : 'pick'
  step.value = 'password'
}

function goHome() {
  currentPage.value = 'home'
}

function showRunning() {
  const job = currentJob.value
  if (!job || job.kind !== 'restore') return
  starting.value = false
  jobId.value = job.id
  lastRestoreJobId = job.id
  resultSnapshot.value = null
  view.value = 'progress'
}

function syncJob() {
  if (!jobId.value) return
  const snapshot = currentJob.value?.id === jobId.value ? currentJob.value : lastJob.value?.id === jobId.value ? lastJob.value : null
  if (!snapshot || snapshot.state === 'running') return
  if (snapshot.result?.code === ErrCode.RemoteLoginRequired && repository.value) {
    verifying.value = false
    starting.value = false
    jobId.value = ''
    loginAgain(repository.value.path, snapshot.result.message)
    return
  }
  if (snapshot.kind === 'verify') {
    const result = snapshot.result
    const text = snapshot.state === 'done' && result
      ? `校验通过，${result.files} 个文件，${fmtSize(result.bytes)}`
      : snapshot.state === 'cancelled' ? '已取消校验' : `校验失败：${result?.message || '无法校验此版本'}`
    verifyStatus.value = { text, failed: snapshot.state === 'failed' }
    verifying.value = false
    starting.value = false
    jobId.value = ''
    step.value = 'version'
    view.value = 'flow'
    if (snapshot.state === 'done' && result?.code === 0) void loadRecords(password.value)
    else if (result?.code === ErrCode.WrongPassword) {
      passwordError.value = '口令不对，请重新输入'
      step.value = 'password'
    }
    return
  }
  resultSnapshot.value = snapshot
}

function appendLog() {
  const snapshot = displayJob.value
  if (!snapshot || snapshot.state !== 'running') return
  const line = snapshot.path ? `${snapshot.phase} ${snapshot.path}` : snapshot.phase
  if (!line.trim() || logLines.value[logLines.value.length - 1] === line) return
  logLines.value.push(line)
  if (logLines.value.length > 200) logLines.value.shift()
}

function prev() {
  if (loading.value) return
  if (stepIndex.value === 0) {
    view.value = 'pick'
    return
  }
  const i = stepIndex.value
  if (i > 0) goStep(steps.value[i - 1].key)
}

function goStep(key: StepKey) {
  if (loading.value) return
  const i = steps.value.findIndex((s) => s.key === key)
  if (i >= 0 && i <= stepIndex.value) {
    step.value = key
    verifyStatus.value = null
  }
}

function onKeydown(e: KeyboardEvent) {
  if (e.key !== 'Enter' || e.isComposing || e.keyCode === 229) return
  const el = e.target
  if (!(el instanceof HTMLInputElement) || el.readOnly) return
  if (el.type !== 'password' && !(step.value === 'options' && el.type === 'text')) return
  e.preventDefault()
  void next()
}

function loadTaskInfo() {
  for (const task of tasks.value) {
    if (targetKind(task) !== 'archive') continue
    void api.inspectArchive(task.destination).then(
      (info) => { taskInfo.value[task.name] = info },
      () => { taskInfo.value[task.name] = '归档不可用' },
    )
  }
}

watch(tasks, loadTaskInfo, { immediate: true })
watch([currentJob, lastJob], syncJob, { deep: true })
watch(displayJob, (snapshot) => {
  if (snapshot) starting.value = false
  appendLog()
}, { deep: true })

onMounted(() => {
  const requestedTaskID = restoreTaskID.value
  restoreTaskID.value = ''
  const job = currentJob.value
  if (job?.kind === 'restore') {
    showRunning()
    return
  }
  if (requestedTaskID) {
    const task = tasks.value.find((item) => item.id === requestedTaskID)
    if (task) {
      void openTask(task)
      return
    }
  }
  const finished = lastJob.value
  if (finished?.kind === 'restore' && finished.id === lastRestoreJobId) {
    jobId.value = finished.id
    resultSnapshot.value = finished
    view.value = 'progress'
  }
})
</script>

<template>
  <section v-if="view === 'pick'" class="page">
    <div class="narrow-center">
      <h2 class="pick-title">从哪里还原？</h2>
      <div v-if="currentJob" class="alert tone-info">
        <svg class="ico"><use href="#i-restore" /></svg>
        <div>{{ currentJob.kind === 'restore' ? '有一份归档正在还原。' : '有作业正在运行，等它结束再选择归档。' }}</div>
        <button v-if="currentJob.kind === 'restore'" type="button" class="btn sm ghost" @click="showRunning">查看进度</button>
      </div>
      <div v-if="tasks.length" class="pick-list">
        <div
          v-for="task in tasks"
          :key="task.name"
          role="link"
          tabindex="0"
          class="card pick hoverable archive-card"
          :aria-disabled="loading"
          @click="openTask(task)"
          @keydown.enter="openTask(task)"
          @keydown.space.prevent="openTask(task)"
        >
          <span class="entry-icon sky"><svg class="ico"><use :href="targetIcons[targetKind(task)]" /></svg></span>
          <span class="entry-text">
            <h3>{{ task.name }}<span v-if="task.encrypted" class="tag">已加密</span></h3>
            <p class="path" :title="task.destination">{{ task.destination }}</p>
            <p class="hint">{{ targetKind(task) === 'archive' ? taskInfoText(task.name) : targetLabels[targetKind(task)] }}</p>
          </span>
          <span class="btn sm primary"><svg class="ico sm"><use href="#i-play" /></svg>{{ targetKind(task) === 'remote_repository' ? '打开' : '开始' }}</span>
        </div>
      </div>
      <div v-if="tasks.length" class="divider">或者直接选择备份位置</div>
      <div class="pick-list">
        <button type="button" class="card pick hoverable restore-source" :disabled="loading" @click="chooseFile">
          <span class="entry-icon"><svg class="ico"><use href="#i-archive" /></svg></span>
          <span class="entry-text"><strong>从 .dbkp 文件还原</strong><span class="hint block">选择归档文件</span></span>
        </button>
        <button type="button" class="card pick hoverable restore-source" :disabled="loading" @click="openRepository()">
          <span class="entry-icon"><svg class="ico"><use href="#i-folder" /></svg></span>
          <span class="entry-text"><strong>从本地仓库还原</strong><span class="hint block">选择仓库目录</span></span>
        </button>
        <button type="button" class="card pick hoverable restore-source" :disabled="loading" @click="openRemote()">
          <span class="entry-icon"><svg class="ico"><use href="#i-database" /></svg></span>
          <span class="entry-text"><strong>从远端仓库还原</strong><span class="hint block">登录并选择仓库</span></span>
        </button>
      </div>
    </div>
  </section>

  <section v-if="view === 'remote'" class="page">
    <div class="flow-body">
      <h2 class="page-title">选择远端仓库</h2>
      <div class="card card-body">
        <RemoteTarget v-model="remoteTarget" />
      </div>
      <p v-if="remoteTarget" class="path" :title="remoteTarget">{{ remoteTarget }}</p>
      <div class="form-actions">
        <button type="button" class="btn secondary" :disabled="loading" @click="view = 'pick'">返回</button>
        <button type="button" class="btn primary" :disabled="!remoteTarget || loading" @click="openRepository(remoteTarget, true)">
          {{ loading ? '正在读取…' : '打开仓库' }}
        </button>
      </div>
    </div>
  </section>

  <section v-if="archive || repository" v-show="view === 'flow'" class="page">
    <header class="flow-header">
      <ol class="stepper">
        <li v-for="(s, i) in steps" :key="s.key" :class="{ done: i < stepIndex, current: i === stepIndex }">
          <button type="button" class="step" :disabled="i > stepIndex" @click="goStep(s.key)">
            <span class="node"><svg v-if="i < stepIndex" class="ico sm"><use href="#i-check" /></svg><template v-else>{{ i + 1 }}</template></span>
            <span class="lbl">{{ s.label }}</span>
          </button>
        </li>
      </ol>
    </header>

    <form autocomplete="off" @submit.prevent @keydown="onKeydown">
      <section v-if="repository" v-show="step === 'version'" class="flow-body">
        <h2 class="page-title">选择仓库版本</h2>
        <p class="path" :title="repository.path">{{ repository.path }}</p>
        <p v-if="!versions.length" class="hint">暂无备份版本</p>
        <div v-else class="choice-stack version-list" role="group" aria-label="备份版本">
          <label v-for="(version, index) in versions" :key="version.id" class="opt">
            <input v-model="versionID" type="radio" name="repository-version" :value="version.id"
              @change="verifyStatus = null" />
            <span class="opt-text">
              <strong :title="version.id">版本 {{ versions.length - index }} · {{ version.id.slice(0, 12) }}</strong>
              <span><time :datetime="version.created_at">{{ fmtTime(Date.parse(version.created_at)) }}</time> · {{ rel(Date.parse(version.created_at)) }}</span>
            </span>
          </label>
        </div>
        <p v-if="verifyStatus" role="status" :class="verifyStatus.failed ? 'error-text' : 'hint'">{{ verifyStatus.text }}</p>
      </section>

<section v-show="step === 'password'" class="flow-body">
        <h2 class="page-title">口令</h2>
        <div class="alert tone-info"><svg class="ico"><use href="#i-lock" /></svg><div>{{ repository ? '输入仓库口令，然后选择要还原的版本。' : '这份归档是加密的，要口令才能读取。' }}</div></div>
        <div class="form">
          <div class="form-row">
            <label for="rw-pw">口令</label>
            <div class="field">
              <input id="rw-pw" v-model="password" class="input" :class="{ invalid: !!passwordError }" type="password" autocomplete="off" :aria-invalid="!!passwordError" aria-describedby="rw-pw-error" @input="passwordError = ''; verifyStatus = null" />
              <span class="hint">口令只在这次还原里用，不保存。</span>
              <span v-if="passwordError" id="rw-pw-error" class="field-error" role="alert">{{ passwordError }}</span>
            </div>
          </div>
        </div>
      </section>

      <section v-show="step === 'files'" class="flow-body wide">
        <h2 class="page-title">选文件</h2>
        <ArchiveTree :records="records" @change="onSelection" />
        <span v-if="treeError" class="field-error spaced">{{ treeError }}</span>
      </section>

      <section v-show="step === 'options'" class="flow-body">
        <h2 class="page-title">还原选项</h2>
        <div class="card panel">
          <div class="panel-title">还原到哪里？</div>
          <div class="choice-stack">
            <label v-if="archive?.source" class="opt"><input v-model="where" type="radio" value="original" /><span class="opt-text"><strong>原位置</strong><span>{{ archive.source }}</span></span></label>
            <label class="opt"><input v-model="where" type="radio" value="other" /><span class="opt-text"><strong>另选目录</strong><span>还原到别的文件夹，原目录不动。</span></span></label>
          </div>
          <div v-if="where === 'other'" class="field">
            <div class="input-group">
              <input v-model="target" class="input" :class="{ invalid: !!targetError }" type="text" aria-label="还原目标目录" :aria-invalid="!!targetError" aria-describedby="rw-target-error" placeholder="D:\restore" @input="targetError = ''" />
              <button type="button" class="btn secondary" @click="chooseTarget">浏览…</button>
            </div>
            <span v-if="targetError" id="rw-target-error" class="field-error" role="alert">{{ targetError }}</span>
          </div>
        </div>
        <div class="card panel">
          <div class="panel-title">遇到已有的文件怎么办？</div>
          <div class="choice-stack">
            <label v-for="item in conflicts" :key="item.value" class="opt"><input v-model="conflict" type="radio" :value="item.value" /><span class="opt-text"><strong>{{ item.label }}</strong><span>{{ item.description }}</span></span></label>
          </div>
        </div>
      </section>
    </form>

    <div class="flow-foot" :class="{ wide: step === 'files' }">
      <button type="button" class="btn secondary" @click="prev"><svg class="ico sm"><use href="#i-arrow-left" /></svg>{{ stepIndex === 0 ? '返回' : '上一步' }}</button>
      <button type="button" class="btn primary" :disabled="loading || (step === 'version' && !versionID)" @click="next">{{ busyLabel }}<svg class="ico sm"><use href="#i-arrow-right" /></svg></button>
    </div>
  </section>

  <section v-if="view === 'progress'" class="page">
    <div class="stack">
      <div class="card panel">
        <template v-if="running">
          <div class="result-head">
            <span class="result-badge run"><span class="spinner"></span></span>
            <div><p class="result-title">正在{{ verifying ? '校验' : '还原' }}「{{ restoreName }}」</p><p v-if="!verifying" class="result-sub path" :title="where === 'original' ? archive?.source : target">{{ where === 'original' ? archive?.source : target }}</p></div>
          </div>
          <div class="result-stats">
            <p><span class="label">当前步骤</span><span class="value">{{ starting ? (verifying ? '正在准备校验…' : '正在准备还原…') : displayJob?.phase ? phaseLine(displayJob) : '正在校验备份…' }}</span></p>
            <div class="bar" :class="{ indeterminate: progressIndeterminate }"><div class="bar-fill" :style="{ width: progressPct + '%' }"></div></div>
            <p><span class="label">已处理文件</span><span class="value">{{ displayJob ? `${displayJob.done_files} / ${displayJob.total_files}` : '—' }}</span></p>
            <p><span class="label">已处理大小</span><span class="value">{{ displayJob ? `${fmtSize(displayJob.done_bytes)} / ${fmtSize(displayJob.total_bytes)}` : '—' }}</span></p>
          </div>
          <div v-if="jobId" class="form-actions end spaced-top"><button type="button" class="btn secondary" @click="cancelRestore"><svg class="ico sm"><use href="#i-stop" /></svg>{{ verifying ? '取消校验' : '取消还原' }}</button></div>
        </template>
        <template v-else-if="displayJob">
          <div class="result-head">
            <span class="result-badge" :class="resultBadge"><svg class="ico"><use :href="`#i-${resultBadge === 'ok' ? 'check-circle' : resultBadge === 'cancel' ? 'minus-circle' : 'x-circle'}`" /></svg></span>
            <div><p class="result-title">{{ resultTitle }}</p><p class="result-sub">「{{ restoreName }}」</p></div>
          </div>
          <template v-if="displayJob.state === 'done' && result">
            <div class="result-stats">
              <p><span class="label">还原了</span><span class="value">{{ result.files }} 个文件，{{ fmtSize(result.bytes) }}</span></p>
              <p><span class="label">用时</span><span class="value">{{ fmtDur(result.duration / 1e9) }}</span></p>
              <p><span class="label">还原到</span><span class="value path" :title="where === 'original' ? archive?.source : target">{{ where === 'original' ? archive?.source : target }}</span></p>
            </div>
            <dl v-if="result.skipped || result.renamed || unsupported.length" class="result-list">
              <div v-if="result.skipped"><dt>跳过 {{ result.skipped }} 个</dt><dd>目标里已有的文件没有改动。</dd></div>
              <div v-if="result.renamed"><dt>改名另存 {{ result.renamed }} 个</dt><dd>同名文件另存为新名字。</dd></div>
              <div v-for="path in unsupported" :key="path"><dt>没能还原</dt><dd>{{ path }}<span class="hint block">符号链接，这个版本还原不了</span></dd></div>
            </dl>
          </template>
          <p v-else-if="displayJob.state === 'failed'" class="error-text result-note">{{ result?.message || '还原失败' }}</p>
          <p v-else class="hint result-note">已取消「{{ restoreName }}」的还原。</p>
          <div class="form-actions end spaced-top">
            <button v-if="result?.code === ErrCode.WrongPassword" type="button" class="btn secondary" @click="retryPassword">重新输入口令</button>
            <button type="button" class="btn secondary" @click="again">{{ displayJob.state === 'done' ? '再还原一次' : '返回调整' }}</button>
            <button type="button" class="btn primary" @click="goHome">返回首页</button>
          </div>
        </template>
        <p v-else class="muted">正在准备还原…</p>
      </div>
      <div class="card panel">
        <div class="panel-title">日志</div>
        <div class="live-log">{{ logLines.join('\n') || (starting ? (verifying ? '正在启动校验…' : '正在启动还原…') : '等待作业…') }}</div>
      </div>
    </div>
  </section>
</template>
