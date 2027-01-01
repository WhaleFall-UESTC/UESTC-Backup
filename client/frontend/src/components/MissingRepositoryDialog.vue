<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue'
import { displayPath } from '../display-path'

defineProps<{ destination: string }>()
const emit = defineEmits<{ close: []; confirm: [] }>()
const cancel = ref<HTMLButtonElement>()

onMounted(async () => {
  await nextTick()
  cancel.value?.focus()
})
</script>

<template>
  <div>
    <h2>找不到本地备份仓库</h2>
    <p class="path">{{ displayPath(destination) }}</p>
    <p>请检查磁盘连接和文件夹位置</p>
    <p>如果原仓库已删除，旧版本也会丢失</p>
    <p>新仓库将从本次备份开始</p>
    <div class="modal-actions">
      <button ref="cancel" type="button" class="btn secondary" @click="emit('close')">取消</button>
      <button type="button" class="btn primary" @click="emit('confirm')">新建仓库并备份</button>
    </div>
  </div>
</template>
