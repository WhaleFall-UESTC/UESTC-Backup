import { ref } from 'vue'

export type PageKey = 'home' | 'editor' | 'restore' | 'settings' | 'about'

// 当前页，壳和页面都从这里改，编辑页带参数时再扩
export const currentPage = ref<PageKey>('home')
