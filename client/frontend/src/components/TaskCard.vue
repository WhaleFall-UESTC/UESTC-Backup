<script setup lang="ts">
import { computed } from 'vue'
import type { Task } from '../api'
import { isLocked, lastRunForTask, realtimeStatus, scheduleStatus, unlockHint } from '../store/tasks'
import { currentJob } from '../store/jobs'
import { rel, fmtDur, phaseLine, isIndeterminate } from '../format'
import StatusPill from './StatusPill.vue'
import { displayPath, targetKind, targetLabels } from '../task-target'
import PathLink from './PathLink.vue'

const props = defineProps<{ task: Task }>()
defineEmits<{ backup: []; cancel: []; edit: []; more: [] }>()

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
          <p class="task-file path" :title="displayPath(running.path)">{{ displayPath(running.path) }}</p>
          <div class="bar" :class="{ indeterminate: isIndeterminate(running) }">
            <div class="bar-fill" :style="{ width: pct + '%' }"></div>
          </div>
        </div>
      </template>
      <template v-else>
        <p class="task-meta"><span class="label">上次成功备份</span><span class="value">{{ run?.okAt ? rel(run.okAt) : '从未' }}</span></p>
        <p v-if="task.schedule" class="task-meta"><span class="label">下次定时备份</span><span class="value"><svg v-if="isLocked(task)" class="ico sm warn" role="img" :aria-label="unlockHint" :title="unlockHint"><use href="#i-alert-triangle" /></svg>{{ scheduleStatus(task) }}</span></p>
        <p v-if="task.realtime" class="task-meta"><span class="label">实时备份</span><span class="value"><svg v-if="isLocked(task)" class="ico sm warn" role="img" :aria-label="unlockHint" :title="unlockHint"><use href="#i-alert-triangle" /></svg>{{ realtimeStatus(task) }}</span></p>
        <p class="task-meta"><span class="label">用时</span><span class="value">{{ run?.durationNs ? fmtDur(run.durationNs / 1e9) : '—' }}</span></p>
        <p class="task-meta"><span class="label">源</span><PathLink class="value" :path="task.source" label="源目录" /></p>
        <p class="task-meta"><span class="label">{{ targetLabels[targetKind(task)] }}</span><span v-if="targetKind(task) === 'remote_repository'" class="value path">{{ displayPath(task.destination) }}</span><PathLink v-else class="value" :path="task.destination" :label="targetKind(task) === 'archive' ? '归档所在目录' : '本地仓库目录'" /></p>
      </template>
    </div>
    <div class="task-tags">
      <StatusPill :run="run" />
    </div>
    <div class="task-actions">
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
        <button type="button" class="btn sm ghost icon" aria-label="更多操作" @click="$emit('more')">
          <svg class="ico sm"><use href="#i-more" /></svg>
        </button>
      </template>
    </div>
  </article>
</template>
