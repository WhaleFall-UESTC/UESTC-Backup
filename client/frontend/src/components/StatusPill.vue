<script setup lang="ts">
import { displayPath, displayPathError } from '../display-path'
import { computed } from 'vue'
import type { TaskRun } from '../store/tasks'

const props = defineProps<{ run?: TaskRun }>()

// 有跳过显示黄色药丸，停上去能看到是哪些文件、什么原因；失败显示原因
const pill = computed(() => {
  const r = props.run
  if (!r) return { cls: 'never', label: '还没跑过', title: '' }
  if (r.state === 'warn')
    return { cls: 'warn', label: `跳过 ${r.skips?.length ?? 0} 个`, title: (r.skips ?? []).map((s) => `${displayPath(s.path)}：${s.reason}`).join('\n') }
  if (r.state === 'fail') return { cls: 'fail', label: '上次失败', title: displayPathError(r.error ?? '') }
  if (r.state === 'cancel') return { cls: 'cancel', label: '已取消', title: '' }
  return { cls: '', label: '成功', title: '' }
})
</script>

<template>
  <span class="status" :class="pill.cls" :title="pill.title || undefined">{{ pill.label }}</span>
</template>
