<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import type { Task } from '../api'
import { targetKind } from '../task-target'
import RemoteTarget from './RemoteTarget.vue'

const props = defineProps<{ task: Task; verb: string; error?: string; loginRequired?: boolean }>()
const emit = defineEmits<{ ok: [string]; close: [] }>()

const pw = ref('')
const error = ref(props.error ?? '')
const input = ref<HTMLInputElement>()
const authenticated = ref('')
const repository = computed(() => targetKind(props.task) !== 'archive')
const description = computed(() =>
  repository.value ? `请输入「${props.task.name}」的仓库口令。` : props.verb === '校验'
    ? `「${props.task.name}」的归档是加密的，校验时需要口令。`
    : `「${props.task.name}」的归档是加密的，这次备份会重新加密归档。`,
)
const hint = computed(() =>
  repository.value ? '首次备份设置仓库口令，以后备份和还原都使用同一口令。' : props.verb === '校验'
    ? '口令只在这次使用，不保存。'
    : '口令只在这次使用，不保存。备份时口令只要不为空就会拿去加密，输错了要拿错的口令才打得开归档。',
)

function submit() {
  if (!pw.value) {
    error.value = '请输入口令'
    return
  }
  emit('ok', pw.value)
}

onMounted(() => input.value?.focus())
watch(authenticated, () => input.value?.focus(), { flush: 'post' })
</script>

<template>
  <div v-if="loginRequired && authenticated !== task.destination">
    <h2>登录任务的远端仓库</h2>
    <RemoteTarget v-model="authenticated" :fixed="task.destination" />
    <div class="modal-actions">
      <button type="button" class="btn secondary" @click="emit('close')">取消</button>
    </div>
  </div>
  <div v-else>
    <h2>输入口令</h2>
    <p>{{ description }}</p>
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
      <span class="hint">{{ hint }}</span>
      <span v-if="error" class="field-error">{{ error }}</span>
    </div>
    <div class="modal-actions">
      <button type="button" class="btn secondary" @click="emit('close')">取消</button>
      <button type="button" class="btn primary" @click="submit">开始{{ props.verb }}</button>
    </div>
  </div>
</template>
