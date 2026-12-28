<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { activeTarget } from '../store/account'
import { currentPage, editingName } from '../store/nav'
import { canSaveScheduleCredential, loadTasks, savedSchedules, scheduleStatus, taskByName, tasks } from '../store/tasks'
import { currentJob } from '../store/jobs'
import { closeModal, openModal } from '../store/modal'
import { notify } from '../store/notices'
import { loadSettings, settings } from '../store/settings'
import * as api from '../api'
import type { Task } from '../api'
import { displayPath, retentionPolicy, targetKind, targetLabels, type TargetKind } from '../task-target'
import { tasks as taskModels } from '../../wailsjs/go/models'
import PasswordDialog from '../components/PasswordDialog.vue'
import RemoteTarget from '../components/RemoteTarget.vue'
import RetentionOptions from '../components/RetentionOptions.vue'

const tabs = [
  { key: 'basic', label: '基本' },
  { key: 'source', label: '源' },
  { key: 'target', label: '目标' },
  { key: 'schedule', label: '计划' },
  { key: 'options', label: '选项' },
] as const

type TabKey = (typeof tabs)[number]['key']

const index = ref(0)
const tab = computed(() => tabs[index.value])
const last = computed(() => index.value === tabs.length - 1)

const name = ref('')
const algo = ref<'none' | 'lz77' | 'huffman'>('lz77')
const encrypted = ref(false)
const source = ref('')
const includeDirs = ref('')
const excludeDirs = ref('')
const includeFiles = ref('')
const excludeFiles = ref('')
const includePaths = ref('')
const excludePaths = ref('')
const minBytes = ref('')
const maxBytes = ref('')
const modifiedFrom = ref('')
const modifiedTo = ref('')
const sizeValue = (text: string) => text.trim() === '' ? undefined : Number(text)
const sizeError = computed(() => {
  for (const text of [minBytes.value, maxBytes.value]) {
    if (text.trim() && (!/^\d+$/.test(text.trim()) || !Number.isSafeInteger(Number(text)))) {
      return '文件大小须为非负整数字节数'
    }
  }
  const min = sizeValue(minBytes.value)
  const max = sizeValue(maxBytes.value)
  return min !== undefined && max !== undefined && min > max ? '大小下限不能大于上限' : ''
})
const rules = (text: string) => text.split('\n').map((s) => s.trim()).filter(Boolean)
const filter = computed(() => ({
  include_dirs: rules(includeDirs.value),
  exclude_dirs: rules(excludeDirs.value),
  include_files: rules(includeFiles.value),
  exclude_files: rules(excludeFiles.value),
  include_paths: rules(includePaths.value),
  exclude_paths: rules(excludePaths.value),
  min_bytes: sizeValue(minBytes.value),
  max_bytes: sizeValue(maxBytes.value),
  modified_from: modifiedFrom.value.trim(),
  modified_to: modifiedTo.value.trim(),
}))
const supportsFilter = computed(() => kind.value !== 'remote_repository')
const hasFilter = computed(() => Object.values(filter.value).some((value) => Array.isArray(value) ? value.length > 0 : value !== undefined && value !== ''))
const preview = ref<Awaited<ReturnType<typeof api.previewBackup>> | null>(null)
const previewError = ref('')
const previewing = ref(false)
let previewRequest = 0
const destDir = ref('')
const destFile = ref('')
const kind = ref<TargetKind>('archive')
watch([source, filter, kind], () => {
  previewRequest++
  preview.value = null
  previewError.value = ''
  previewing.value = false
}, { flush: 'sync' })

