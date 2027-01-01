<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import * as api from '../api'
import type { ArchiveInfo, Task } from '../api'
import { account } from '../store/account'
import { displayPath, targetKind, targetLabels } from '../task-target'
import { copyFullPath } from '../display-path'
import { currentPage, restoreTaskID } from '../store/nav'
import { tasks } from '../store/tasks'
import { currentJob } from '../store/jobs'
import { notify } from '../store/notices'
import { fmtDur, fmtSize, fmtTime, isIndeterminate, phaseLine, rel } from '../format'
import { useRestoreFlow } from '../restore-flow'
import ArchiveTree from '../components/ArchiveTree.vue'
import RemoteTarget from '../components/RemoteTarget.vue'
import DeleteVersionDialog from '../components/DeleteVersionDialog.vue'
import { closeModal, modalBusy, openModal } from '../store/modal'

const visible = computed(() => currentPage.value === 'restore')
const {
  view, step, steps, stepIndex, archive, repository, versionID, versions, verifyStatus,
  loading: processing, password, passwordError, records, treeError, where, target, targetError, conflict,
  remoteTarget, remotePath, remoteLoginPath, remotePickerKey, restoreName, deleteRemoteVersion,
  displayJob, starting, running, verifying, jobId, logLines, canRetryPassword,
  canOpenSource, openArchive, openRepository, openRemote, backToSources, selectFiles,
  next, prev, goStep, retryPassword, again, cancel, showRunning,
} = useRestoreFlow((dst) => window.confirm(`还原会覆盖 ${displayPath(dst)} 中的同名文件\n继续还原？`), visible)

const choosing = ref(false)
const loading = computed(() => processing.value || choosing.value)
const targetIcons = { archive: '#i-archive', local_repository: '#i-folder', remote_repository: '#i-database' }
const taskInfo = ref<Record<string, ArchiveInfo | string>>({})
const conflicts = [
  { value: 2, label: '跳过', description: '只写入目标中没有的文件' },
  { value: 1, label: '覆盖', description: '替换目标中的同名文件' },
  { value: 3, label: '改名另存', description: '另存为新文件，例如 说明.1.md' },
  { value: 0, label: '目标非空就停', description: '' },
]

const targetPath = computed(() => (where.value === 'original' ? archive.value?.source : target.value) ?? '')
const displayedTarget = computed(() => displayPath(targetPath.value))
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
const nextLabel = computed(() => {
  if (loading.value) return '正在处理…'
  return step.value === 'options' ? '开始还原' : '继续'
})

watch([remotePath, processing, () => account.value?.targets], ([path, busy, targets]) => {
  if (path && !busy && !targets?.includes(path)) backToSources()
})

function taskInfoText(name: string): string {
  const info = taskInfo.value[name]
  if (!info) return '正在读取归档信息…'
  return typeof info === 'string' ? info : fmtSize(info.size)
}

function askDeleteVersion() {
  const version = versions.value.find(v => v.id === versionID.value)
  if (!remotePath.value || !version || !canOpenSource()) return
  openModal(DeleteVersionDialog, {
    path: remotePath.value,
    version,
    async onConfirm() {
      modalBusy.value = true
      try {
        await deleteRemoteVersion(version.id)
      } finally {
        modalBusy.value = false
        closeModal()
      }
    },
  })
}

function openTask(task: Task) {
  if (choosing.value) return
  const kind = targetKind(task)
  if (kind === 'remote_repository' && account.value && !account.value.targets.includes(task.destination)) {
    notify('warn', '当前账号无权使用此仓库', '请在左下角切换账号')
    return
  }
  if (kind === 'archive') void openArchive(task.destination, task.source, task.name)
  else void openRepository(task.destination, kind === 'remote_repository')
}

