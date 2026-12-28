<script setup lang="ts">
import { ref } from 'vue'
import * as api from '../api'
import { activeTarget } from '../store/account'
import { loadHistory } from '../store/history'
import { modalBusy } from '../store/modal'
import { notify } from '../store/notices'
import { loadTasks } from '../store/tasks'

const props = defineProps<{ count: number; target: string }>()
const emit = defineEmits<{ close: [] }>()
const error = ref('')

async function merge() {
  modalBusy.value = true
  error.value = ''
  try {
    await api.mergeGuestTasks(props.target)
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
    return
  } finally {
    modalBusy.value = false
  }

  if (props.target !== activeTarget.value) return
  emit('close')
  notify('ok', '已合并游客任务')
  await Promise.all([loadTasks(), loadHistory()]).catch((e) => {
    if (props.target === activeTarget.value) {
      notify('fail', '无法刷新任务或运行记录', e instanceof Error ? e.message : String(e))
    }
  })
}
</script>

<template>
  <div>
    <h2>合并游客任务</h2>
    <p>这台电脑有 {{ count }} 个游客任务。合并会将任务移到当前账号，保留定时设置和运行记录。</p>
    <p class="hint">丢弃会跳过本次合并，任务仍可在退出登录后使用。</p>
    <p v-if="error" class="alert tone-fail spaced-top" role="alert">{{ error }}</p>
    <div class="modal-actions">
      <button type="button" class="btn secondary" :disabled="modalBusy" @click="emit('close')">丢弃</button>
      <button type="button" class="btn primary" :disabled="modalBusy" @click="merge">{{ modalBusy ? '正在合并…' : '合并' }}</button>
    </div>
  </div>
</template>
