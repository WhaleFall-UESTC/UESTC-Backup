<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import type { Task } from '../api'
import { targetKind } from '../task-target'

const props = defineProps<{ task: Task; verb: string; error?: string }>()
const emit = defineEmits<{ ok: [string]; close: [] }>()

const pw = ref('')
const error = ref(props.error ?? '')
const input = ref<HTMLInputElement>()
const repository = computed(() => targetKind(props.task) !== 'archive')
const label = computed(() => repository.value ? '仓库口令' : '口令')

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
    <h2>输入{{ label }}</h2>
    <p>{{ task.name }}</p>
    <div class="field">
      <input
        ref="input"
        v-model="pw"
        class="input"
        :class="{ invalid: !!error }"
        type="password"
        autocomplete="off"
        :placeholder="label"
        :aria-label="label"
        @keydown.enter="submit"
        @input="error = ''"
      />
      <span v-if="repository" class="hint">首次备份设置口令<br />后续备份和还原沿用此口令</span>
      <span v-else-if="verb === '备份'" class="hint">此口令将用于加密归档<br />还原时需要同一口令</span>
      <span v-if="error" class="field-error">{{ error }}</span>
    </div>
    <div class="modal-actions">
      <button type="button" class="btn secondary" @click="emit('close')">取消</button>
      <button type="button" class="btn primary" @click="submit">{{ '开始' + verb }}</button>
    </div>
  </div>
</template>
