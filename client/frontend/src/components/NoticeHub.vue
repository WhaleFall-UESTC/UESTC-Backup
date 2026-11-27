<script setup lang="ts">
import { ref } from 'vue'

// 通知铃铛，S5 接上作业事件后才有内容
const open = ref(false)
</script>

<template>
  <div class="hub">
    <div v-if="open" class="hub-panel">
      <div class="hub-panel-head"><strong>通知</strong></div>
      <div class="hub-panel-body"><p class="hub-empty">没有通知</p></div>
    </div>
    <button
      type="button"
      class="hub-btn"
      aria-label="通知"
      :aria-expanded="open"
      @click="open = !open"
    >
      <svg class="ico"><use href="#i-bell" /></svg>
    </button>
  </div>
</template>
