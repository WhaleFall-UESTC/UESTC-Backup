import { computed, shallowRef } from 'vue'
import type { manager } from '../../wailsjs/go/models'

export type Profile = manager.Profile

// 侧栏、任务编辑器和还原页共用这份账号状态。null 表示游客，登录令牌由 Go 端保管
export const account = shallowRef<{ profile: Profile; targets: string[] } | null>(null)

// 私有仓库标识与 Go 端一致，修改用户名或联系方式不会切换任务列表。
export const activeTarget = computed(() => account.value?.targets[0] ?? '')

export function clearAccount() {
  account.value = null
}
