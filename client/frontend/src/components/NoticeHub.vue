<script setup lang="ts">
import { computed } from 'vue'
import { notices, noticeToast, hubOpen, dismissAll } from '../store/notices'
import NoticeCard from './NoticeCard.vue'

// 最新一条浮在铃铛上面，点铃铛展开全部
const toast = computed(() => (hubOpen.value ? undefined : notices.value.find((n) => n.id === noticeToast.value)))
</script>

<template>
  <div class="hub">
    <NoticeCard v-if="toast" :notice="toast" floating />

    <div v-if="hubOpen" class="hub-panel">
      <div class="hub-panel-head">
        <strong>通知</strong>
        <button v-if="notices.length > 1" type="button" class="btn sm ghost" @click="dismissAll">全部关闭</button>
      </div>
      <div class="hub-panel-body">
        <template v-if="notices.length">
          <NoticeCard v-for="n in notices" :key="n.id" :notice="n" />
        </template>
        <p v-else class="hub-empty">没有通知</p>
      </div>
    </div>

    <button
      type="button"
      class="hub-btn"
      :class="{ has: notices.length > 0 }"
      aria-label="通知"
      :aria-expanded="hubOpen"
      @click="hubOpen = !hubOpen"
    >
      <svg class="ico"><use :href="`#i-${notices.length ? 'bell-ring' : 'bell'}`" /></svg>
      <span v-if="notices.length" class="hub-badge">{{ notices.length }}</span>
    </button>
  </div>
</template>
