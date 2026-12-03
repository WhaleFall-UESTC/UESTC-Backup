<script setup lang="ts">
import { computed } from 'vue'
import type { Task } from '../api'
import { lastRuns } from '../store/tasks'
import { rel, fmtDur } from '../format'
import StatusPill from './StatusPill.vue'

const props = defineProps<{ task: Task }>()
defineEmits<{ backup: [] }>()

const algoNames: Record<string, string> = { none: '不压缩', lz77: 'LZ77', huffman: 'Huffman' }
const run = computed(() => lastRuns.value[props.task.name])
</script>

<template>
  <article class="card task">
    <div class="task-text">
      <h3 class="task-name">
        {{ task.name }}
        <span class="tag">{{ algoNames[task.algorithm] ?? task.algorithm }}</span>
        <span v-if="task.encrypted" class="tag"><svg class="ico sm"><use href="#i-lock" /></svg>已加密</span>
      </h3>
      <p class="task-meta"><span class="label">上次成功备份</span><span class="value">{{ run?.okAt ? rel(run.okAt) : '从未' }}</span></p>
      <p class="task-meta"><span class="label">用时</span><span class="value">{{ run?.durationNs ? fmtDur(run.durationNs / 1e9) : '—' }}</span></p>
      <p class="task-meta"><span class="label">源</span><span class="value path" :title="task.source">{{ task.source }}</span></p>
      <p class="task-meta"><span class="label">归档</span><span class="value path" :title="task.destination">{{ task.destination }}</span></p>
    </div>
    <div class="task-tags">
      <StatusPill :run="run" />
    </div>
    <div class="task-actions">
      <button type="button" class="btn sm primary" @click="$emit('backup')">
        <svg class="ico sm"><use href="#i-play" /></svg>立即备份
      </button>
    </div>
  </article>
</template>