async function refreshPreview() {
  if (sizeError.value) return
  const request = ++previewRequest
  preview.value = null
  previewError.value = ''
  previewing.value = true
  try {
    const result = await api.previewBackup(source.value.trim(), filter.value)
    if (request === previewRequest) preview.value = result
  } catch (e) {
    if (request === previewRequest) previewError.value = e instanceof Error ? e.message : String(e)
  } finally {
    if (request === previewRequest) previewing.value = false
  }
}
const interval = ref('')
const localDir = ref('')
const remoteTarget = ref('')
const mode = ref('all')
const amount = ref<number | ''>('')
const retention = computed(() => kind.value === 'archive' ? { mode: '', value: 0 } : retentionPolicy(mode.value, amount.value))
const targetDir = computed({
  get: () => kind.value === 'local_repository' ? localDir.value : destDir.value,
  set: (value: string) => {
    if (kind.value === 'local_repository') localDir.value = value
    else destDir.value = value
  },
})

// 编辑已有任务时是原任务，新建时是 null
const editing = ref<Task | null>(null)
const changingAuthorization = ref(false)
const authorizeOnSave = ref(false)
const savedSchedule = computed(() => {
  const task = tasks.value.find((task) => task.id === editing.value?.id)
  if (task?.schedule && task.target_kind === kind.value && task.destination === dest.value) {
    return task
  }
  return null
})
const scheduleAuthorized = computed(() => savedSchedules.value.includes(savedSchedule.value?.id ?? ''))
const canRequestAuthorization = computed(() => canSaveScheduleCredential.value &&
  kind.value !== 'archive' && !!interval.value && !scheduleAuthorized.value)

function authorizeSchedule(task: Task) {
  const owner = activeTarget.value
  openModal(PasswordDialog, {
    task,
    verb: '备份',
    authorizeSchedule: true,
    onOk: async (password: string) => {
      closeModal()
      if (owner !== activeTarget.value) return
      changingAuthorization.value = true
      try {
        await api.startBackup(task, password, true)
      } catch (e) {
        if (owner === activeTarget.value) notify('fail', '无法开始授权备份', e instanceof Error ? e.message : String(e))
      } finally {
        changingAuthorization.value = false
      }
    },
  })
}

async function revokeSchedule(task: Task) {
  const owner = activeTarget.value
  changingAuthorization.value = true
  try {
    await api.revokeScheduleCredential(task.id)
    if (owner === activeTarget.value) await loadTasks()
  } catch (e) {
    if (owner === activeTarget.value) notify('fail', '无法更新定时备份授权', e instanceof Error ? e.message : String(e))
  } finally {
    changingAuthorization.value = false
  }
}

const archive = ref('')
const pathError = ref('')
const checkingPath = ref(false)
const dest = computed(() => {
  if (kind.value === 'remote_repository') return remoteTarget.value
  if (kind.value === 'local_repository') return localDir.value.trim()
  return archive.value
})

// 输入改变后，旧请求即使较晚返回也不能更新预览或解锁保存
watch([kind, source, destDir, destFile], async ([type, src, dir, file], _, onCleanup) => {
  archive.value = ''
  pathError.value = ''
  if (type !== 'archive' || !dir.trim()) {
    checkingPath.value = false
    return
  }

  let stale = false
  onCleanup(() => { stale = true })
  checkingPath.value = true
  try {
    const name = file.trim()
    const filename = name && name !== '.' && name !== '..' && !/\.dbkp$/i.test(name) ? name + '.dbkp' : name
    const path = await api.archivePath(src.trim(), dir, filename)
    if (!stale) archive.value = path
  } catch (e) {
    if (!stale) pathError.value = e instanceof Error ? e.message : String(e)
  } finally {
    if (!stale) checkingPath.value = false
  }
})

