<script setup lang="ts">
import { displayPath } from '../task-target'
import { copyFullPath, displayPath as displayLocalPath } from '../display-path'
import { computed, onMounted } from 'vue'
import HistoryList from '../components/HistoryList.vue'
import StatusPill from '../components/StatusPill.vue'
import { currentPage, historyTaskID } from '../store/nav'
import { history, historyError, historyForTask, historyLoading, loadHistory } from '../store/history'
import { lastRunForTask, tasks } from '../store/tasks'

const task = computed(() => tasks.value.find((t) => t.id === historyTaskID.value))
const records = computed(() => (task.value ? historyForTask(task.value) : []))
const run = computed(() => (task.value ? lastRunForTask(task.value) : undefined))
const algoNames: Record<string, string> = { none: '不压缩', lz77: 'LZ77', huffman: 'Huffman' }

onMounted(() => {
  loadHistory().catch(() => {})
})
</script>

<template>
  <section class="page">
    <div class="page-head">
      <button type="button" class="btn sm ghost" @click="currentPage = 'home'">
        <svg class="ico sm"><use href="#i-arrow-left" /></svg>返回
      </button>
    </div>

    <template v-if="task">
      <div class="card task head">
        <div class="task-text">
          <h3 class="task-name">
            {{ task.name }}
            <span class="tag">{{ algoNames[task.algorithm] ?? task.algorithm }}</span>
            <span v-if="task.encrypted" class="tag"><svg class="ico sm"><use href="#i-lock" /></svg>已加密</span>
          </h3>
          <p class="task-meta"><span class="label">源</span><span class="value path" :title="displayLocalPath(task.source)" @copy="copyFullPath($event, task.source)">{{ displayLocalPath(task.source) }}</span></p>
          <p class="task-meta"><span class="label">归档</span><span class="value path" :title="displayPath(task.destination)">{{ displayPath(task.destination) }}</span></p>
        </div>
        <div class="task-tags"><StatusPill :run="run" /></div>
      </div>
      <h3 class="section-label">历次运行</h3>
      <div v-if="historyError" class="alert tone-fail">{{ historyError }}</div>
      <p v-else-if="historyLoading && !records.length" class="muted">正在读取运行记录…</p>
      <HistoryList v-else-if="records.length" :records="records" />
      <div v-else class="card no-matches">暂无运行记录</div>
    </template>
    <div v-else class="card no-matches">找不到此任务</div>
  </section>
</template>