async function chooseSource(kind: 'archive' | 'repository') {
  if (choosing.value || !canOpenSource()) return
  choosing.value = true
  try {
    if (kind === 'archive') {
      const path = await api.pickArchive('选择要还原的 .dbkp 文件')
      if (path) await openArchive(path)
    } else {
      const path = await api.pickFolder('选择本地仓库目录')
      if (path) await openRepository(path)
    }
  } catch (e) {
    notify('fail', '无法选择备份位置', e instanceof Error ? e.message : String(e))
  } finally {
    choosing.value = false
  }
}

async function chooseTarget() {
  if (loading.value) return
  choosing.value = true
  try {
    const path = await api.pickFolder('选择还原目标目录')
    if (!path) return
    target.value = path
    targetError.value = ''
  } catch (e) {
    notify('fail', '无法选择目标目录', e instanceof Error ? e.message : String(e))
  } finally {
    choosing.value = false
  }
}

function goHome() {
  currentPage.value = 'home'
}

function onKeydown(e: KeyboardEvent) {
  if (loading.value || e.key !== 'Enter' || e.isComposing || e.keyCode === 229) return
  const el = e.target
  if (!(el instanceof HTMLInputElement) || el.readOnly) return
  if (el.type !== 'password' && !(step.value === 'options' && el.type === 'text')) return
  e.preventDefault()
  void next()
}

watch(tasks, () => {
  for (const task of tasks.value) {
    if (targetKind(task) !== 'archive') continue
    void api.inspectArchive(task.destination).then(
      (info) => { taskInfo.value[task.name] = info },
      () => { taskInfo.value[task.name] = '归档不可用' },
    )
  }
}, { immediate: true })

watch([visible, restoreTaskID], ([show, requestedTaskID]) => {
  if (!show) return
  restoreTaskID.value = ''
  if ((view.value === 'pick' || requestedTaskID) && showRunning()) return
  const task = requestedTaskID && tasks.value.find((item) => item.id === requestedTaskID)
  if (task) openTask(task)
}, { immediate: true })
</script>

