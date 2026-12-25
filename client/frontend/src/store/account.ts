import { shallowRef } from 'vue'
import type { manager } from '../../wailsjs/go/models'

export type Profile = manager.Profile

export const account = shallowRef<{ profile: Profile; targets: string[] } | null>(null)

export function clearAccount() {
  account.value = null
}
