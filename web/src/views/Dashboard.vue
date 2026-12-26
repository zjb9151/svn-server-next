<template>
  <div v-loading="!data">
    <template v-if="data">
      <div class="stats">
        <div v-for="s in stats" :key="s.label" class="panel stat">
          <div>
            <div class="stat-k">{{ s.label }}</div>
            <div class="stat-v" :style="{ color: s.color }">{{ s.value }}</div>
          </div>
          <div class="icon-tile" :class="s.icon"><el-icon><component :is="s.icon" /></el-icon></div>
        </div>
        <div class="panel stat">
          <div>
            <div class="stat-k">实时流量</div>
            <div class="traffic-speeds">
              <div class="traffic-speed up">↑ {{ fmtSpeed(speed.upload_bps) }}</div>
              <div class="traffic-speed down">↓ {{ fmtSpeed(speed.download_bps) }}</div>
            </div>
          </div>
          <div class="icon-tile" title="上下行网速">
            <svg class="traffic-icon" viewBox="0 0 24 24" aria-hidden="true">
              <path d="M8 19V6.5" />
              <path d="M4.8 9.4 8 5.8l3.2 3.6" />
              <path d="M16 5v12.5" />
              <path d="M12.8 14.6 16 18.2l3.2-3.6" />
            </svg>
          </div>
        </div>
      </div>

      <div class="panel">
        <div class="panel-title">服务状态</div>
        <el-table :data="data.services" size="small" class="svc-table" style="margin-top: 12px">
          <el-table-column label="服务" prop="name" width="90" />
          <el-table-column label="启用" width="60">
            <template #default="{ row }"><el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '是' : '否' }}</el-tag></template>
          </el-table-column>
          <el-table-column label="运行状态" width="90">
            <template #default="{ row }">
              <el-tag v-if="!row.enabled" type="info" size="small">未启用</el-tag>
              <el-tag v-else :type="row.running ? 'success' : 'danger'" size="small">{{ row.running ? '运行中' : '未运行' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="端口" min-width="200">
            <template #default="{ row }">
              <el-tag v-for="p in row.ports" :key="p.proto" :type="p.listening ? 'success' : 'danger'" size="small" style="margin-right: 6px">
                {{ p.proto }}:{{ p.port }} {{ p.listening ? '监听中' : '未监听' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="PID" prop="pid" width="80" />
          <el-table-column label="模式/版本" min-width="160">
            <template #default="{ row }">
              <span class="ver-cell" :class="{ clickable: hasUpdate(row) }" @click="hasUpdate(row) && goUpdate(row)">
                <span class="ver-text">{{ displayVer(row) }}</span>
                <el-tooltip v-if="hasUpdate(row)" :content="updateTip(row)" placement="top">
                  <span class="update-dot" />
                </el-tooltip>
              </span>
            </template>
          </el-table-column>
          <el-table-column label="最近错误" min-width="200" prop="last_error" show-overflow-tooltip />
        <el-table-column label="操作" width="180">
          <template #default="{ row }">
            <template v-if="!row.enabled">
              <span style="color: var(--text-2); font-size: 12px">服务未启用</span>
            </template>
            <template v-else-if="row.running">
              <el-button
                :loading="loading[`${row.name}-restart`]"
                type="primary"
                size="small"
                @click="controlService(row.name, 'restart')"
              >重启服务</el-button>
              <el-button
                :loading="loading[`${row.name}-stop`]"
                type="danger"
                size="small"
                @click="controlService(row.name, 'stop')"
              >停止服务</el-button>
            </template>
            <template v-else>
              <el-button
                :loading="loading[`${row.name}-start`]"
                type="success"
                size="small"
                @click="controlService(row.name, 'start')"
              >启动服务</el-button>
            </template>
          </template>
        </el-table-column>
        </el-table>
      </div>

      <div class="grid-2">
        <div class="panel">
          <div class="alert-panel-head">
            <div class="panel-title">未处理告警</div>
            <el-button link type="primary" size="small" @click="openAlerts()">
              查看全部 <span v-if="data.alerts" class="alert-count">{{ data.alerts }}</span>
            </el-button>
          </div>
          <div v-if="!data.recent_alerts.length && !data.certs_attention.length" class="empty-box" style="margin-top: 12px">暂无告警</div>
          <template v-else>
            <div v-for="a in data.recent_alerts" :key="a.id" class="alert-item clickable" @click="openAlerts(a.id)">
              <span v-if="!a.read" class="unread-dot" title="未读" />
              <span class="chip" :class="a.level === 'error' ? 'danger' : ''">{{ a.source }}</span>
              <span class="alert-msg" :title="a.message">{{ a.message }}</span>
              <span class="muted">{{ fmtTime(a.created_at) }}</span>
              <div v-if="isAdmin" class="alert-item-actions">
                <el-button v-if="!a.read" link type="primary" size="small" @click.stop="markAlertRead(a)">已读</el-button>
                <el-button v-if="!a.resolved" link type="success" size="small" @click.stop="resolveAlert(a)">已处理</el-button>
              </div>
            </div>
            <div v-for="c in data.certs_attention" :key="c.id" class="alert-item">
              <span class="chip danger">证书</span>
              <span style="margin-left: 8px; flex: 1">{{ c.name }}（{{ certStatus[c.status] }}，到期 {{ fmtTime(c.not_after) }}）</span>
            </div>
          </template>
        </div>
        <div class="panel">
          <div class="alert-panel-head">
            <div class="panel-title">最近操作</div>
            <el-button link type="primary" size="small" @click="openAudit()">
              查看全部
            </el-button>
          </div>
          <div v-if="!data.recent_audit.length" class="empty-box" style="margin-top: 12px">暂无操作记录</div>
          <template v-else>
            <div v-for="l in data.recent_audit" :key="l.id" class="audit-item">
              <span class="muted">{{ fmtTime(l.created_at) }}</span>
              <span style="margin: 0 12px">{{ l.actor }}</span>
              <span class="chip" :class="l.success ? '' : 'danger'">{{ opLabel(l) }}</span>
              <span style="margin-left: auto; color: var(--text-2); font-size: 12px">{{ l.target }}</span>
            </div>
          </template>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup>
import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { Folder, User, UserFilled, DocumentCopy, Warning, CircleCloseFilled, ArrowUp, ArrowDown } from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import http, { fmtSize, fmtSpeed, fmtTime } from '../api'
import { isAdmin, ui } from '../store'

const router = useRouter()
const data = ref(null)
const speed = ref({ upload_bps: 0, download_bps: 0 })
const certStatus = { expiring: '即将过期', expired: '已过期', error: '签发失败' }
const loading = ref({})

// Reload when alerts are read/resolved from the alert center.
watch(
  () => ui.alertVersion,
  () => load(),
)

function openAlerts(id) {
  router.push({ path: '/', query: id ? { alerts: '1', alertId: String(id) } : { alerts: '1' } }).catch(() => {})
}

function openAudit() {
  router.push('/audit').catch(() => {})
}

async function markAlertRead(a) {
  await http.post(`/alerts/${a.id}/read`, {})
  ElMessage.success('已标记为已读')
  load()
}

async function resolveAlert(a) {
  await http.post(`/alerts/${a.id}/resolve`, {})
  ElMessage.success('已标记为已处理')
  load()
}

// component update state keyed by service name (svnserve -> svn, apache -> apache)
const compByService = { svnserve: 'svn', apache: 'apache' }
function compOf(row) {
  const name = compByService[row.name]
  return (data.value?.components || []).find((c) => c.component === name)
}
function hasUpdate(row) {
  const c = compOf(row)
  return !!c?.update_available
}
function updateTip(row) {
  const c = compOf(row)
  if (!c) return ''
  return `${c.label} 发现新版本 ${c.latest_version}（当前 ${c.local_version}），点击前往系统设置在线更新`
}
function goUpdate(row) {
  const c = compOf(row)
  router.push({ path: '/settings', query: { tab: 'components', focus: c?.component || '' } })
}
function displayVer(row) {
  if (row.mode && row.version) return `${row.mode} · ${row.version}`
  return row.mode || row.version || '-'
}
function opLabel(l) {
  if (l.category === 'svn') {
    return { checkout: '检出', update: '更新', commit: '提交' }[l.action] || l.action
  }
  return `${l.category}/${l.action}`
}

const stats = computed(() => {
  const d = data.value
  return [
    { label: '仓库', value: d.repos, icon: 'Folder', color: '' },
    { label: '总仓库大小', value: fmtSize(d.repo_size_total || 0), icon: 'Coin', color: '' },
    { label: 'SVN 账号', value: d.accounts, icon: 'User', color: '#18a35c' },
    { label: '分组', value: d.groups, icon: 'UserFilled', color: '' },
    { label: '近 7 天成功备份', value: d.backups_7d, icon: 'DocumentCopy', color: '' },
    { label: '近 7 天钩子失败', value: d.hook_failures_7d, icon: 'Warning', color: d.hook_failures_7d ? '#d39b00' : '' },
    { label: '未处理告警', value: d.alerts, icon: 'CircleCloseFilled', color: d.alerts ? '#f56c6c' : '' },
    { label: '上行流量 (近3个月)', value: d.traffic?.upload_kb ? `${(d.traffic.upload_kb / 1024 / 1024).toFixed(2)} GB` : '0 MB', icon: 'ArrowUp', color: '#18a35c' },
    { label: '下行流量 (近3个月)', value: d.traffic?.download_kb ? `${(d.traffic.download_kb / 1024 / 1024).toFixed(2)} GB` : '0 MB', icon: 'ArrowDown', color: '#409eff' },
  ]
})

async function load() {
  data.value = await http.get('/dashboard')
}

async function loadSpeed() {
  try {
    speed.value = await http.get('/dashboard/traffic-speed', { silent: true })
  } catch {
    // Keep the last successful reading when a poll fails.
  }
}

async function controlService(name, action) {
  loading.value[`${name}-${action}`] = true
  try {
    const res = await http.post(`/system/services/${name}/${action}`, {})
    data.value.services = res
    ElMessage.success(`${action === 'start' ? '启动' : action === 'stop' ? '停止' : '重启'} ${name} 成功`)
  } catch (e) {
    ElMessage.error(e.response?.data?.message || '操作失败')
  } finally {
    loading.value[`${name}-${action}`] = false
  }
}
let timer
let speedTimer
onMounted(() => {
  load()
  loadSpeed()
  timer = setInterval(load, 15000)
  speedTimer = setInterval(loadSpeed, 1000)
})
onBeforeUnmount(() => {
  clearInterval(timer)
  clearInterval(speedTimer)
})
</script>

<style scoped>
.svc-table :deep(.el-table__cell) {
  padding: 10px 0;
}
.stats {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 16px;
  margin-bottom: 16px;
}
.traffic-speeds {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.traffic-speed {
  font-size: 16px;
  font-weight: 700;
  line-height: 1.25;
  white-space: nowrap;
}
.traffic-speed.up {
  color: #18a35c;
}
.traffic-speed.down {
  color: #409eff;
}
.traffic-icon {
  width: 20px;
  height: 20px;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.8;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.stat {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 22px 24px;
}
.stat-k {
  font-size: 12px;
  color: var(--text-2);
  margin-bottom: 8px;
}
.stat-v {
  font-size: 28px;
  font-weight: 700;
  color: var(--text);
}
.icon-tile {
  background: #e3f2fc;
  color: var(--brand);
}
.icon-tile.green {
  background: #e6f8ee;
  color: #18a35c;
}
.icon-tile.yellow {
  background: #fff6dc;
  color: #d39b00;
}
.grid-2 {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 16px;
}
.alert-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 0;
  border-bottom: 1px solid var(--line);
  font-size: 12px;
}
.alert-item.clickable {
  cursor: pointer;
  margin: 0 -8px;
  padding: 10px 8px;
  border-radius: 6px;
}
.alert-item.clickable:hover {
  background: #f4faff;
}
.alert-item:last-child {
  border-bottom: none;
}
.alert-panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.alert-count {
  display: inline-block;
  min-width: 16px;
  padding: 0 5px;
  margin-left: 4px;
  border-radius: 8px;
  background: #fff0f0;
  color: #d03838;
  font-size: 11px;
  line-height: 16px;
  text-align: center;
}
.unread-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #e5484d;
  flex-shrink: 0;
}
.alert-msg {
  flex: 1;
  min-width: 0;
  margin: 0 8px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.alert-item-actions {
  display: flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}
.alert-item-actions .el-button + .el-button {
  margin-left: 4px;
}
.audit-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 0;
  border-bottom: 1px solid var(--line);
  font-size: 12px;
}
.audit-item:last-child {
  border-bottom: none;
}
.ver-cell {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: 100%;
}
.ver-cell.clickable {
  cursor: pointer;
  color: var(--brand);
  font-weight: 600;
}
.ver-cell.clickable:hover .ver-text {
  text-decoration: underline;
}
.ver-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.update-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #f56c6c;
  flex-shrink: 0;
  box-shadow: 0 0 0 3px rgba(245, 108, 108, 0.18);
  animation: pulse 1.6s ease-in-out infinite;
}
@keyframes pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.45; }
}
</style>
