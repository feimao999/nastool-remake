export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  let val = bytes
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val >= 100 ? val.toFixed(0) : val >= 10 ? val.toFixed(1) : val.toFixed(2)} ${units[idx]}`
}

export function formatSpeed(bytesPerSec: number): string {
  if (!Number.isFinite(bytesPerSec) || bytesPerSec <= 0) return '0 B/s'
  return `${formatBytes(bytesPerSec)}/s`
}

export function formatETA(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0 || seconds >= 8640000) return '∞'
  if (seconds < 60) return `${Math.floor(seconds)}秒`
  const mins = Math.floor(seconds / 60)
  if (mins < 60) return `${mins}分${seconds % 60}秒`
  const hours = Math.floor(mins / 60)
  const remMins = mins % 60
  if (hours < 24) return `${hours}小时${remMins}分`
  const days = Math.floor(hours / 24)
  return `${days}天${hours % 24}小时`
}

export function formatRelativeTime(isoOrDate: string): string {
  if (!isoOrDate) return '-'
  const ts = Date.parse(isoOrDate)
  if (!Number.isFinite(ts)) return isoOrDate
  const diffSec = Math.floor((Date.now() - ts) / 1000)
  if (diffSec < 60) return '刚刚'
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)} 分钟前`
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)} 小时前`
  if (diffSec < 86400 * 30) return `${Math.floor(diffSec / 86400)} 天前`
  return new Date(ts).toLocaleDateString('zh-CN')
}

export function formatExactTime(isoOrDate: string): string {
  if (!isoOrDate) return '-'
  const ts = Date.parse(isoOrDate)
  if (!Number.isFinite(ts)) return isoOrDate
  const d = new Date(ts)
  const now = new Date()
  const hh = String(d.getHours()).padStart(2, '0')
  const mm = String(d.getMinutes()).padStart(2, '0')
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate()
  if (sameDay) {
    return `${hh}:${mm}`
  }
  const mo = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  if (d.getFullYear() === now.getFullYear()) {
    return `${mo}-${dd} ${hh}:${mm}`
  }
  return `${d.getFullYear()}-${mo}-${dd} ${hh}:${mm}`
}
