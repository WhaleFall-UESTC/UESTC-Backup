import { ref } from 'vue'
import type { Component } from 'vue'

// 全局弹窗：内容是一个组件加它的 props，口令框等小弹窗都从这里开
export const modalOpen = ref(false)
export const modalBusy = ref(false)
export const modalWide = ref(false)
export const modalContent = ref<Component | null>(null)
export const modalProps = ref<Record<string, unknown>>({})

export function openModal(content: Component, props: Record<string, unknown> = {}, wide = false) {
  modalContent.value = content
  modalProps.value = props
  modalWide.value = wide
  modalOpen.value = true
}

export function closeModal() {
  if (modalBusy.value) return
  modalOpen.value = false
  modalWide.value = false
  modalContent.value = null
  modalProps.value = {}
}
