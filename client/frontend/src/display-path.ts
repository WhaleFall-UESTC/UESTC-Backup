import { ref } from 'vue'

const homePath = ref('')

export function setHomePath(path: string) {
  homePath.value = path
}

export function displayPath(path: string): string {
  if (!homePath.value) return path

  const windows = /^[a-z]:[\\/]|^\\\\/i.test(homePath.value)
  const normalize = windows
    ? (value: string) => value.replaceAll('\\', '/').toLowerCase()
    : (value: string) => value
  const home = homePath.value.replace(windows ? /[\\/]+$/ : /\/+$/, '')
  if (normalize(path.slice(0, home.length)) !== normalize(home)) return path
  const suffix = path.slice(home.length)
  if (!suffix && home && !/^[a-z]:$/i.test(home)) return '~'
  const tail = normalize(suffix)
  if (!tail.startsWith('/') || tail.split('/').includes('..')) return path
  return /^\/+$/.test(tail) ? '~' : '~' + suffix
}

export function copyFullPath(event: ClipboardEvent, path: string) {
  if (!path || !event.clipboardData) return
  event.clipboardData.setData('text/plain', path)
  event.preventDefault()
}

export function displayPathError(message: string): string {
  const end = message.indexOf(': ')
  return end < 0 ? message : displayPath(message.slice(0, end)) + message.slice(end)
}
