<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Quit, WindowIsMaximised, WindowMinimise, WindowToggleMaximise } from '../wailsjs/runtime/runtime'
import HomePage from './pages/HomePage.vue'
import EditorPage from './pages/EditorPage.vue'
import RestorePage from './pages/RestorePage.vue'
import SettingsPage from './pages/SettingsPage.vue'
import AboutPage from './pages/AboutPage.vue'
import HistoryPage from './pages/HistoryPage.vue'
import NoticeHub from './components/NoticeHub.vue'
import AccountCard from './components/AccountCard.vue'
import ModalHost from './components/ModalHost.vue'
import { currentJob } from './store/jobs'
import { taskByName } from './store/tasks'
import { initWorkspace } from './store/workspace'
import { activeTarget } from './store/account'
import { currentPage, editingName, editorSeq, openEditor, type PageKey } from './store/nav'
import { notify } from './store/notices'
import * as api from './api'
import { ApiError } from './api'
import { displayPath } from './task-target'
import { setHomePath } from './display-path'
import { phaseLine, isIndeterminate, kindLabel } from './format'

const navs = [
  { key: 'home', label: '首页', icon: 'home', page: HomePage },
  { key: 'editor', label: '新建任务', icon: 'database', page: EditorPage },
  { key: 'restore', label: '还原', icon: 'restore', page: RestorePage },
  { key: 'settings', label: '设置', icon: 'settings', page: SettingsPage },
] as const

const footNavs = [
  { key: 'about', label: '关于', icon: 'info', page: AboutPage },
] as const

const allNavs = [...navs, ...footNavs]
const collapsed = ref(false)
const maximised = ref(false)
const currentPageComponent = computed(() => {
  if (currentPage.value === 'history') return HistoryPage
  return allNavs.find((n) => n.key === currentPage.value)!.page
})

const job = currentJob
const jobPct = computed(() => {
  const j = job.value
  return j && j.total_files ? (j.done_files / j.total_files) * 100 : 0
})
const jobTask = computed(() => (job.value?.kind === 'backup' ? taskByName(job.value.task) : undefined))
const jobDetail = computed(() => {
  const j = job.value
  if (!j) return ''
  if (j.path) return displayPath(j.path)
  if (!isIndeterminate(j)) return ''
  const t = jobTask.value
  if (!t) return '正在准备归档…'
  const phases = ['打包', ...(t.algorithm === 'none' ? [] : ['压缩']), ...(t.encrypted ? ['加密'] : [])]
  const step = phases.indexOf(j.phase) + 1
  return `${step ? `第 ${step}/${phases.length} 步 · ` : ''}归档：${displayPath(t.destination)}`
})

function toggleCollapse() {
  collapsed.value = !collapsed.value
}

// 新建任务走 openEditor，已经停在编辑页时再点也能重开成空表单
function go(key: PageKey) {
  if (key === 'editor') openEditor()
  else currentPage.value = key
}

function cancelJob() {
  const j = job.value
  if (!j) return
  api.cancelJob(j.id).catch((e: ApiError) => notify('fail', '取消失败', e.message))
}

function syncMaximised() {
  WindowIsMaximised().then((v) => { maximised.value = v }).catch(() => {})
}

function toggleMaximise() {
  WindowToggleMaximise()
  syncMaximised()
}

onMounted(() => {
  api.getAppInfo().then((info) => setHomePath(info.home_dir)).catch(() => {})
  syncMaximised()
  window.addEventListener('resize', syncMaximised)
  initWorkspace().catch((e) => notify('fail', '账号状态读不出来', e instanceof Error ? e.message : String(e)))
})

onUnmounted(() => {
  window.removeEventListener('resize', syncMaximised)
})
</script>

<template>
  <div class="app" :class="{ collapsed }">
    <nav class="sidebar" aria-label="主导航">
      <div class="brand">
        <div class="brand-mark"><svg class="ico"><use href="#i-archive" /></svg></div>
        <div>
          <div class="brand-name">Packup</div>
          <div class="brand-tag">本地与远端备份</div>
        </div>
      </div>

      <div class="sidebar-body">
        <button
          v-for="n in navs"
          :key="n.key"
          type="button"
          class="nav-item"
          :class="{ active: currentPage === n.key && !(currentPage === 'editor' && editingName) }"
          @click="go(n.key)"
        >
          <svg class="ico"><use :href="`#i-${n.icon}`" /></svg><span class="nav-label">{{ n.label }}</span>
        </button>
      </div>

      <AccountCard />
      <div class="sidebar-foot">
        <button
          v-for="n in footNavs"
          :key="n.key"
          type="button"
          class="nav-item"
          :class="{ active: currentPage === n.key }"
          @click="go(n.key)"
        >
          <svg class="ico"><use :href="`#i-${n.icon}`" /></svg><span class="nav-label">{{ n.label }}</span>
        </button>
      </div>
    </nav>

    <div class="main">
      <header class="statusbar" role="status">
        <button
          type="button"
          class="icon-btn"
          :aria-label="collapsed ? '展开侧栏' : '收起侧栏'"
          @click="toggleCollapse"
        >
          <svg class="ico"><use href="#i-menu" /></svg>
        </button>
        <div class="status-main">
          <template v-if="job">
            <div class="status-line">
              <strong>{{ kindLabel(job.kind) }}{{ job.task ? `「${job.task}」` : '' }}</strong>
              <span>–</span>
              <span>{{ phaseLine(job) }}</span>
            </div>
            <div class="status-file path" :title="jobDetail">{{ jobDetail }}</div>
          </template>
          <span v-else class="status-idle">没有正在运行的作业</span>
        </div>
        <button v-if="job" type="button" class="btn sm secondary" @click="cancelJob">
          <svg class="ico sm"><use href="#i-stop" /></svg>取消
        </button>
        <div class="win-controls" aria-label="窗口控制">
          <button type="button" class="win-btn" aria-label="最小化" @click="WindowMinimise()">
            <svg viewBox="0 0 12 12" aria-hidden="true"><line x1="2" y1="6" x2="10" y2="6" /></svg>
          </button>
          <button type="button" class="win-btn" :aria-label="maximised ? '还原' : '最大化'" @click="toggleMaximise">
            <svg v-if="maximised" viewBox="0 0 12 12" aria-hidden="true">
              <path d="M4 3.5V2.5h5.5V8H8.5" />
              <rect x="2.5" y="4" width="5.5" height="5.5" />
            </svg>
            <svg v-else viewBox="0 0 12 12" aria-hidden="true">
              <rect x="2.5" y="2.5" width="7" height="7" />
            </svg>
          </button>
          <button type="button" class="win-btn close" aria-label="关闭" @click="Quit()">
            <svg viewBox="0 0 12 12" aria-hidden="true"><line x1="2.5" y1="2.5" x2="9.5" y2="9.5" /><line x1="9.5" y1="2.5" x2="2.5" y2="9.5" /></svg>
          </button>
        </div>
        <div v-if="job" class="bar" :class="{ indeterminate: isIndeterminate(job) }">
          <div class="bar-fill" :style="{ width: jobPct + '%' }"></div>
        </div>
      </header>

      <main class="content">
        <KeepAlive include="RestorePage" :key="activeTarget">
          <component :is="currentPageComponent" :key="currentPage === 'restore' ? 'restore' : editorSeq" />
        </KeepAlive>
      </main>
    </div>
  </div>

  <NoticeHub />
  <ModalHost />
</template>
