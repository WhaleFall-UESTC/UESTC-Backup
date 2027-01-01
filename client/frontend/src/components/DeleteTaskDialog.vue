<script setup lang="ts">
import { copyFullPath, displayPath } from '../display-path'
import { ref } from 'vue'
import * as api from '../api'
import type { Task } from '../api'
import { targetKind } from '../task-target'
import { activeTarget } from '../store/account'
import { loadTasks, tasks } from '../store/tasks'
import { notify } from '../store/notices'

const props = defineProps<{ task: Task }>()
const emit = defineEmits<{ close: [] }>()

const removeArchive = ref(false)
const deleting = ref(false)
const error = ref('')

async function confirmDelete() {
  if (deleting.value) return
  const owner = activeTarget.value
  deleting.value = true
  error.value = ''
  try {
    await api.deleteTask(props.task.name, removeArchive.value)
    if (owner !== activeTarget.value) return
    tasks.value = tasks.value.filter((item) => item.id !== props.task.id)
    notify('cancel', '已删除')
    emit('close')
  } catch (e) {
    if (owner !== activeTarget.value) return
    const message = e instanceof Error ? e.message : String(e)
    if (removeArchive.value) {
      await loadTasks().catch(() => {})
      if (owner !== activeTarget.value) return
      if (!tasks.value.some((item) => item.name === props.task.name)) {
        notify('fail', '归档删除失败', message)
        emit('close')
        return
      }
    }
    error.value = message
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <div>
    <h2>删除任务</h2>
    <p>确定删除「{{ task.name }}」吗？</p>
    <label v-if="targetKind(task) === 'archive'" class="delete-option">
      <input v-model="removeArchive" type="checkbox" :disabled="deleting" />
      <span class="delete-option-text">
        <strong>同时删除归档文件</strong>
        <span class="hint path" :title="displayPath(task.destination)" @copy="copyFullPath($event, task.destination)">{{ displayPath(task.destination) }}</span>
      </span>
    </label>
    <p v-if="targetKind(task) === 'local_repository'" class="hint">仓库备份版本会保留</p>
    <p v-if="removeArchive" class="hint">归档删除后无法恢复</p>
    <div v-if="error" class="alert tone-fail spaced-top">
      <svg class="ico"><use href="#i-x-circle" /></svg>
      <div>{{ error }}</div>
    </div>
    <div class="modal-actions">
      <button type="button" class="btn secondary" :disabled="deleting" @click="emit('close')">取消</button>
      <button type="button" class="btn danger-solid" :disabled="deleting" @click="confirmDelete">
        <svg class="ico sm"><use href="#i-trash" /></svg>{{ deleting ? '正在删除…' : '删除任务' }}
      </button>
    </div>
  </div>
</template>
