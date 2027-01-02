<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { previewRetention, type VersionInfo } from '../api'
import { fmtTime } from '../format'
import { retentionPolicy } from '../task-target'

const props = defineProps<{ path: string; archive?: boolean; remote?: boolean }>()
const mode = defineModel<string>('mode', { required: true })
const amount = defineModel<number | ''>('amount', { required: true })
const policy = computed(() => retentionPolicy(mode.value, amount.value))
const versions = ref<VersionInfo[] | null>(null)
const busy = ref(false)
const error = ref('')
let request = 0

watch([() => props.path, policy], () => {
  // 用户可能在等待预览时换了仓库或保留天数。让旧请求失效，以免展示错误的待删版本
  request++
  versions.value = null
  busy.value = false
  error.value = ''
})

async function preview() {
  if (!policy.value || busy.value) return
  const id = ++request
  error.value = ''
  versions.value = null
  busy.value = true
  try {
    const result = await previewRetention(props.path, policy.value)
    if (id === request) versions.value = result
  } catch (e) {
    if (id === request) error.value = e instanceof Error ? e.message : String(e)
  } finally {
    if (id === request) busy.value = false
  }
}
</script>

<template>
  <div class="form">
    <div class="segmented" role="radiogroup" aria-label="保留策略">
      <label v-if="archive"><input type="radio" checked />覆盖</label>
      <template v-else>
        <label><input v-model="mode" type="radio" value="all" />保留全部</label>
        <label><input v-model="mode" type="radio" value="count" />最近 N 版</label>
        <label><input v-model="mode" type="radio" value="days" />最近 N 天</label>
      </template>
    </div>
    <template v-if="!archive && mode !== 'all'">
      <div class="form-row retention-amount">
        <label for="retention-amount">{{ mode === 'days' ? '保留天数' : '保留版数' }}</label>
        <div class="field">
          <div class="input-group">
            <input id="retention-amount" v-model="amount" class="input" type="number" min="1" max="2147483647"
              step="1" placeholder="请输入正整数" :aria-invalid="!policy" aria-describedby="retention-hint" />
            <button type="button" class="btn secondary" :disabled="!path || !policy || busy" @click="preview">
              {{ busy ? '正在读取…' : '预览到期版本' }}
            </button>
          </div>
          <span v-if="!policy" class="field-error" role="alert">请输入 1 到 2147483647 之间的整数</span>
          <span id="retention-hint" class="hint">{{ mode === 'days' ? '每 24 小时算一天，恰好到期的版本仍保留' : '保留版数包含本次新增的版本' }}</span>
        </div>
      </div>
      <p class="hint">完整备份成功后清理到期版本，至少保留一版<template v-if="remote"><br />远端清理需要服务端支持删除版本</template></p>
      <p v-if="!path" class="hint">请先在「目标」页选择仓库</p>
      <p v-if="error" class="field-error" role="alert">{{ error }}</p>
      <div v-if="versions" aria-live="polite">
        <p>本次备份成功后将有 {{ versions.length }} 个版本到期</p>
        <ul v-if="versions.length" class="expiry-list">
          <li v-for="v in versions" :key="v.id">
            <time :datetime="v.created_at">{{ fmtTime(Date.parse(v.created_at)) }}</time> · <code>{{ v.id }}</code>
          </li>
        </ul>
      </div>
    </template>
  </div>
</template>

<style scoped>
.retention-amount > label {
  display: flex;
  align-items: center;
  height: 40px;
  padding-top: 0;
}
.retention-amount > .field {
  margin-top: 0;
}
.expiry-list {
  max-height: 12rem;
  overflow: auto;
  padding-left: 1.25rem;
  line-height: 1.8;
  overflow-wrap: anywhere;
}
</style>
