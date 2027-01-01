<script setup lang="ts">
import { computed } from 'vue'
import type { Task, Snapshot } from '../api'
import { isLocked, lastRunForTask, realtimeStatus, scheduleStatus, unlockHint, type TaskRun } from '../store/tasks'
import { currentJob } from '../store/jobs'
import { rel, fmtDur, isIndeterminate } from '../format'
import StatusPill from './StatusPill.vue'
import { displayPath, targetKind } from '../task-target'
import PathLink from './PathLink.vue'

const props = defineProps<{ tasks: Task[] }>()
defineEmits<{ backup: [Task]; cancel: []; edit: [Task]; more: [Task] }>()

const algoNames: Record<string, string> = { none: '不压缩', lz77: 'LZ77', huffman: 'Huffman' }

interface Row {
  task: Task
  run?: TaskRun
  running: Snapshot | null
  barWidth: string
  pctLabel: string
  indeterminate: boolean
  sub: string
  lastOk: string
  duration: string
}

const rows = computed<Row[]>(() =>
  props.tasks.map((t) => {
    const run = lastRunForTask(t)
    const j = currentJob.value
    const running = j && j.kind === 'backup' && j.task === t.name ? j : null
    const pct = running && running.total_files ? (running.done_files / running.total_files) * 100 : 0
    return {
      task: t,
      run,
      running,
      barWidth: `${pct}%`,
      pctLabel: `${Math.round(pct)}%`,
      indeterminate: running ? isIndeterminate(running) : false,
      sub: `${algoNames[t.algorithm] ?? t.algorithm}${t.encrypted ? ' · 已加密' : ''}`,
      lastOk: run?.okAt ? rel(run.okAt) : '从未',
      duration: run?.durationNs ? fmtDur(run.durationNs / 1e9) : '—',
    }
  }),
)
</script>

<template>
  <div class="card table-wrap">
    <table class="details">
      <thead>
        <tr>
          <th>任务</th>
          <th>上次成功备份</th>
          <th>用时</th>
          <th>源</th>
          <th>目标</th>
          <th>状态</th>
          <th class="actions">操作</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="r in rows" :key="r.task.id" :class="{ running: r.running }">
          <td>
            <div class="cell-main">{{ r.task.name }}</div>
            <span class="cell-sub">{{ r.sub }}</span>
            <div v-if="r.task.schedule" class="cell-sub">下次定时备份 <svg v-if="isLocked(r.task)" class="ico sm warn" role="img" :aria-label="unlockHint" :title="unlockHint"><use href="#i-alert-triangle" /></svg>{{ scheduleStatus(r.task) }}</div>
            <div v-if="r.task.realtime" class="cell-sub">实时备份 <svg v-if="isLocked(r.task)" class="ico sm warn" role="img" :aria-label="unlockHint" :title="unlockHint"><use href="#i-alert-triangle" /></svg>{{ realtimeStatus(r.task) }}</div>
          </td>
          <td v-if="r.running">
            <div class="row-progress">
              <div class="bar" :class="{ indeterminate: r.indeterminate }">
                <div class="bar-fill" :style="{ width: r.barWidth }"></div>
              </div>
              <span class="pct">{{ r.pctLabel }}</span>
            </div>
          </td>
          <td v-else>{{ r.lastOk }}</td>
          <td>{{ r.running ? '—' : r.duration }}</td>
          <td><PathLink :path="r.task.source" label="源目录" /></td>
          <td><span v-if="targetKind(r.task) === 'remote_repository'" class="path">{{ displayPath(r.task.destination) }}</span><PathLink v-else :path="r.task.destination" :label="targetKind(r.task) === 'archive' ? '归档所在目录' : '本地仓库目录'" /></td>
          <td><StatusPill :run="r.run" /></td>
          <td class="actions">
            <button v-if="r.running" type="button" class="btn sm secondary" @click="$emit('cancel')">取消</button>
            <template v-else>
              <button type="button" class="btn sm primary icon" aria-label="立即备份" @click="$emit('backup', r.task)">
                <svg class="ico sm"><use href="#i-play" /></svg>
              </button>
              <button type="button" class="btn sm secondary icon" aria-label="编辑" @click="$emit('edit', r.task)">
                <svg class="ico sm"><use href="#i-edit" /></svg>
              </button>
              <button type="button" class="btn sm ghost icon" aria-label="更多操作" @click="$emit('more', r.task)">
                <svg class="ico sm"><use href="#i-more" /></svg>
              </button>
            </template>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
