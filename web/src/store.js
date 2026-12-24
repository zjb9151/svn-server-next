import { reactive, computed } from 'vue'
import http from './api'

export const session = reactive({ user: null, loaded: false })

export const isAdmin = computed(() => session.user?.role === 'admin')

// Shared layout state: breadcrumb tail set by detail pages, sidebar counters and service status.
export const ui = reactive({ crumb: '', repoCount: 0, services: [], alertCount: 0, unreadAlerts: 0, alertVersion: 0 })

export async function loadOverview() {
  try {
    const d = await http.get('/dashboard', { silent: true })
    ui.repoCount = d.repos
    ui.services = d.services
    ui.alertCount = d.alerts || 0
    ui.unreadAlerts = d.unread_alerts || 0
    return d
  } catch {
    return null
  }
}

export async function loadMe() {
  try {
    session.user = await http.get('/auth/me', { silent: true })
  } catch {
    session.user = null
  }
  session.loaded = true
  return session.user
}
