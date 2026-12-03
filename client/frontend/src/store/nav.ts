import { ref } from 'vue'

export type PageKey = 'home' | 'editor' | 'restore' | 'settings' | 'about' | 'history' | 'delete'

// 当前页，壳和页面都从这里改
export const currentPage = ref<PageKey>('home')

// 编辑页参数：editingName 为空是新建，有值是编辑这条任务；seq 让编辑页重开时重建组件、表单清空
export const editingName = ref('')
export const editorSeq = ref(0)

export function openEditor(name = '') {
  editingName.value = name
  editorSeq.value++
  currentPage.value = 'editor'
}

export const historyTaskID = ref('')

export function openTaskHistory(id: string) {
  historyTaskID.value = id
  currentPage.value = 'history'
}

export const restoreTaskID = ref('')

export function openRestoreTask(id: string) {
  restoreTaskID.value = id
  currentPage.value = 'restore'
}

export const deletingTaskID = ref('')

export function openDeleteTask(id: string) {
  deletingTaskID.value = id
  currentPage.value = 'delete'
}
