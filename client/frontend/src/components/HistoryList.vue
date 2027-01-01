<script setup lang="ts">
import { displayPath } from '../task-target'
import { copyFullPath, displayPath as displayLocalPath, displayPathError } from '../display-path'
import { computed, ref } from 'vue'
import type { RunRecord } from '../api'
import { fmtDur, fmtSize, fmtTime, kindLabel } from '../format'

const props = defineProps<{ records: RunRecord[] }>()
const expanded = ref<Record<string, boolean>>({})

function stateLabel(r: RunRecord): string {
  if (r.state === 'cancelled') return '已取消'
  if (r.state === 'failed' || r.code !== 0) return r.skipped > 0 ? `跳过 ${r.skipped} 个文件` : '失败'
  if (r.kind === 'verify') return '通过'
  return '成功'
}

function dotClass(r: RunRecord): string {
  if (r.state === 'cancelled') return 'cancel'
  if (r.state === 'failed' || r.code !== 0) return r.skipped > 0 ? 'warn' : 'fail'
  return ''
}

function runLabel(r: RunRecord): string {
  if (r.kind !== 'backup') return kindLabel(r.kind)
  return r.trigger === 'scheduled' ? '定时备份' : r.trigger === 'realtime' ? '实时备份' : '手动备份'
}

const summaries = computed(() =>
  props.records.map((r) => ({
    run: r,
    text: [
      `${runLabel(r)} — ${stateLabel(r)}`,
      r.files > 0 ? `${r.files} 个文件` : '',
      r.bytes > 0 ? fmtSize(r.bytes) : '',
      r.duration > 0 ? `用时 ${fmtDur(r.duration / 1e9)}` : '',
    ].filter(Boolean).join('，'),
  })),
)
</script>

<template>
  <div class="log-list">
    <article v-for="item in summaries" :key="item.run.id" class="log-entry">
      <button
        type="button"
        class="log-toggle"
        :class="{ open: expanded[item.run.id] }"
        :aria-expanded="!!expanded[item.run.id]"
        @click="expanded[item.run.id] = !expanded[item.run.id]"
      >
        <span class="log-dot" :class="dotClass(item.run)"></span>
        <span class="log-time">{{ fmtTime(item.run.time) }}</span>
        <span class="log-summary">{{ item.text }}</span>
        <svg class="ico sm"><use href="#i-chevron-down" /></svg>
      </button>
      <div v-if="expanded[item.run.id]" class="log-content">
        <dl class="run-detail">
          <div><dt>类型</dt><dd>{{ kindLabel(item.run.kind) }}</dd></div>
          <div>
            <dt>{{ item.run.kind === 'backup' ? '任务' : '归档' }}</dt>
            <dd class="path" :title="item.run.kind === 'backup' ? item.run.task : displayPath(item.run.archive ?? '')">
              {{ item.run.kind === 'backup' ? item.run.task : displayPath(item.run.archive ?? '') }}
            </dd>
          </div>
          <div><dt>文件</dt><dd>{{ item.run.files }} 个，{{ fmtSize(item.run.bytes) }}</dd></div>
          <div v-if="item.run.renamed > 0"><dt>另存</dt><dd>{{ item.run.renamed }} 个</dd></div>
          <div><dt>用时</dt><dd>{{ fmtDur(item.run.duration / 1e9) }}</dd></div>
          <div v-if="item.run.error"><dt>错误</dt><dd class="error-text">{{ displayPathError(item.run.error) }}</dd></div>
          <div v-if="item.run.skips?.length">
            <dt>跳过 {{ item.run.skips.length }} 个</dt>
            <dd>
              <ul class="skip-list">
                <li v-for="skip in item.run.skips" :key="skip.path">
                  <span class="path" :title="displayLocalPath(skip.path)" @copy="copyFullPath($event, skip.path)">{{ displayLocalPath(skip.path) }}</span>
                  <span class="skip-reason">{{ skip.reason }}</span>
                </li>
              </ul>
            </dd>
          </div>
        </dl>
      </div>
    </article>
  </div>
</template>
