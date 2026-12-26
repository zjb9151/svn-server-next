<template>
  <div class="shell">
    <aside class="aside">
      <div class="brand">
        <div class="brand-icon">
          <el-icon><Folder /></el-icon>
        </div>
        <div class="brand-text">
          <div class="brand-name">SVN Server Web</div>
          <div class="brand-sub">版本管理控制台</div>
        </div>
      </div>

      <div class="nav-group">工作空间</div>
      <router-link v-for="n in workNav" :key="n.to" :to="n.to" class="nav" :class="{ active: active === n.to }">
        <el-icon><component :is="n.icon" /></el-icon>
        <span>{{ n.label }}</span>
        <span v-if="n.badge != null" class="badge">{{ n.badge }}</span>
      </router-link>

      <div class="nav-group">系统</div>
      <router-link v-for="n in sysNav" :key="n.to" :to="n.to" class="nav" :class="{ active: active === n.to }">
        <el-icon><component :is="n.icon" /></el-icon>
        <span>{{ n.label }}</span>
      </router-link>

      <div class="svc-box">
        <div v-for="item in svcItems" :key="item.key" class="svc-row">
          <span class="dot" :class="item.tone" />
          <div>
            <div class="svc-title">{{ item.title }}</div>
            <div class="svc-sub">{{ item.sub }}</div>
          </div>
        </div>
      </div>
    </aside>

    <div class="main">
      <header class="header">
        <div class="search">
          <el-icon><Search /></el-icon>
          <input v-model="q" placeholder="搜索仓库，快速开始..." @keyup.enter="doSearch" />
          <button @click="doSearch">搜索</button>
        </div>
        <div class="crumb">
          <span>工作空间</span>
          <span class="sep">/</span>
          <router-link v-if="ui.crumb" :to="sectionPath" class="cur-link">{{ section }}</router-link>
          <span v-else class="cur">{{ section }}</span>
          <template v-if="ui.crumb"><span class="sep">/</span><span class="cur">{{ ui.crumb }}</span></template>
        </div>
        <span class="spacer" />
        <button class="alert-bell" :title="ui.alertCount ? `${ui.alertCount} 条未处理告警` : '暂无未处理告警'" @click="alertOpen = true">
          <el-icon><Bell /></el-icon>
          <span v-if="ui.alertCount" class="alert-bell-badge">{{ ui.alertCount > 99 ? '99+' : ui.alertCount }}</span>
          <span v-if="ui.unreadAlerts && !ui.alertCount" class="alert-bell-dot" />
        </button>
        <span class="pill"><span class="dot ok" />私有部署</span>
        <el-tag v-if="!isAdmin" type="info" size="small" style="margin-right: 12px">只读</el-tag>
        <el-dropdown @command="onCmd">
          <span class="user">
            <span class="avatar">{{ (session.user?.username || '?')[0].toUpperCase() }}</span>
            {{ session.user?.username }} · Web 管理员
          </span>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="pw">修改密码</el-dropdown-item>
              <el-dropdown-item command="logout" divided>退出登录</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </header>
      <main class="content">
        <router-view :key="route.params.id || route.path" />
      </main>
      <footer class="footer">
        <span>SVN Server Next · 为每一次提交保驾护航</span>
        <span class="spacer" />
        <span>SUBVERSION · SELF HOSTED</span>
      </footer>
    </div>

    <el-dialog v-model="pwDlg" title="修改管理员密码" width="420px">
      <el-form :model="pw" label-width="80px">
        <el-form-item label="原密码"><el-input v-model="pw.old_password" type="password" show-password /></el-form-item>
        <el-form-item label="新密码"><el-input v-model="pw.new_password" type="password" show-password placeholder="至少 8 位" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="pwDlg = false">取消</el-button>
        <el-button type="primary" @click="savePw">保存</el-button>
      </template>
    </el-dialog>

    <AlertCenter v-model="alertOpen" :focus-id="alertFocusId" @changed="onAlertsChanged" />
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import http from '../api'
import { session, isAdmin, ui, loadOverview } from '../store'
import AlertCenter from '../components/AlertCenter.vue'

const route = useRoute()
const router = useRouter()
const q = ref('')
const alertOpen = ref(false)
const alertFocusId = ref(0)

function onAlertsChanged() {
  loadOverview()
  ui.alertVersion++
}

watch(alertOpen, (open) => {
  if (!open) alertFocusId.value = 0
})

