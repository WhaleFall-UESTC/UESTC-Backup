<script setup lang="ts">
import { onMounted, ref } from 'vue'
import type { Task } from '../api'

const props = defineProps<{ task: Task; verb: string }>()
const emit = defineEmits<{ ok: [string]; close: [] }>()

const pw = ref('')
const error = ref('')
const input = ref<HTMLInputElement>()

function submit() {
  if (!pw.value) {
    error.value = '请输入口令'
    return
  }
  emit('ok', pw.value)
}

onMounted(() => input.value?.focus())
</script>

<template>
  <div>
    <h2>输入口令</h2>
    <p>「{{ props.task.name }}」的归档是加密的，{{ props.verb === '备份' ? '这次备份会重新加密归档。' : '校验要读一遍归档。' }}</p>
    <div class="field">
      <input
        ref="input"
        v-model="pw"
        class="input"
        :class="{ invalid: !!error }"
        type="password"
        autocomplete="off"
        placeholder="口令"
        aria-label="口令"
        @keydown.enter="submit"
        @input="error = ''"
      />
      <span class="hint">口令只在这次使用，不保存。备份时口令只要不为空就会拿去加密，输错了要拿错的口令才打得开归档。</span>
      <span v-if="error" class="field-error">{{ error }}</span>
    </div>
    <div class="modal-actions">
      <button type="button" class="btn secondary" @click="emit('close')">取消</button>
      <button type="button" class="btn primary" @click="submit">开始{{ props.verb }}</button>
    </div>
  </div>
</template>
