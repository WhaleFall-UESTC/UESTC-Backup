<script setup lang="ts">
import * as api from '../api'
import { notify } from '../store/notices'

const props = defineProps<{ path: string; label: string }>()

async function open() {
  try {
    await api.openPath(props.path)
  } catch (e) {
    notify('fail', '路径打不开', e instanceof Error ? e.message : String(e))
  }
}
</script>

<template>
  <button type="button" class="path-link path" :title="path" :aria-label="`打开${label}`" @click="open">{{ path }}</button>
</template>
