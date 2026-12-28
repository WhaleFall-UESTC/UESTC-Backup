import { ref } from 'vue'
import * as api from '../api'
import type { Settings, SettingsInfo } from '../api'

export const settings = ref<Settings>({
  default_algorithm: 'lz77',
  restore_conflict: 2,
  start_with_windows: false,
  minimize_to_tray: false,
})
export const settingsLoading = ref(false)
export const settingsError = ref('')

let latestRequest = 0

export async function loadSettings(): Promise<SettingsInfo> {
  const request = ++latestRequest
  settingsLoading.value = true
  settingsError.value = ''
  try {
    const info = await api.getSettings()
    if (request === latestRequest) settings.value = info.settings
    return info
  } catch (e) {
    if (request === latestRequest) settingsError.value = e instanceof Error ? e.message : String(e)
    throw e
  } finally {
    if (request === latestRequest) settingsLoading.value = false
  }
}
