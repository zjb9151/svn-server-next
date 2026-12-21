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

export function fmtTime(t) {
  if (!t) return '-'
  if (typeof t === 'string' && t.startsWith('0001')) return '-'
  const d = new Date(t)
  if (isNaN(d)) return String(t)
  const p = (v) => String(v).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}
