// 数字和时间怎么说，照原型的口径
export function fmtSize(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1048576) return `${(n / 1024).toFixed(1)} KB`
  if (n < 1073741824) return `${(n / 1048576).toFixed(1)} MB`
  return `${(n / 1073741824).toFixed(2)} GB`
}

export function fmtDur(seconds: number): string {
  const s = Math.max(1, Math.round(seconds))
  if (s < 60) return `${s} 秒`
  return `${Math.floor(s / 60)} 分 ${s % 60} 秒`
}

export function rel(at: number): string {
  const m = Math.round((Date.now() - at) / 60000)
  if (m < 1) return '刚刚'
  if (m < 60) return `${m} 分钟前`
  if (m < 24 * 60) return `${Math.round(m / 60)} 小时前`
  return `${Math.round(m / 60 / 24)} 天前`
}

export function baseName(p: string): string {
  return p.split(/[\\/]/).pop() ?? p
}
