import { ref } from 'vue'

export type PageKey = 'home' | 'editor' | 'restore' | 'settings' | 'about' | 'history'

// 当前页，壳和页面都从这里改；history 带当前查看的任务
export const currentPage = ref<PageKey>('home')
export const historyTaskID = ref('')

export function openTaskHistory(id: string) {
  historyTaskID.value = id
  currentPage.value = 'history'
}