// Windows 路径不分大小写，斜杠统一、尾部分隔符去掉再比前缀
const localInside = (dst: string, src: string) => {
  const normalize = (p: string) => p.replace(/\//g, '\\').replace(/\\+$/, '').toLowerCase()
  const target = normalize(dst)
  const root = normalize(src)
  return target.startsWith(`${root}\\`) || target === root
}

async function browse(key: 'source' | 'dir') {
  const title = key === 'source' ? '选择源目录' : kind.value === 'local_repository' ? '选择本地仓库目录' : '选择归档的保存位置'
  const dir = await api.pickFolder(title)
  if (!dir) return
  if (key === 'source') source.value = dir
  else targetDir.value = dir
  checkPath(key)
}

// 字段后面跟的错误，改输入就收掉
const errors = ref<Record<string, string>>({})
const saveError = ref('')

function clearError(key: string) {
  delete errors.value[key]
}

function clearErrors() {
  errors.value = {}
  saveError.value = ''
}

function setError(key: string, msg: string): false {
  errors.value[key] = msg
  return false
}

// 本地仓库在切换页签时做交叉校验，单文件归档在预览时校验
function validate(key: TabKey, cross = true): boolean {
  if (key === 'options') return retention.value !== null
  const src = source.value.trim()
  const dst = dest.value
  const inSource = kind.value === 'local_repository' && src && dst && localInside(dst, src)
  if (key === 'basic') {
    if (!name.value.trim()) return setError('name', '请填写任务名称')
    if (tasks.value.some((t) => t.name !== editing.value?.name && t.name === name.value.trim()))
      return setError('name', '已有同名的任务')
  }
  if (key === 'source') {
    if (!src) return setError('source', '请选择源目录')
    if (sizeError.value) return false
    if (!supportsFilter.value && hasFilter.value) return setError('source', '远程仓库暂不支持筛选，请清空规则或更改目标类型')
    if (cross && inSource) return setError('source', '备份目标在源目录里面，换一个位置')
  }
  if (key === 'target') {
    if (checkingPath.value || pathError.value) return false
    if (!dst.trim()) return setError('destDir', kind.value === 'remote_repository' ? '请登录并选择远端仓库' : '请选择保存位置')
    if (cross && inSource) return setError('destDir', '备份目标在源目录里面，换一个位置')
  }
  return true
}

function checkPath(key: 'source' | 'dir') {
  const field = key === 'source' ? 'source' : 'destDir'
  const other = key === 'source' ? 'destDir' : 'source'
  const touched = !!errors.value[field] || !!errors.value[other]
  clearError(field)
  clearError(other)
  saveError.value = ''
  if (key === 'dir' && kind.value === 'archive') return
  const value = key === 'source' ? source.value : dest.value
  if (value.trim() || touched) validate(key === 'source' ? 'source' : 'target')
}

// 页签可以随便点，保存时把每一页都查一遍，跳到第一页有错的
async function save() {
  const owner = activeTarget.value
  if (checkingPath.value) return
  const bad = tabs.findIndex((t) => !validate(t.key, false))
  if (bad >= 0) {
    clearErrors()
    index.value = bad
    validate(tabs[bad].key)
    return
  }
  const requestAuthorization = canRequestAuthorization.value && authorizeOnSave.value
  const t = new taskModels.Task({
    id: editing.value?.id ?? '',
    name: name.value.trim(),
    source: source.value.trim(),
    destination: dest.value,
    target_kind: kind.value,
    algorithm: algo.value,
    encrypted: encrypted.value,
    retention: retention.value,
    schedule: kind.value !== 'archive' && interval.value ? { interval: interval.value } : undefined,
    filter: hasFilter.value ? filter.value : undefined,
  })
  try {
    if (editing.value) await api.saveTask(editing.value.name, t)
    else await api.addTask(t)
  } catch (e) {
    if (e instanceof api.ApiError && e.code === api.ErrCode.RemoteLoginRequired) {
      goTo(tabs.findIndex((t) => t.key === 'target'))
      remoteTarget.value = ''
      setError('destDir', e.message)
      return
    }
    saveError.value = e instanceof Error ? e.message : String(e)
    return
  }
  if (owner !== activeTarget.value) return
  try {
    await loadTasks()
  } catch {
    // 任务已经保存，首页会显示列表加载错误。
  }
  if (owner !== activeTarget.value) return
  notify('ok', editing.value ? '已保存任务' : '已创建任务', `「${t.name}」`)
  currentPage.value = 'home'
  if (requestAuthorization) {
    const task = taskByName(t.name)
    if (task?.schedule && task.target_kind === t.target_kind && task.destination === t.destination &&
        !savedSchedules.value.includes(task.id)) {
      authorizeSchedule(task)
    }
  }
}

function goTo(k: number) {
  clearErrors()
  index.value = k
}

function prev() {
  clearErrors()
  if (index.value === 0) currentPage.value = 'home'
  else index.value--
}

function next() {
  clearErrors()
  if (!validate(tab.value.key)) return
  if (last.value) save()
  else index.value++
}

// 输入框里按回车等于点继续，输入法选字的回车不算
function onKeydown(e: KeyboardEvent) {
  const el = e.target
  if (e.key !== 'Enter' || e.isComposing || e.keyCode === 229) return
  if (!(el instanceof HTMLInputElement) || el.type !== 'text' || el.readOnly) return
  e.preventDefault()
  next()
}

const title = computed(() => (editing.value ? `正在编辑：${editing.value.name}` : '新建任务'))

// openEditor 带了任务名就回填；任务不在了回首页
onMounted(async () => {
  if (!editingName.value) {
    try {
      await loadSettings()
      algo.value = settings.value.default_algorithm as 'none' | 'lz77' | 'huffman'
    } catch (e) {
      notify('warn', '设置读不出来', e instanceof Error ? e.message : String(e))
    }
    return
  }
  const t = taskByName(editingName.value)
  if (!t) {
    notify('fail', '找不到任务', `「${editingName.value}」`)
    currentPage.value = 'home'
    return
  }
  editing.value = t
  name.value = t.name
  algo.value = (t.algorithm as 'none' | 'lz77' | 'huffman') || 'lz77'
  encrypted.value = t.encrypted
  source.value = t.source
  includeDirs.value = t.filter?.include_dirs?.join('\n') ?? ''
  excludeDirs.value = t.filter?.exclude_dirs?.join('\n') ?? ''
  includeFiles.value = t.filter?.include_files?.join('\n') ?? ''
  excludeFiles.value = t.filter?.exclude_files?.join('\n') ?? ''
  includePaths.value = t.filter?.include_paths?.join('\n') ?? ''
  excludePaths.value = t.filter?.exclude_paths?.join('\n') ?? ''
  minBytes.value = t.filter?.min_bytes == null ? '' : String(t.filter.min_bytes)
  maxBytes.value = t.filter?.max_bytes == null ? '' : String(t.filter.max_bytes)
  modifiedFrom.value = t.filter?.modified_from ?? ''
  modifiedTo.value = t.filter?.modified_to ?? ''
  kind.value = targetKind(t)
  interval.value = t.schedule?.interval ?? ''
  mode.value = t.retention?.mode || 'all'
  amount.value = t.retention?.value || ''
  if (kind.value === 'local_repository') {
    localDir.value = t.destination
    return
  }
  if (kind.value === 'remote_repository') {
    remoteTarget.value = t.destination
    return
  }
  const parts = await api.splitArchivePath(t.destination)
  destDir.value = parts.dir
  destFile.value = parts.file
  if (parts.code !== 0) {
    index.value = tabs.findIndex((t) => t.key === 'target')
    setError('destDir', parts.message ?? '请重新选择保存目录')
  }
})
</script>

<template>
  <section class="page">
    <header class="editor-header">
      <div class="editor-head">
        <p>{{ title }}</p>
        <button v-if="editing" type="button" class="btn sm primary" :disabled="checkingPath" @click="save()">
          <svg class="ico sm"><use href="#i-save" /></svg>保存更改
        </button>
      </div>
      <ol class="stepper">
        <li v-for="(t, k) in tabs" :key="t.key" :class="{ done: k < index, current: k === index }">
          <button type="button" class="step" @click="goTo(k)">
            <span class="node">
              <svg v-if="k < index" class="ico sm"><use href="#i-check" /></svg>
              <template v-else>{{ k + 1 }}</template>
            </span>
            <span class="lbl">{{ t.label }}</span>
          </button>
        </li>
      </ol>
    </header>

    <div v-show="saveError" class="editor-body">
      <div class="alert tone-fail">
        <svg class="ico"><use href="#i-x-circle" /></svg>
        <div>{{ saveError }}</div>
      </div>
    </div>

    <form autocomplete="off" @submit.prevent @keydown="onKeydown">
      <section v-show="tab.key === 'basic'" class="editor-body">
        <h2 class="page-title">基本设置</h2>
        <div class="form">
          <div class="form-row">
            <label for="ed-name">任务名称<sup>*</sup></label>
            <div class="field">
              <input
                id="ed-name"
                v-model="name"
                class="input"
                :class="{ invalid: !!errors.name }"
                :aria-invalid="!!errors.name"
                aria-describedby="ed-name-error"
                placeholder="例如：我的文档"
                @input="clearError('name')"
              />
              <span v-show="errors.name" id="ed-name-error" class="field-error" role="alert">{{ errors.name }}</span>
            </div>
          </div>
          <div class="form-row">
            <span class="form-label">压缩算法</span>
            <div class="segmented pill">
              <label><input v-model="algo" type="radio" value="none" />不压缩</label>
              <label><input v-model="algo" type="radio" value="lz77" />LZ77</label>
              <label><input v-model="algo" type="radio" value="huffman" />Huffman</label>
            </div>
          </div>
          <div class="form-row">
            <label for="ed-type">目标类型</label>
            <div class="field">
              <select id="ed-type" v-model="kind" class="select" aria-describedby="ed-encryption" @change="clearErrors">
                <option v-for="(label, value) in targetLabels" :key="value" :value="value">{{ label }}</option>
              </select>
              <span v-if="kind !== 'archive'" id="ed-encryption" class="hint" aria-live="polite">
                {{ kind === 'local_repository' ? '仓库始终加密。首次备份设置口令，以后使用同一口令。'
                  : '客户端先加密再上传。请妥善保管仓库口令，登录密码不能代替仓库口令。' }}
              </span>
            </div>
          </div>
          <div v-if="kind === 'archive'" class="form-row">
            <span class="form-label">加密</span>
            <div class="field">
              <label class="check-row top">
                <input v-model="encrypted" type="checkbox" aria-describedby="ed-encryption" />归档加密
              </label>
              <span id="ed-encryption" class="hint">可选加密。启用后，备份和还原时需要输入口令。</span>
            </div>
          </div>
        </div>
      </section>

      <section v-show="tab.key === 'source'" class="editor-body wide">
        <h2 class="page-title">源数据</h2>
        <div class="editor-cols">
          <div class="card panel">
            <div class="panel-title">文件夹路径</div>
            <p class="panel-desc">没有筛选规则时备份整个目录。</p>
            <div class="field">
              <div class="input-group">
                <input
                  v-model="source"
                  class="input"
                  :class="{ invalid: !!errors.source }"
                  placeholder="选择源目录或输入路径"
                  @input="checkPath('source')"
                />
                <button type="button" class="btn secondary" @click="browse('source')">浏览…</button>
              </div>
              <span v-show="errors.source" class="field-error">{{ errors.source }}</span>
            </div>
          </div>
          <div class="card panel">
            <div class="panel-title">筛选规则</div>
            <template v-if="supportsFilter || hasFilter">
              <p class="hint">每行一条，支持 *、? 和字符组，区分大小写。路径以 / 分隔并相对于源目录，匹配目录时包含或排除其子树。目录规则匹配目录名或相对路径；文件名规则只匹配名称。同类包含规则满足任意一条即可，不同条件同时满足，排除优先。</p>
              <div class="filter-controls">
                <label>包含目录<textarea v-model="includeDirs" class="input" rows="2" placeholder="资料*" /></label>
                <label>排除目录<textarea v-model="excludeDirs" class="input" rows="2" placeholder="node_modules" /></label>
                <label>包含文件名<textarea v-model="includeFiles" class="input" rows="2" placeholder="*.txt" /></label>
                <label>排除文件名<textarea v-model="excludeFiles" class="input" rows="2" placeholder="*.tmp" /></label>
                <label>包含路径<textarea v-model="includePaths" class="input" rows="2" placeholder="资料/项目" /></label>
                <label>排除路径<textarea v-model="excludePaths" class="input" rows="2" placeholder="资料/项目/草稿.txt" /></label>
                <label>最小大小（字节）<input v-model="minBytes" class="input" inputmode="numeric" placeholder="不限" /></label>
                <label>最大大小（字节）<input v-model="maxBytes" class="input" inputmode="numeric" placeholder="不限" /></label>
                <label>修改时间起点<input v-model="modifiedFrom" class="input" placeholder="不限" /></label>
                <label>修改时间终点<input v-model="modifiedTo" class="input" placeholder="不限" /></label>
              </div>
              <p class="hint">大小和修改时间包含等于边界的文件，目录不受这两项限制。时间格式如 2026-12-25T09:00:00+08:00（须带时区），留空表示不限。</p>
              <p v-if="sizeError" class="field-error" role="alert">{{ sizeError }}</p>
              <button type="button" class="btn secondary" :disabled="!source.trim() || previewing || !!sizeError || !supportsFilter" @click="refreshPreview">
                {{ previewing ? '正在扫描…' : '预览备份' }}
              </button>
              <p v-if="previewError" class="field-error" role="alert">{{ previewError }}</p>
              <div v-if="preview" aria-live="polite">
                <p>入选 {{ preview.files }} 个文件，原始大小 {{ preview.bytes }} 字节</p>
                <p class="hint">排除 {{ preview.excluded?.length ?? 0 }} 项，读取失败 {{ preview.skips?.length ?? 0 }} 项</p>
                <ul class="preview-paths">
                  <li v-for="path in preview.paths" :key="path">{{ path }}</li>
                </ul>
                <details v-if="preview.excluded?.length">
                  <summary>主动排除的路径</summary>
                  <ul class="preview-paths">
                    <li v-for="path in preview.excluded" :key="path">{{ path }}</li>
                  </ul>
                </details>
                <details v-if="preview.skips?.length">
                  <summary>读取失败及原因</summary>
                  <ul class="preview-paths">
                    <li v-for="skip in preview.skips" :key="skip.path">{{ skip.path }} · {{ skip.reason }}</li>
                  </ul>
                </details>
              </div>
            </template>
            <p v-if="!supportsFilter" class="hint">远程仓库暂不支持筛选。</p>
          </div>
        </div>
      </section>

      <section v-show="tab.key === 'target'" class="editor-body">
        <h2 class="page-title">目标</h2>
        <div class="card">
          <div class="dest-head">
            <span class="dest-ico"><svg class="ico"><use :href="kind === 'remote_repository' ? '#i-database' : '#i-folder'" /></svg></span>
            <div class="path">
              <div class="dest-type">{{ targetLabels[kind] }}</div>
              <div class="dest-path">{{ displayPath(dest) || (checkingPath ? '正在检查路径…' : '还没有选位置') }}</div>
            </div>
          </div>
          <div class="card-body form">
            <template v-if="kind === 'remote_repository'">
              <RemoteTarget v-model="remoteTarget" :fixed="editing && targetKind(editing) === 'remote_repository' ? editing.destination : ''"
                @update:model-value="clearError('destDir')" />
              <span v-show="errors.destDir" class="field-error">{{ errors.destDir }}</span>
            </template>
            <div v-else class="form-row">
              <label for="ed-dir">文件夹</label>
              <div class="field">
                <div class="input-group">
                  <input
                    id="ed-dir"
                    v-model="targetDir"
                    class="input"
                    :class="{ invalid: !!errors.destDir }"
                    placeholder="选择保存目录或输入路径"
                    @input="checkPath('dir')"
                  />
                  <button type="button" class="btn secondary" @click="browse('dir')">浏览…</button>
                </div>
                <span v-show="errors.destDir" class="field-error">{{ errors.destDir }}</span>
              </div>
            </div>
            <div v-if="kind === 'archive'" class="form-row">
              <label for="ed-file">文件名</label>
              <div class="field">
                <input id="ed-file" v-model="destFile" class="input" @input="checkPath('dir')" placeholder="留空就用“源目录名.dbkp”" />
                <span v-if="pathError" class="field-error">{{ pathError }}</span>
                <span class="hint">每次备份都会覆盖这个归档，旧的那份不保留。</span>
              </div>
            </div>
          </div>
        </div>
      </section>

      <section v-show="tab.key === 'schedule'" class="editor-body">
        <h2 class="page-title">计划</h2>
        <div class="card panel">
          <div class="panel-title">自动运行</div>
          <p v-if="kind === 'archive'" class="hint">定时备份仅适用于增量仓库。</p>
          <div v-else class="form-row">
            <label for="ed-interval">备份周期</label>
            <div class="field">
              <select id="ed-interval" v-model="interval" class="select">
                <option value="">停用</option>
                <option value="hour">每小时</option>
                <option value="day">每天</option>
                <option value="week">每周</option>
              </select>
              <template v-if="interval">
                <span class="hint">应用打开时才会执行。</span>
                <span v-if="savedSchedule?.schedule?.interval === interval" class="hint">下次定时备份 {{ scheduleStatus(savedSchedule) }}</span>
                <label v-if="canRequestAuthorization" class="check-row top">
                  <input v-model="authorizeOnSave" type="checkbox" aria-describedby="ed-schedule-unlock" />允许定时备份自动解锁
                </label>
                <span v-if="canRequestAuthorization" id="ed-schedule-unlock" class="hint">保存任务后输入仓库口令，即可授权。</span>
                <div v-if="scheduleAuthorized && savedSchedule">
                  <span class="hint">已授权自动解锁。</span>
                  <button type="button" class="btn sm secondary"
                    :disabled="!!currentJob || changingAuthorization" @click="revokeSchedule(savedSchedule)">
                    撤销定时备份授权
                  </button>
                </div>
                <span v-else-if="!authorizeOnSave || !canRequestAuthorization" class="hint">未授权时，每次打开应用后需先手动备份一次。</span>
              </template>
            </div>
          </div>
        </div>
      </section>

      <section v-show="tab.key === 'options'" class="editor-body">
        <h2 class="page-title">选项</h2>
        <div class="card panel">
          <div class="panel-title">保留策略</div>
          <p v-if="kind === 'archive'" class="hint">每次备份都会覆盖同一份归档。</p>
          <RetentionOptions v-else v-model:mode="mode" v-model:amount="amount" :path="dest" :remote="kind === 'remote_repository'" />
        </div>
      </section>
    </form>

    <div class="editor-foot">
      <button type="button" class="btn secondary" @click="prev">
        <svg class="ico sm"><use href="#i-arrow-left" /></svg>{{ index === 0 ? '返回' : '上一步' }}
      </button>
      <button type="button" class="btn primary" :disabled="checkingPath && (last || tab.key === 'target')" @click="next">
        <template v-if="last"><svg class="ico sm"><use href="#i-save" /></svg>{{ editing ? '保存更改' : '保存' }}</template>
        <template v-else>继续<svg class="ico sm"><use href="#i-arrow-right" /></svg></template>
      </button>
    </div>
  </section>
</template>

<style scoped>
.filter-controls {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  margin: 12px 0;
}
.filter-controls textarea {
  height: auto;
  padding: 8px;
  resize: vertical;
}
.preview-paths {
  max-height: 180px;
  overflow: auto;
  overflow-wrap: anywhere;
  margin-top: 8px;
}
</style>
