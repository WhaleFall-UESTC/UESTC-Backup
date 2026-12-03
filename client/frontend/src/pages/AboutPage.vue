<script setup lang="ts">
import { onMounted, ref } from 'vue'
import HistoryList from '../components/HistoryList.vue'
import { history, historyError, historyLoading, loadHistory } from '../store/history'

type AboutTab = 'general' | 'libs' | 'history' | 'sysinfo'
const tab = ref<AboutTab>('general')

onMounted(() => {
  loadHistory().catch(() => {})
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
      <p class="muted">UESTC-Backup 本地目录备份工具。</p>
    </div>
    <div v-else-if="tab === 'libs'" class="about-pane">
      <p class="muted">第三方库清单还没有做。</p>
    </div>
    <div v-else-if="tab === 'sysinfo'" class="about-pane">
      <p class="muted">系统信息还没有做。</p>
    </div>
    <div v-else class="about-pane">
      <div v-if="historyError" class="alert tone-fail">{{ historyError }}</div>
      <p v-else-if="historyLoading && !history.length" class="muted">正在读取运行记录…</p>
      <HistoryList v-else-if="history.length" :records="history" />
      <div v-else class="card no-matches">还没有运行过。</div>
    </div>
  </section>
</template>
