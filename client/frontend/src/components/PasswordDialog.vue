<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import type { Task } from '../api'
import { targetKind } from '../task-target'

const props = defineProps<{ task: Task; verb: string; error?: string; canSaveCredential?: boolean }>()
const emit = defineEmits<{ ok: [string, boolean]; close: [] }>()

const pw = ref('')
const saveCredential = ref(false)
const error = ref(props.error ?? '')
const input = ref<HTMLInputElement>()
const repository = computed(() => targetKind(props.task) !== 'archive')
const scheduled = computed(() => repository.value && !!props.task.schedule && props.verb === '备份')
const description = computed(() =>
  repository.value ? `请输入「${props.task.name}」的仓库口令。` : props.verb === '校验'
    ? `「${props.task.name}」的归档是加密的，校验时需要口令。`
    : `「${props.task.name}」的归档是加密的，这次备份会重新加密归档。`,
)
const hint = computed(() =>
  repository.value ? '首次备份时设置仓库口令，之后备份和还原都要用它。请与账号密码分开保管。' : props.verb === '校验'
    ? '口令只在这次使用，不保存。'
    : '口令只在这次使用，不保存。备份时口令只要不为空就会拿去加密，输错了要拿错的口令才打得开归档。',
)

function submit() {
  if (!pw.value) {
    error.value = '请输入口令'
    return
  }
  emit('ok', pw.value, scheduled.value && !!props.canSaveCredential && saveCredential.value)
}

onMounted(() => input.value?.focus())
</script>

<template>
  <div>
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
      <span v-if="scheduled" class="hint">备份成功后，本次运行期间可用此口令定时备份。</span>
      <label v-if="scheduled && canSaveCredential">
        <input v-model="saveCredential" type="checkbox" />
        保存到 Windows 凭据管理器，供重启后定时备份使用
      </label>
      <span v-if="error" class="field-error">{{ error }}</span>
    </div>
    <div class="modal-actions">
      <button type="button" class="btn secondary" @click="emit('close')">取消</button>
      <button type="button" class="btn primary" @click="submit">开始{{ props.verb }}</button>
    </div>
  </div>
</template>
