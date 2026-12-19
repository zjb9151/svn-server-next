import { createRouter, createWebHistory } from 'vue-router'
import { session, loadMe } from './store'

const routes = [
  { path: '/login', name: 'login', component: () => import('./views/Login.vue'), meta: { public: true } },
  { path: '/self-password', name: 'self-password', component: () => import('./views/SelfPassword.vue'), meta: { public: true } },
  {
    path: '/',
    component: () => import('./views/Layout.vue'),
    children: [
      { path: '', name: 'dashboard', component: () => import('./views/Dashboard.vue'), meta: { title: '仪表盘' } },
      { path: 'repos', name: 'repos', component: () => import('./views/Repos.vue'), meta: { title: '仓库管理' } },
      { path: 'repos/:id/:tab?', name: 'repo', component: () => import('./views/RepoDetail.vue'), meta: { title: '仓库详情' } },
      { path: 'accounts', name: 'accounts', component: () => import('./views/Accounts.vue'), meta: { title: '账号与分组' } },
      { path: 'hooks', name: 'hooks', component: () => import('./views/Hooks.vue'), meta: { title: '钩子中心' } },
      { path: 'backups', name: 'backups', component: () => import('./views/Backups.vue'), meta: { title: '备份管理' } },
      { path: 'certs', name: 'certs', component: () => import('./views/Certs.vue'), meta: { title: '证书管理' } },
      { path: 'audit', name: 'audit', component: () => import('./views/Audit.vue'), meta: { title: '审计日志' } },
      { path: 'settings', name: 'settings', component: () => import('./views/Settings.vue'), meta: { title: '系统设置' } },
    ],
  },
  { path: '/:any(.*)', redirect: '/' },
]

const router = createRouter({ history: createWebHistory(), routes })

router.beforeEach(async (to) => {
  if (to.meta.public) return true
  if (!session.loaded || !session.user) await loadMe()
  if (!session.user) return { name: 'login', query: { redirect: to.fullPath } }
  return true
})

router.afterEach((to) => {
  document.title = (to.meta.title ? to.meta.title + ' - ' : '') + 'SVN Server Next'
})

export default router
