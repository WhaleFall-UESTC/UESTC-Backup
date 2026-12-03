import { ref } from 'vue'

export type NoticeKind = 'ok' | 'warn' | 'fail' | 'cancel'

export interface Notice {
  id: number
  kind: NoticeKind
  title: string
  text?: string
  skips?: { path: string; reason: string }[]
}

export const notices = ref<Notice[]>([])
export const noticeToast = ref(0)
export const hubOpen = ref(false)

let seq = 0

export function notify(kind: NoticeKind, title: string, text?: string, skips?: Notice['skips']) {
  notices.value.unshift({ id: ++seq, kind, title, text, skips })
  noticeToast.value = seq
}

// 浮着的那条关掉只是收起来，面板里还在；面板里关掉才算读过
export function dismissToast() {
  noticeToast.value = 0
}

export function dismiss(id: number) {
  notices.value = notices.value.filter((n) => n.id !== id)
  if (noticeToast.value === id) noticeToast.value = 0
}

export function dismissAll() {
  notices.value = []
  noticeToast.value = 0
}
