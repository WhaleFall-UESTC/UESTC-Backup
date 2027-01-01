<script setup lang="ts">
import { computed } from 'vue'
import type { Task } from '../api'
import { isLocked, lastRunForTask } from '../store/tasks'
import { currentJob } from '../store/jobs'
import { rel, fmtTime, phaseLine, isIndeterminate } from '../format'
import StatusPill from './StatusPill.vue'
import { displayPath, targetKind, targetLabels } from '../task-target'
import PathLink from './PathLink.vue'

const props = defineProps<{ task: Task }>()
defineEmits<{ backup: []; cancel: []; edit: []; more: [] }>()

const periods: Record<string, string> = { hour: '1 小时', day: '1 天', week: '1 周' }
const kindIcons = { archive: '#i-archive', local_repository: '#i-folder', remote_repository: '#i-database' }
const kind = computed(() => targetKind(props.task))
const run = computed(() => lastRunForTask(props.task))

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
        <span class="tag">
          <svg class="ico sm" role="img" :aria-label="targetLabels[kind]"><title>{{ targetLabels[kind] }}</title><use :href="kindIcons[kind]" /></svg>
        </span>
        <span v-if="task.schedule" class="tag"><svg class="ico sm" role="img" aria-label="定时备份"><title>定时备份</title><use href="#i-clock" /></svg>{{ periods[task.schedule.interval] }}</span>
        <span v-if="task.realtime" class="tag"><svg class="ico sm" role="img" aria-label="实时备份"><title>实时备份</title><use href="#i-zap" /></svg></span>
        <span v-if="task.encrypted" class="tag"><svg class="ico sm" role="img" aria-label="已加密"><title>已加密</title><use href="#i-lock" /></svg></span>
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
        <p v-if="task.schedule" class="task-meta"><span class="label">下次定时备份</span><span class="value">{{ fmtTime(task.schedule.next_run) }}</span></p>
        <p v-if="(task.schedule || task.realtime) && isLocked(task)" class="task-meta task-unlock">
          <svg class="ico sm warn" aria-hidden="true"><use href="#i-alert-triangle" /></svg>手动备份并输入口令，解锁自动备份
        </p>
        <p class="task-meta"><span class="label">源</span><PathLink class="value" :path="task.source" label="源目录" /></p>
        <p class="task-meta"><span class="label">{{ targetLabels[kind] }}</span><span v-if="kind === 'remote_repository'" class="value path">{{ displayPath(task.destination) }}</span><PathLink v-else class="value" :path="task.destination" :label="kind === 'archive' ? '归档所在目录' : '本地仓库目录'" /></p>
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
