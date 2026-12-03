<script setup lang="ts">
import { onMounted, onUnmounted } from 'vue'
import { modalOpen, modalWide, modalContent, modalProps, closeModal } from '../store/modal'

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && modalOpen.value) closeModal()
}

onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div v-if="modalOpen" class="modal-backdrop" @click.self="closeModal">
    <div class="modal" :class="{ wide: modalWide }" role="dialog" aria-modal="true">
      <component :is="modalContent" v-if="modalContent" v-bind="modalProps" @close="closeModal" />
    </div>
  </div>
</template>
