<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import * as api from '../api'
import type { AppInfo } from '../api'
import HistoryList from '../components/HistoryList.vue'
import { history, historyError, historyLoading, loadHistory } from '../store/history'
import { copyFullPath, displayPath } from '../display-path'

type AboutTab = 'general' | 'libs' | 'history' | 'sysinfo'
const tab = ref<AboutTab>('general')
const appInfo = ref<AppInfo | null>(null)
const appInfoError = ref('')

const version = computed(() => {
  const value = appInfo.value?.version
  if (!value) return '…'
  return value.startsWith('v') ? value : `v${value}`
})

const system = computed(() => {
  const info = appInfo.value
  if (!info) return '…'
  const names: Record<string, string> = { windows: 'Windows', darwin: 'macOS', linux: 'Linux' }
  return `${names[info.os] ?? info.os} ${info.arch}`
})

onMounted(() => {
  loadHistory().catch(() => {})
  api.getAppInfo().then(
    (info) => { appInfo.value = info },
    (e) => { appInfoError.value = e instanceof Error ? e.message : String(e) },
  )
})
</script>

<template>
  <section class="page">
    <h2 class="page-title">关于</h2>
    <div class="tabs" role="tablist" aria-label="关于">
      <button type="button" role="tab" :aria-selected="tab === 'general'" :class="{ active: tab === 'general' }" @click="tab = 'general'">常规</button>
      <button type="button" role="tab" :aria-selected="tab === 'libs'" :class="{ active: tab === 'libs' }" @click="tab = 'libs'">第三方库</button>
      <button type="button" role="tab" :aria-selected="tab === 'history'" :class="{ active: tab === 'history' }" @click="tab = 'history'">运行记录</button>
      <button type="button" role="tab" :aria-selected="tab === 'sysinfo'" :class="{ active: tab === 'sysinfo' }" @click="tab = 'sysinfo'">系统信息</button>
    </div>

    <div v-if="tab === 'general'" class="about-pane">
      <div class="about-head"><h3>UESTC-Backup</h3><span class="pill">{{ version }}</span></div>
      <div class="about-body">
        <p class="muted">软件开发系统综合实验期末大作业</p>
      </div>
    </div>
    <div v-else-if="tab === 'libs'" class="about-pane">
      <div class="card table-wrap">
        <table>
          <thead><tr><th>名称</th><th>用在哪</th><th>许可证</th></tr></thead>
          <tbody>
            <tr><td class="cell-main">Wails v2.17.1</td><td>桌面应用的壳，把 Go 的方法绑给界面调用</td><td>MIT</td></tr>
            <tr><td class="cell-main">Vue 3</td><td>界面框架</td><td>MIT</td></tr>
            <tr><td class="cell-main">Vite 7</td><td>前端构建</td><td>MIT</td></tr>
            <tr><td class="cell-main">TypeScript 5</td><td>前端的语言</td><td>Apache-2.0</td></tr>
          </tbody>
        </table>
      </div>
    </div>
    <div v-else-if="tab === 'sysinfo'" class="about-pane">
      <div v-if="appInfoError" class="alert tone-fail">{{ appInfoError }}</div>
      <dl v-else class="kv">
        <div><dt>版本</dt><dd>{{ version }}</dd></div>
        <div><dt>操作系统</dt><dd>{{ system }}</dd></div>
        <div><dt>配置目录</dt><dd class="path" @copy="copyFullPath($event, appInfo?.config_dir ?? '')">{{ displayPath(appInfo?.config_dir ?? '') || '…' }}</dd></div>
        <div><dt>归档格式</dt><dd>.dbkp，完整性用 CRC-64/ECMA 校验</dd></div>
      </dl>
    </div>
    <div v-else class="about-pane">
      <div v-if="historyError" class="alert tone-fail">{{ historyError }}</div>
      <p v-else-if="historyLoading && !history.length" class="muted">正在读取运行记录…</p>
      <HistoryList v-else-if="history.length" :records="history" />
      <div v-else class="card no-matches">暂无运行记录</div>
    </div>
  </section>
</template>
