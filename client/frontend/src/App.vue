<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import HomePage from './pages/HomePage.vue'
import EditorPage from './pages/EditorPage.vue'
import RestorePage from './pages/RestorePage.vue'
import SettingsPage from './pages/SettingsPage.vue'
import AboutPage from './pages/AboutPage.vue'
import NoticeHub from './components/NoticeHub.vue'
import ModalHost from './components/ModalHost.vue'
import { initJobs } from './store/jobs'
import { loadTasks } from './store/tasks'
import { notify } from './store/notices'
import { ApiError } from './api'

const navs = [
  { key: 'home', label: '首页', icon: 'home', page: HomePage },
  { key: 'editor', label: '新建任务', icon: 'database', page: EditorPage },
  { key: 'restore', label: '还原', icon: 'restore', page: RestorePage },
  { key: 'settings', label: '设置', icon: 'settings', page: SettingsPage },
] as const

const footNavs = [
  { key: 'about', label: '关于', icon: 'info', page: AboutPage },
] as const

type PageKey = (typeof navs)[number]['key'] | (typeof footNavs)[number]['key']
const allNavs = [...navs, ...footNavs]
const current = ref<PageKey>('home')
const collapsed = ref(false)
const currentPage = computed(() => allNavs.find((n) => n.key === current.value)!.page)

function toggleCollapse() {
  collapsed.value = !collapsed.value
}

onMounted(() => {
  initJobs()
  loadTasks().catch((e: ApiError) => notify('fail', '任务列表读不出来', e.message))
})
</script>

<template>
  <div class="app" :class="{ collapsed }">
    <nav class="sidebar" aria-label="主导航">
      <div class="brand">
        <div class="brand-mark"><svg class="ico"><use href="#i-archive" /></svg></div>
        <div>
          <div class="brand-name">UESTC-Backup</div>
          <div class="brand-tag">本地目录备份</div>
        </div>
      </div>

      <div class="sidebar-body">
        <button
          v-for="n in navs"
          :key="n.key"
          type="button"
          class="nav-item"
          :class="{ active: current === n.key }"
          @click="current = n.key"
        >
          <svg class="ico"><use :href="`#i-${n.icon}`" /></svg><span class="nav-label">{{ n.label }}</span>
        </button>
      </div>

      <div class="sidebar-foot">
        <button
          v-for="n in footNavs"
          :key="n.key"
          type="button"
          class="nav-item"
          :class="{ active: current === n.key }"
          @click="current = n.key"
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
        <div class="status-main"><span class="status-idle">没有正在运行的作业</span></div>
      </header>

      <main class="content">
        <component :is="currentPage" />
      </main>
    </div>
  </div>

  <NoticeHub />
  <ModalHost />
</template>
