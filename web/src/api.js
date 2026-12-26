import axios from 'axios'
import { ElMessage } from 'element-plus'
import router from './router'

const http = axios.create({
  baseURL: '/api',
  timeout: 120000,
  headers: { 'X-Requested-With': 'XMLHttpRequest' },
})

http.interceptors.response.use(
  (resp) => resp.data.data,
  (err) => {
    const status = err.response?.status
    const msg = err.response?.data?.message || err.message
    if (status === 401 && router.currentRoute.value.name !== 'login') {
      router.push({ name: 'login', query: { redirect: router.currentRoute.value.fullPath } })
    } else if (!err.config?.silent) {
      ElMessage.error(msg)
    }
    return Promise.reject(new Error(msg))
  },
)

export default http

// copyText writes text to the clipboard. navigator.clipboard only exists in secure
// contexts (HTTPS or localhost); the Web UI is commonly opened over plain HTTP on a
// LAN address, so fall back to a hidden textarea + execCommand("copy").
export async function copyText(text) {
  const value = String(text ?? '')
  if (window.isSecureContext && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(value)
      return true
    } catch {
      // Permission denied or document not focused: try the legacy path below.
    }
  }
  const ta = document.createElement('textarea')
  ta.value = value
  ta.setAttribute('readonly', '')
  ta.style.position = 'fixed'
  ta.style.top = '-9999px'
  ta.style.left = '-9999px'
  ta.style.opacity = '0'
  document.body.appendChild(ta)
  const prevFocus = document.activeElement
  ta.focus()
  ta.select()
  ta.setSelectionRange(0, value.length)
  let copied = false
  try {
    copied = document.execCommand('copy')
  } catch {
    copied = false
  }
  document.body.removeChild(ta)
  if (prevFocus && typeof prevFocus.focus === 'function') prevFocus.focus()
  return copied
}

export function fmtSize(n) {
  if (n == null) return '-'
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  while (n >= 1024 && i < u.length - 1) {
    n /= 1024
    i++
  }
  return `${i ? n.toFixed(1) : n} ${u[i]}`
}

export function fmtSpeed(bps) {
  if (bps == null || Number.isNaN(bps) || bps < 0) return '-'
  const u = ['B/s', 'KB/s', 'MB/s', 'GB/s']
  let n = Number(bps)
  let i = 0
  while (n >= 1024 && i < u.length - 1) {
    n /= 1024
    i++
  }
  const digits = i === 0 ? 0 : n >= 100 ? 0 : n >= 10 ? 1 : 2
  return `${n.toFixed(digits)} ${u[i]}`
}

export function fmtTime(t) {
  // Keep the original falsy handling (null/undefined/''/0/false → '-') so callers
  // never see a changed result for unset values.
  if (!t) return '-'
  if (typeof t === 'string' && t.startsWith('0001')) return '-'
  const d = new Date(t)
  if (Number.isNaN(d.getTime())) return typeof t === 'string' ? t : '-'
  const p = (v) => String(v).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}