// Allow pages (e.g. the dashboard alert panel) to open the alert center through ?alerts=1.
watch(
  () => route.query.alerts,
  (v) => {
    if (v) {
      alertFocusId.value = Number(route.query.alertId) || 0
      alertOpen.value = true
      const query = { ...route.query }
      delete query.alerts
      delete query.alertId
      router.replace({ path: route.path, query })
    }
  },
  { immediate: true },
)

const workNav = computed(() => [
  { to: '/', label: '概览', icon: 'Odometer' },
  { to: '/repos', label: '仓库管理', icon: 'Grid', badge: ui.repoCount },
  { to: '/accounts', label: 'SVN 账户', icon: 'User' },
  { to: '/backups', label: '仓库备份', icon: 'RefreshLeft' },
  { to: '/hooks', label: '钩子中心', icon: 'Connection' },
])
const sysNav = [
  { to: '/certs', label: '证书管理', icon: 'Lock' },
  { to: '/audit', label: '审计日志', icon: 'Document' },
  { to: '/settings', label: '系统设置', icon: 'Setting' },
]
const allNav = computed(() => [...workNav.value, ...sysNav])
const active = computed(() => {
  const p = route.path
  if (p.startsWith('/repos')) return '/repos'
  return p
})
const sectionPath = computed(() => active.value)
const section = computed(() => allNav.value.find((n) => n.to === active.value)?.label || route.meta.title)
watch(() => route.path, () => (ui.crumb = ''))

const svnserve = computed(() => ui.services.find((s) => s.name === 'svnserve'))
const apache = computed(() => ui.services.find((s) => s.name === 'apache'))

function serviceReady(s) {
  if (!s?.enabled || !s.running) return false
  const ports = s.ports || []
  return ports.length === 0 || ports.every((p) => p.listening)
}

function serviceItem(key, label, s, subWhenEnabled) {
  if (!ui.services.length) return { key, tone: '', title: label, sub: '状态加载中' }
  if (!s) return { key, tone: 'bad', title: `${label}异常`, sub: '未获取到状态' }
  if (!s.enabled) return { key, tone: 'off', title: `${label}未启用`, sub: `${label}已关闭` }
  const ok = serviceReady(s)
  return { key, tone: ok ? 'ok' : 'bad', title: `${label}${ok ? '已就绪' : '异常'}`, sub: subWhenEnabled(s) }
}

const svcItems = computed(() => [
  serviceItem('svn', 'SVN 服务', svnserve.value, (s) => `SVN · 端口 ${s.ports?.[0]?.port ?? '-'}`),
  serviceItem('http', 'HTTP 服务', apache.value, (s) => {
    const parts = (s.ports || []).map((p) => `${String(p.proto || 'http').toUpperCase()} · 端口 ${p.port}`)
    return parts.join(' / ') || 'HTTP · 端口 -'
  }),
])

function doSearch() {
  router.push({ path: '/repos', query: q.value ? { q: q.value } : {} })
}

let timer
onMounted(() => {
  loadOverview()
  timer = setInterval(loadOverview, 30000)
})
onBeforeUnmount(() => clearInterval(timer))

const pwDlg = ref(false)
const pw = reactive({ old_password: '', new_password: '' })
async function onCmd(c) {
  if (c === 'logout') {
    await http.post('/auth/logout').catch(() => {})
    session.user = null
    router.push('/login')
  } else {
    pw.old_password = pw.new_password = ''
    pwDlg.value = true
  }
}
async function savePw() {
  await http.post('/auth/password', pw)
  ElMessage.success('密码已修改')
  pwDlg.value = false
}
</script>

