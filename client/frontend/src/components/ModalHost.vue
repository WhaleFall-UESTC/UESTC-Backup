<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { modalOpen, modalWide, modalContent, modalProps, closeModal } from '../store/modal'

const dialog = ref<HTMLElement | null>(null)
let returnFocus: HTMLElement | null = null

watch(modalOpen, (open) => {
  if (open) {
    returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    dialog.value?.focus()
  } else {
    returnFocus?.focus()
    returnFocus = null
  }
}, { flush: 'post' })

function onKey(e: KeyboardEvent) {
  if (!dialog.value) return
  if (e.key === 'Escape') closeModal()
  if (e.key !== 'Tab') return
  const controls = Array.from(dialog.value.querySelectorAll<HTMLElement>(
    'button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), a[href]',
  )).filter((element) => element.tabIndex >= 0 && element.getClientRects().length)
  const first = controls[0]
  const last = controls[controls.length - 1]
  if (!first || !last) {
    e.preventDefault()
    return
  }
  const active = document.activeElement
  if (!controls.includes(active as HTMLElement) || active === (e.shiftKey ? first : last)) {
    e.preventDefault()
    const next = e.shiftKey ? last : first
    next.focus()
  }
}

onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div v-if="modalOpen" class="modal-backdrop" @click.self="closeModal">
    <div ref="dialog" class="modal" :class="{ wide: modalWide }" role="dialog" aria-modal="true" tabindex="-1">
      <component :is="modalContent" v-if="modalContent" v-bind="modalProps" @close="closeModal" />
    </div>
  </div>
</template>
