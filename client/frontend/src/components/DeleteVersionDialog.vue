<script setup lang="ts">
import type { VersionInfo } from '../api'
import { displayPath } from '../task-target'
import { fmtTime } from '../format'
import { modalBusy } from '../store/modal'

defineProps<{ path: string; version: VersionInfo }>()
const emit = defineEmits<{ close: []; confirm: [] }>()
</script>

<template>
  <div>
    <h2>删除远端版本</h2>
    <p class="path" :title="displayPath(path)">{{ displayPath(path) }}</p>
    <p><time :datetime="version.created_at">{{ fmtTime(Date.parse(version.created_at)) }}</time> · <code>{{ version.id }}</code></p>
    <p>删除后将无法还原此版本。此操作不会删除任务或其他版本。</p>
    <div class="modal-actions">
      <button type="button" class="btn secondary" :disabled="modalBusy" @click="emit('close')">取消</button>
      <button type="button" class="btn danger-solid" :disabled="modalBusy" @click="emit('confirm')">
        <svg class="ico sm"><use href="#i-trash" /></svg>{{ modalBusy ? '正在删除…' : '确认删除' }}
      </button>
    </div>
  </div>
</template>