<style scoped>
.shell {
  display: flex;
  height: 100%;
}
.aside {
  width: 232px;
  flex-shrink: 0;
  background: #fff;
  border-right: 1px solid var(--line);
  display: flex;
  flex-direction: column;
  padding: 18px 12px 14px;
  box-sizing: border-box;
}
.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 0 6px 18px;
}
.brand-icon {
  width: 32px;
  height: 32px;
  border-radius: 8px;
  background: linear-gradient(135deg, #14a0e6, #0a86cf);
  display: flex;
  align-items: center;
  justify-content: center;
  color: #fff;
}
.brand-text {
  display: flex;
  flex-direction: column;
}
.brand-name {
  font-size: 18px;
  font-weight: 700;
  letter-spacing: 1px;
  white-space: nowrap;
  color: #1a1a1a;
}
.brand-sub {
  font-size: 11px;
  color: #6b7c8d;
  font-weight: 400;
}
.nav-group {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11px;
  color: #8a97a5;
  margin: 12px 6px 6px;
}
.nav-group::after {
  content: '';
  flex: 1;
  border-top: 1px solid var(--line);
}
.nav {
  display: flex;
  align-items: center;
  gap: 10px;
  height: 40px;
  padding: 0 12px;
  margin: 2px 0;
  border-radius: 10px;
  color: #34495e;
  font-size: 14px;
}
.nav:hover {
  background: #f1f6fa;
}
.nav.active {
  background: linear-gradient(180deg, #14a0e6, #0a86cf);
  color: #fff;
  font-weight: 600;
  box-shadow: 0 6px 14px rgba(10, 143, 216, 0.3);
}
.badge {
  margin-left: auto;
  font-size: 11px;
  min-width: 18px;
  text-align: center;
  padding: 1px 6px;
  border-radius: 9px;
  background: #eef2f6;
  color: var(--text-2);
}
.nav.active .badge {
  background: rgba(255, 255, 255, 0.25);
  color: #fff;
}
.svc-box {
  margin-top: auto;
  display: flex;
  flex-direction: column;
  gap: 8px;
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 10px 12px;
  background: #fafcfe;
}
.svc-row {
  display: flex;
  align-items: center;
  gap: 10px;
}
.svc-title {
  font-size: 12px;
  font-weight: 600;
}
.svc-sub {
  font-size: 11px;
  color: var(--text-2);
}
.dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  display: inline-block;
  flex-shrink: 0;
}
.dot.ok {
  background: #18b663;
  box-shadow: 0 0 0 3px rgba(24, 182, 99, 0.15);
}
.dot.off {
  background: #b7c2cc;
}
.dot.bad {
  background: #e5484d;
  box-shadow: 0 0 0 3px rgba(229, 72, 77, 0.15);
}
.main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  background: radial-gradient(1200px 400px at 60% -100px, #e3f1fb, transparent), #f4f8fb;
}
.header {
  display: flex;
  align-items: center;
  gap: 18px;
  height: 64px;
  padding: 0 28px;
  flex-shrink: 0;
}
.search {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 340px;
  height: 36px;
  padding: 0 6px 0 14px;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 18px;
  color: #8a97a5;
  box-sizing: border-box;
}
.search input {
  flex: 1;
  border: none;
  outline: none;
  font-size: 13px;
  background: transparent;
  color: var(--text);
}
.search button {
  border: 1px solid var(--line);
  background: #f7f9fb;
  border-radius: 12px;
  font-size: 11px;
  padding: 3px 10px;
  color: var(--text-2);
  cursor: pointer;
}
.crumb {
  font-size: 12px;
  color: var(--text-2);
}
.crumb .sep {
  margin: 0 6px;
  color: #c0cad4;
}
.crumb .cur,
.crumb .cur-link {
  color: var(--text);
  font-weight: 600;
}
.spacer {
  flex: 1;
}
.alert-bell {
  position: relative;
  width: 34px;
  height: 34px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--line);
  border-radius: 50%;
  background: #fff;
  color: var(--text-2);
  cursor: pointer;
  font-size: 16px;
  transition: border-color 0.15s, color 0.15s, background 0.15s;
}
.alert-bell:hover {
  color: var(--brand);
  border-color: #b9dff5;
  background: #f4faff;
}
.alert-bell-badge {
  position: absolute;
  top: -5px;
  right: -5px;
  min-width: 16px;
  height: 16px;
  padding: 0 4px;
  border-radius: 8px;
  background: #e5484d;
  color: #fff;
  font-size: 10px;
  font-weight: 700;
  line-height: 16px;
  text-align: center;
  box-shadow: 0 0 0 2px #f4f8fb;
  box-sizing: border-box;
}
.alert-bell-dot {
  position: absolute;
  top: 2px;
  right: 2px;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--brand);
}
.pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  padding: 4px 10px;
  border-radius: 12px;
  background: #fff;
  border: 1px solid var(--line);
}
.user {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  cursor: pointer;
  outline: none;
}
.avatar {
  width: 26px;
  height: 26px;
  border-radius: 50%;
  background: var(--brand-soft);
  color: var(--brand-2);
  display: flex;
  align-items: center;
  justify-content: center;
  font-weight: 700;
  font-size: 12px;
}
.content {
  flex: 1;
  overflow: auto;
  padding: 8px 32px 24px;
}
.footer {
  display: flex;
  font-size: 11px;
  color: #8a97a5;
  padding: 10px 32px;
  border-top: 1px solid var(--line);
  flex-shrink: 0;
}
</style>
