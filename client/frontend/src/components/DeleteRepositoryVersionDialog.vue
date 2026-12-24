<script setup lang="ts">
import { ref } from 'vue'
import { deleteRepositoryVersion } from '../api'
import { modalBusy } from '../store/modal'

const props = defineProps<{
  path: string
  id: string
  createdAt: string
  initialPassword: string
  onDeleted: (warning: string) => Promise<void>
}>()
const emit = defineEmits<{ close: [] }>()

const password = ref(props.initialPassword)
const error = ref('')

async function confirmDelete() {
  if (modalBusy.value || !password.value) return
  modalBusy.value = true
  error.value = ''
  try {
    const result = await deleteRepositoryVersion(props.path, props.id, password.value)
    await props.onDeleted(result.warning ?? '')
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
    return
  } finally {
    modalBusy.value = false
  }
  emit('close')
}
</script>

<template>
  <form autocomplete="off" @submit.prevent="confirmDelete">
    <h2>删除备份版本</h2>
    <p>所选版本删除后无法还原。</p>
    <p style="overflow-wrap: anywhere">{{ path }}</p>
    <p><time :datetime="createdAt">{{ new Date(createdAt).toLocaleString() }}</time> · {{ id }}</p>
    <label class="field">
      <span>仓库口令</span>
      <input v-model="password" class="input" type="password" :disabled="modalBusy" required />
    </label>
    <p v-if="error" class="field-error" role="alert">{{ error }}</p>
    <div class="modal-actions">
      <button type="button" class="btn secondary" :disabled="modalBusy" @click="emit('close')">取消</button>
      <button type="submit" class="btn danger-solid" :disabled="modalBusy || !password">
        <svg class="ico sm"><use href="#i-trash" /></svg>{{ modalBusy ? '正在删除…' : '删除版本' }}
      </button>
    </div>
  </form>
</template>
