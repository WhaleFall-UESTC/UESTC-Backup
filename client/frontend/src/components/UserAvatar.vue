<script setup lang="ts">
defineProps<{ value?: string }>()
</script>

<template>
  <span class="avatar" aria-hidden="true">
    <img v-if="value?.startsWith('data:image/jpeg;base64,')" :src="value" alt="" />
    <template v-else-if="value">{{ value }}</template>
    <svg v-else class="ico" viewBox="0 0 24 24"><circle cx="12" cy="8" r="4"/><path d="M4 21v-2a6 6 0 0 1 6-6h4a6 6 0 0 1 6 6v2"/></svg>
  </span>
</template>

<style scoped>
.avatar {
  display: inline-grid;
  place-items: center;
  width: 36px;
  height: 36px;
  border-radius: 50%;
  overflow: hidden;
  font-size: 24px;
  background: var(--violet-bg);
  color: var(--violet);
  flex: none;
}
img { width: 100%; height: 100%; object-fit: cover; }
</style>
