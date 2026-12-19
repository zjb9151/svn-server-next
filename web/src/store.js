import { reactive, computed } from 'vue'
import http from './api'

export const session = reactive({ user: null, loaded: false })

export const isAdmin = computed(() => session.user?.role === 'admin')

export async function loadMe() {
  try {
    session.user = await http.get('/auth/me', { silent: true })
  } catch {
    session.user = null
  }
  session.loaded = true
  return session.user
}
