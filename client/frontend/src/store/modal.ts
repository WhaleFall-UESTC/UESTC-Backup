import { ref } from 'vue'
import type { Component } from 'vue'

// 全局弹窗：内容是一个组件，口令框等小弹窗都从这里开
export const modalOpen = ref(false)
export const modalContent = ref<Component | null>(null)

export function openModal(content: Component) {
  modalContent.value = content
  modalOpen.value = true
}

export function closeModal() {
  modalOpen.value = false
  modalContent.value = null
}