<template>
  <section v-if="view === 'pick'" class="page">
    <div class="narrow-center">
      <h2 class="pick-title">从哪里还原？</h2>
      <div v-if="currentJob" class="alert tone-info">
        <svg class="ico"><use href="#i-restore" /></svg>
        <div>{{ currentJob.kind === 'restore' ? '正在还原备份' : '请等作业结束后选择备份' }}</div>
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
            <p class="path" :title="displayPath(task.destination)" @copy="targetKind(task) !== 'remote_repository' && copyFullPath($event, task.destination)">{{ displayPath(task.destination) }}</p>
            <p class="hint">{{ targetKind(task) === 'archive' ? taskInfoText(task.name) : targetLabels[targetKind(task)] }}</p>
          </span>
          <span class="btn sm primary"><svg class="ico sm"><use href="#i-play" /></svg>{{ targetKind(task) === 'remote_repository' ? '打开' : '开始' }}</span>
        </div>
      </div>
      <div v-if="tasks.length" class="divider">或者直接选择备份位置</div>
      <div class="pick-list">
        <button type="button" class="card pick hoverable restore-source" :disabled="loading" @click="chooseSource('archive')">
          <span class="entry-icon"><svg class="ico"><use href="#i-archive" /></svg></span>
          <span class="entry-text"><strong>从 .dbkp 文件还原</strong></span>
        </button>
        <button type="button" class="card pick hoverable restore-source" :disabled="loading" @click="chooseSource('repository')">
          <span class="entry-icon"><svg class="ico"><use href="#i-folder" /></svg></span>
          <span class="entry-text"><strong>从本地仓库还原</strong></span>
        </button>
        <button type="button" class="card pick hoverable restore-source" :disabled="loading" @click="openRemote()">
          <span class="entry-icon"><svg class="ico"><use href="#i-database" /></svg></span>
          <span class="entry-text"><strong>从远端仓库还原</strong></span>
        </button>
      </div>
    </div>
  </section>

  <section v-if="view === 'remote'" class="page">
    <div class="flow-body">
      <h2 class="page-title">选择远端仓库</h2>
      <div class="card card-body">
        <RemoteTarget :key="remotePickerKey" v-model="remoteTarget" :fixed="remoteLoginPath" />
      </div>
      <div class="form-actions">
        <button type="button" class="btn secondary" :disabled="loading" @click="backToSources">返回</button>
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
          <button type="button" class="step" :disabled="loading || i > stepIndex" @click="goStep(s.key)">
            <span class="node"><svg v-if="i < stepIndex" class="ico sm"><use href="#i-check" /></svg><template v-else>{{ i + 1 }}</template></span>
            <span class="lbl">{{ s.label }}</span>
          </button>
        </li>
      </ol>
    </header>

    <form autocomplete="off" @submit.prevent @keydown="onKeydown">
      <section v-if="repository" v-show="step === 'version'" class="flow-body">
        <h2 class="page-title">选择仓库版本</h2>
        <p class="path" :title="displayPath(repository.path)" @copy="!remotePath && copyFullPath($event, repository.path)">{{ displayPath(repository.path) }}</p>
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
        <div v-if="remotePath && versions.length" class="form-actions end spaced-top">
          <button type="button" class="btn danger" :disabled="loading || !versionID || !!currentJob" @click="askDeleteVersion">
            <svg class="ico sm"><use href="#i-trash" /></svg>删除所选版本
          </button>
        </div>
        <p v-if="verifyStatus" role="status" :class="verifyStatus.failed ? 'error-text' : 'hint'">{{ verifyStatus.text }}</p>
      </section>

      <section v-show="step === 'password'" class="flow-body">
        <h2 class="page-title">口令</h2>
        <div class="form">
          <div class="form-row">
            <label for="rw-pw">口令</label>
            <div class="field">
              <input id="rw-pw" v-model="password" class="input" :class="{ invalid: !!passwordError }" type="password" autocomplete="off" :aria-invalid="!!passwordError" aria-describedby="rw-pw-error" @input="passwordError = ''; verifyStatus = null" />
              <span class="hint">口令仅用于本次还原</span>
              <span v-if="passwordError" id="rw-pw-error" class="field-error" role="alert">{{ passwordError }}</span>
            </div>
          </div>
        </div>
      </section>

      <section v-show="step === 'files'" class="flow-body wide">
        <h2 class="page-title">选文件</h2>
        <p v-if="verifyStatus" role="status" class="hint">{{ verifyStatus.text }}</p>
        <ArchiveTree :records="records" @change="selectFiles" />
        <span v-if="treeError" class="field-error spaced">{{ treeError }}</span>
      </section>

      <section v-show="step === 'options'" class="flow-body">
        <h2 class="page-title">还原选项</h2>
        <div class="card panel">
          <div class="panel-title">还原到哪里？</div>
          <div class="choice-stack">
            <label v-if="archive?.source" class="opt"><input v-model="where" type="radio" value="original" /><span class="opt-text"><strong>原位置</strong><span @copy="copyFullPath($event, archive.source)">{{ displayPath(archive.source) }}</span></span></label>
            <label class="opt"><input v-model="where" type="radio" value="other" /><span class="opt-text"><strong>另选目录</strong></span></label>
          </div>
          <div v-if="where === 'other'" class="field">
            <div class="input-group">
              <input v-model="target" class="input" :class="{ invalid: !!targetError }" type="text" aria-label="还原目标目录" :aria-invalid="!!targetError" aria-describedby="rw-target-error" placeholder="D:\restore" @input="targetError = ''" />
              <button type="button" class="btn secondary" :disabled="loading" @click="chooseTarget">浏览…</button>
            </div>
            <span v-if="targetError" id="rw-target-error" class="field-error" role="alert">{{ targetError }}</span>
          </div>
        </div>
        <div class="card panel">
          <div class="panel-title">遇到已有的文件怎么办？</div>
          <div class="choice-stack">
            <label v-for="item in conflicts" :key="item.value" class="opt"><input v-model="conflict" type="radio" :value="item.value" /><span class="opt-text"><strong>{{ item.label }}</strong><span v-if="item.description">{{ item.description }}</span></span></label>
          </div>
        </div>
      </section>
    </form>

    <div class="flow-foot" :class="{ wide: step === 'files' }">
      <button type="button" class="btn secondary" :disabled="loading" @click="prev"><svg class="ico sm"><use href="#i-arrow-left" /></svg>{{ stepIndex === 0 ? '返回' : '上一步' }}</button>
      <button type="button" class="btn primary" :disabled="loading || (step === 'version' && !versionID)" @click="next">{{ nextLabel }}<svg class="ico sm"><use href="#i-arrow-right" /></svg></button>
    </div>
  </section>

  <section v-if="view === 'progress'" class="page">
    <div class="stack">
      <div class="card panel">
        <template v-if="running">
          <div class="result-head">
            <span class="result-badge run"><span class="spinner"></span></span>
            <div><p class="result-title">正在{{ verifying ? '校验' : '还原' }}「{{ restoreName }}」</p><p v-if="!verifying" class="result-sub path" :title="displayedTarget" @copy="copyFullPath($event, targetPath)">{{ displayedTarget }}</p></div>
          </div>
          <div class="result-stats">
            <p><span class="label">当前步骤</span><span class="value">{{ starting ? (verifying ? '正在准备校验…' : '正在准备还原…') : displayJob?.phase ? phaseLine(displayJob) : '正在校验备份…' }}</span></p>
            <div class="bar" :class="{ indeterminate: progressIndeterminate }"><div class="bar-fill" :style="{ width: progressPct + '%' }"></div></div>
            <p><span class="label">已处理文件</span><span class="value">{{ displayJob ? `${displayJob.done_files} / ${displayJob.total_files}` : '—' }}</span></p>
            <p><span class="label">已处理大小</span><span class="value">{{ displayJob ? `${fmtSize(displayJob.done_bytes)} / ${fmtSize(displayJob.total_bytes)}` : '—' }}</span></p>
          </div>
          <div v-if="jobId" class="form-actions end spaced-top"><button type="button" class="btn secondary" @click="cancel"><svg class="ico sm"><use href="#i-stop" /></svg>{{ verifying ? '取消校验' : '取消还原' }}</button></div>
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
              <p><span class="label">还原到</span><span class="value path" :title="displayedTarget" @copy="copyFullPath($event, targetPath)">{{ displayedTarget }}</span></p>
            </div>
            <dl v-if="result.skipped || result.renamed || unsupported.length" class="result-list">
              <div v-if="result.skipped"><dt>跳过 {{ result.skipped }} 个</dt><dd>保留目标中的同名文件</dd></div>
              <div v-if="result.renamed"><dt>改名另存 {{ result.renamed }} 个</dt><dd>同名文件已另存</dd></div>
              <div v-for="path in unsupported" :key="path"><dt>没能还原</dt><dd>{{ displayPath(path) }}<span class="hint block">当前版本不支持还原符号链接</span></dd></div>
            </dl>
          </template>
          <p v-else-if="displayJob.state === 'failed'" class="error-text result-note">{{ result?.message || '还原失败' }}</p>
          <div class="form-actions end spaced-top">
            <button v-if="displayJob.state === 'done'" type="button" class="btn primary" @click="backToSources">返回还原页面</button>
            <template v-else>
              <button v-if="canRetryPassword" type="button" class="btn secondary" @click="retryPassword">重新输入口令</button>
              <button type="button" class="btn secondary" @click="again">返回调整</button>
              <button type="button" class="btn primary" @click="goHome">返回首页</button>
            </template>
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
