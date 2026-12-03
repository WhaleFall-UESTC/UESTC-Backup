<script setup lang="ts">
import { computed } from 'vue'
import type { Task } from '../api'
import { lastRunForTask } from '../store/tasks'
import { currentJob } from '../store/jobs'
import { rel, fmtDur, phaseLine, isIndeterminate } from '../format'
import StatusPill from './StatusPill.vue'

const props = defineProps<{ task: Task }>()
defineEmits<{ backup: []; cancel: []; edit: []; history: [] }>()

const algoNames: Record<string, string> = { none: '不压缩', lz77: 'LZ77', huffman: 'Huffman' }
const run = computed(() => lastRunForTask(props.task))

// 这个任务有备份作业在跑时，四行信息换成进度，按钮换成取消
const running = computed(() => {
  const j = currentJob.value
  return j && j.kind === 'backup' && j.task === props.task.name ? j : null
})
const pct = computed(() => {
  const j = running.value
  return j && j.total_files ? (j.done_files / j.total_files) * 100 : 0
})
</script>

<template>
  <article class="card task" :class="{ running: running }">
    <div class="task-text">
      <h3 class="task-name">
        {{ task.name }}
        <span class="tag">{{ algoNames[task.algorithm] ?? task.algorithm }}</span>
        <span v-if="task.encrypted" class="tag"><svg class="ico sm"><use href="#i-lock" /></svg>已加密</span>
      </h3>
      <template v-if="running">
        <div class="task-progress">
          <p class="task-meta"><span class="label">备份</span><span class="value">{{ phaseLine(running) }}</span></p>
          <p class="task-file path" :title="running.path">{{ running.path }}</p>
          <div class="bar" :class="{ indeterminate: isIndeterminate(running) }">
            <div class="bar-fill" :style="{ width: pct + '%' }"></div>
          </div>
        </div>
      </template>
      <template v-else>
        <p class="task-meta"><span class="label">上次成功备份</span><span class="value">{{ run?.okAt ? rel(run.okAt) : '从未' }}</span></p>
        <p class="task-meta"><span class="label">用时</span><span class="value">{{ run?.durationNs ? fmtDur(run.durationNs / 1e9) : '—' }}</span></p>
        <p class="task-meta"><span class="label">源</span><span class="value path" :title="task.source">{{ task.source }}</span></p>
        <p class="task-meta"><span class="label">归档</span><span class="value path" :title="task.destination">{{ task.destination }}</span></p>
      </template>
    </div>
    <div class="task-tags">
      <StatusPill :run="run" />
    </div>
    <div class="task-actions">
      <button type="button" class="btn sm ghost icon" aria-label="运行记录" title="运行记录" @click="$emit('history')">
        <svg class="ico sm"><use href="#i-clock" /></svg>
      </button>
      <button v-if="running" type="button" class="btn sm secondary" @click="$emit('cancel')">
        <svg class="ico sm"><use href="#i-stop" /></svg>取消
      </button>
      <template v-else>
        <button type="button" class="btn sm primary" @click="$emit('backup')">
          <svg class="ico sm"><use href="#i-play" /></svg>立即备份
        </button>
        <button type="button" class="btn sm secondary icon" aria-label="编辑" @click="$emit('edit')">
          <svg class="ico sm"><use href="#i-edit" /></svg>
        </button>
      </template>
    </div>
  </article>
</template>
