<script setup lang="ts">
import { computed, ref } from 'vue'
import * as api from '../api'
import { currentPage, deletingTaskID } from '../store/nav'
import { tasks } from '../store/tasks'
import { notify } from '../store/notices'

const task = computed(() => tasks.value.find((t) => t.id === deletingTaskID.value))
const deleting = ref(false)
const error = ref('')

async function confirmDelete() {
  const t = task.value
  if (!t || deleting.value) return
  deleting.value = true
  error.value = ''
  try {
    await api.deleteTask(t.name)
    tasks.value = tasks.value.filter((item) => item.id !== t.id)
    notify('cancel', '已删除任务', `「${t.name}」已删除，归档文件还在。`)
    currentPage.value = 'home'
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <section class="page narrow">
    <template v-if="task">
      <h2 class="page-title">删除任务：{{ task.name }}</h2>
      <div class="delete-body">
        <p>只会删除任务，归档文件不会被删除。</p>
        <p class="hint path" :title="task.destination">归档留着：{{ task.destination }}</p>
      </div>
      <div v-if="error" class="alert tone-fail spaced-top">
        <svg class="ico"><use href="#i-x-circle" /></svg>
        <div>{{ error }}</div>
      </div>
      <div class="form-actions end spaced-top">
        <button type="button" class="btn secondary" @click="currentPage = 'home'">取消</button>
        <button type="button" class="btn danger-solid" :disabled="deleting" @click="confirmDelete">
          <svg class="ico sm"><use href="#i-trash" /></svg>{{ deleting ? '正在删除…' : '删除任务' }}
        </button>
      </div>
    </template>
    <div v-else class="card no-matches">找不到这个任务，可能已经被删除。</div>
  </section>
</template>
