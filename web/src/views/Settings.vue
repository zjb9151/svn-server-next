<template>
  <div v-if="cfg">
    <PageHead title="系统设置" sub="配置 SVN 协议、服务、证书和监控告警。" />
    <div class="panel tabs-panel">
      <el-tabs v-model="tab" class="settings-tabs">
        <el-tab-pane label="协议与服务" name="proto">
          <el-form :model="cfg" label-width="170px" :disabled="!isAdmin" style="max-width: 760px">
          <el-divider content-position="left">svn:// 协议（svnserve）</el-divider>
          <el-form-item label="启用 svn://"><el-switch v-model="cfg.svnserve.enabled" /></el-form-item>
          <el-form-item label="监听地址"><el-input v-model="cfg.svnserve.listen_host" placeholder="0.0.0.0" /></el-form-item>
          <el-form-item label="端口"><el-input-number v-model="cfg.svnserve.port" :min="1" :max="65535" /></el-form-item>

          <el-divider content-position="left">http / https 协议（Apache mod_dav_svn）</el-divider>
          <el-form-item label="启用 HTTP"><el-switch v-model="cfg.apache.http_enabled" /></el-form-item>
          <el-form-item label="HTTP 端口"><el-input-number v-model="cfg.apache.http_port" :min="1" :max="65535" /></el-form-item>
          <el-form-item label="启用 HTTPS"><el-switch v-model="cfg.apache.https_enabled" /> <span class="muted" style="margin-left: 8px">需先在证书管理中绑定证书</span></el-form-item>
          <el-form-item label="HTTPS 端口"><el-input-number v-model="cfg.apache.https_port" :min="1" :max="65535" /></el-form-item>
          <el-form-item label="HTTP 强制跳转 HTTPS"><el-switch v-model="cfg.apache.force_https" /></el-form-item>
          <el-form-item label="站点域名 (ServerName)"><el-input v-model="cfg.apache.server_name" /></el-form-item>
          <el-form-item label="访问路径前缀"><el-input v-model="cfg.apache.location_path" placeholder="/svn" /></el-form-item>
          <el-form-item label="使用内置运行环境">
            <el-switch v-model="cfg.svn.use_bundled" :disabled="!bundle" />
            <span class="muted" style="margin-left: 8px">{{ bundle ? `内置 Subversion/Apache：${bundle.version}，开启后忽略下方程序路径与模块设置` : '当前程序未内置运行环境，使用下方配置的路径' }}</span>
          </el-form-item>
          <el-form-item label="Apache 运行模式">
            <el-radio-group v-model="cfg.apache.mode">
              <el-radio value="managed">托管（由本程序启动独立 httpd 进程）</el-radio>
              <el-radio value="external">外部（生成 include 配置并调用重载命令）</el-radio>
            </el-radio-group>
          </el-form-item>
          <template v-if="!usingBundle || cfg.apache.mode === 'external'">
          <el-form-item label="httpd 可执行文件"><el-input v-model="cfg.apache.binary" /></el-form-item>
          <el-form-item label="ServerRoot"><el-input v-model="cfg.apache.server_root" /></el-form-item>
          </template>
          <template v-if="cfg.apache.mode === 'external'">
            <el-form-item label="Include 文件"><el-input v-model="cfg.apache.include_file" placeholder="/etc/apache2/conf-enabled/svn-server-next.conf" /></el-form-item>
            <el-form-item label="配置检测命令"><el-input v-model="testCmd" placeholder="apachectl -t" /></el-form-item>
            <el-form-item label="重载命令"><el-input v-model="reloadCmd" placeholder="systemctl reload apache2" /></el-form-item>
          </template>
          <el-form-item v-if="!usingBundle || cfg.apache.mode === 'external'" label="Apache 模块">
            <el-input v-model="modules" type="textarea" :rows="5" class="mono" placeholder="每行：模块名 模块文件路径" />
          </el-form-item>
          <el-divider content-position="left">访问地址</el-divider>
          <el-form-item label="对外主机名"><el-input v-model="cfg.server.public_host" placeholder="用于生成检出地址，留空则自动识别" /></el-form-item>
          <el-form-item label="SVN Realm"><el-input v-model="cfg.svn.realm" /></el-form-item>
          <el-form-item v-if="!usingBundle" label="Subversion bin 目录"><el-input v-model="cfg.svn.bin_dir" placeholder="留空使用 PATH" /></el-form-item>
          <el-divider content-position="left">仓库存储目录（修改后需重启生效）</el-divider>
          <el-form-item label="仓库存储目录"><el-input v-model="cfg.storage.repos_dir" placeholder="例如: D:\svn-repos" /></el-form-item>
          <el-form-item label="备份目录"><el-input v-model="cfg.storage.backup_dir" placeholder="例如: D:\svn-backups" /></el-form-item>
          <p class="muted" style="margin-top: 8px; font-size: 12px">仓库存储目录：所有 SVN 仓库数据的根目录。备份目录：自动备份文件的存储位置。修改后需重启服务。</p>
        </el-form>
      </el-tab-pane>

      <el-tab-pane label="钩子 / 证书 / 告警" name="misc">
        <el-form :model="cfg" label-width="170px" :disabled="!isAdmin" style="max-width: 760px">
          <el-divider content-position="left">钩子</el-divider>
          <el-form-item label="默认超时(秒)"><el-input-number v-model="cfg.hooks.default_timeout_seconds" :min="1" :max="3600" /></el-form-item>
          <el-form-item label="输出捕获上限(KB)"><el-input-number v-model="cfg.hooks.max_output_kb" :min="1" :max="10240" /></el-form-item>
          <el-form-item label="新仓库允许修改日志"><el-switch v-model="cfg.hooks.default_allow_revprop_change" /></el-form-item>
          <el-divider content-position="left">ACME 证书</el-divider>
          <el-form-item label="启用 ACME"><el-switch v-model="cfg.acme.enabled" /></el-form-item>
          <el-form-item label="账户邮箱"><el-input v-model="cfg.acme.email" /></el-form-item>
          <el-form-item label="ACME 目录地址"><el-input v-model="cfg.acme.directory_url" /></el-form-item>
          <el-form-item label="提前续期天数"><el-input-number v-model="cfg.acme.renew_before_days" :min="1" :max="60" /></el-form-item>
          <el-form-item label="到期提醒天数"><el-input-number v-model="cfg.acme.alert_before_days" :min="1" :max="90" /></el-form-item>
          <el-divider content-position="left">告警</el-divider>
          <el-form-item label="告警 Webhook"><el-input v-model="cfg.alert.webhook_url" placeholder="告警以 JSON POST 推送，留空不推送" /></el-form-item>
        </el-form>
      </el-tab-pane>

      <el-tab-pane label="日志与会话" name="log">
        <el-form :model="cfg" label-width="170px" :disabled="!isAdmin" style="max-width: 760px">
          <el-form-item label="日志等级">
            <el-select v-model="cfg.log.level"><el-option v-for="l in ['debug', 'info', 'warn', 'error']" :key="l" :value="l" /></el-select>
          </el-form-item>
          <el-form-item label="单文件大小(MB)"><el-input-number v-model="cfg.log.max_size_mb" :min="1" /></el-form-item>
          <el-form-item label="保留文件数"><el-input-number v-model="cfg.log.max_backups" :min="0" /></el-form-item>
          <el-form-item label="保留天数"><el-input-number v-model="cfg.log.max_age_days" :min="0" /></el-form-item>
          <el-form-item label="审计日志保留(天)"><el-input-number v-model="cfg.retention.audit_log_days" :min="1" /></el-form-item>
          <el-form-item label="钩子日志保留(天)"><el-input-number v-model="cfg.retention.hook_log_days" :min="1" /></el-form-item>
          <el-form-item label="默认备份保留份数"><el-input-number v-model="cfg.retention.backup_keep_default" :min="1" /></el-form-item>
          <el-form-item label="会话超时(分钟)"><el-input-number v-model="cfg.server.session_timeout_minutes" :min="5" /></el-form-item>
        </el-form>
        <el-descriptions :column="1" border size="small" title="只读配置（修改配置文件后重启生效）" style="max-width: 760px">
          <el-descriptions-item label="配置文件">{{ configFile }}</el-descriptions-item>
          <el-descriptions-item label="监听地址">{{ cfg.server.listen }}</el-descriptions-item>
          <el-descriptions-item label="数据目录">{{ cfg.storage.data_dir }}</el-descriptions-item>
          <el-descriptions-item label="仓库目录">{{ cfg.storage.repos_dir }}</el-descriptions-item>
          <el-descriptions-item label="备份目录">{{ cfg.storage.backup_dir }}</el-descriptions-item>
          <el-descriptions-item label="数据库">{{ cfg.database.driver }}</el-descriptions-item>
          <el-descriptions-item label="运行身份">{{ cfg.runtime.run_user || '(当前用户)' }}{{ cfg.runtime.run_group ? ':' + cfg.runtime.run_group : '' }}</el-descriptions-item>
          <el-descriptions-item label="日志文件">{{ cfg.log.file }}</el-descriptions-item>
        </el-descriptions>
      </el-tab-pane>

      <el-tab-pane label="服务状态" name="status" lazy>
        <div class="toolbar">
          <el-button icon="Refresh" @click="loadStatus">刷新</el-button>
          <el-button v-if="isAdmin" type="primary" @click="applyServices">重新生成配置并重载服务</el-button>
        </div>
        <el-descriptions v-if="status" :column="3" border size="small" style="margin-bottom: 12px">
          <el-descriptions-item label="主机">{{ status.hostname }}</el-descriptions-item>
          <el-descriptions-item label="系统">{{ status.os }}</el-descriptions-item>
          <el-descriptions-item label="版本">{{ status.version }} ({{ status.go }})</el-descriptions-item>
          <el-descriptions-item label="启动时间">{{ fmtTime(status.started_at) }}</el-descriptions-item>
          <el-descriptions-item label="内存">{{ status.mem_mb }} MB</el-descriptions-item>
          <el-descriptions-item label="协程">{{ status.goroutines }}</el-descriptions-item>
        </el-descriptions>
        <el-table v-if="status" :data="status.services" size="small">
          <el-table-column label="服务" prop="name" width="100" />
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <el-tag v-if="!row.enabled" type="info" size="small">未启用</el-tag>
              <el-tag v-else :type="row.running ? 'success' : 'danger'" size="small">{{ row.running ? '运行中' : '未运行' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="端口">
            <template #default="{ row }">
              <el-tag v-for="p in row.ports" :key="p.proto" :type="p.listening ? 'success' : 'danger'" size="small" style="margin-right: 6px">{{ p.proto }}:{{ p.port }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="PID" prop="pid" width="80" />
          <el-table-column label="启动时间" width="160"><template #default="{ row }">{{ fmtTime(row.started_at) }}</template></el-table-column>
          <el-table-column label="错误" prop="last_error" show-overflow-tooltip />
        </el-table>
        <h4>告警 <el-button v-if="isAdmin && alerts.length" size="small" @click="resolveAll">全部标记已处理</el-button></h4>
        <el-table :data="alerts" size="small">
          <el-table-column label="时间" width="160"><template #default="{ row }">{{ fmtTime(row.created_at) }}</template></el-table-column>
          <el-table-column label="级别" width="80"><template #default="{ row }"><el-tag size="small" :type="row.level === 'error' ? 'danger' : 'warning'">{{ row.level }}</el-tag></template></el-table-column>
          <el-table-column label="来源" prop="source" width="100" />
          <el-table-column label="内容" prop="message" />
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="系统日志" name="syslog" lazy>
        <div class="toolbar">
          <el-input v-model="logKw" placeholder="关键字过滤" clearable style="width: 220px" @change="loadLogs" />
          <el-select v-model="logLines" style="width: 120px" @change="loadLogs">
            <el-option v-for="n in [200, 500, 1000, 5000]" :key="n" :value="n" :label="`最近 ${n} 行`" />
          </el-select>
          <el-button icon="Refresh" @click="loadLogs">刷新</el-button>
        </div>
        <pre class="output mono" style="max-height: 70vh">{{ sysLogs.join('\n') || '(无日志)' }}</pre>
      </el-tab-pane>
    </el-tabs>
    </div>

    <div v-if="isAdmin && ['proto', 'misc', 'log'].includes(tab)" style="margin-top: 16px">
      <el-button type="primary" :loading="saving" @click="save">保存并应用</el-button>
      <el-button @click="load">重置</el-button>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import http, { fmtTime } from '../api'
import { isAdmin } from '../store'

const tab = ref('proto')
const cfg = ref(null)
const configFile = ref('')
const bundle = ref(null)
const usingBundle = computed(() => !!bundle.value && !!cfg.value?.svn.use_bundled)
const modules = ref('')
const testCmd = ref('')
const reloadCmd = ref('')
const saving = ref(false)
const status = ref(null)
const alerts = ref([])
const sysLogs = ref([])
const logKw = ref('')
const logLines = ref(500)

async function load() {
  const d = await http.get('/system/settings')
  cfg.value = d.config
  bundle.value = d.bundle
  configFile.value = d.config_file
  modules.value = (d.config.apache.modules || []).map((m) => `${m.name} ${m.file}`).join('\n')
  testCmd.value = (d.config.apache.test_command || []).join(' ')
  reloadCmd.value = (d.config.apache.reload_command || []).join(' ')
}
const splitCmd = (s) => s.trim().split(/\s+/).filter(Boolean)
async function save() {
  const c = cfg.value
  c.apache.modules = modules.value.split('\n').map((l) => l.trim().split(/\s+/)).filter((p) => p.length >= 2).map(([name, ...f]) => ({ name, file: f.join(' ') }))
  c.apache.test_command = splitCmd(testCmd.value)
  c.apache.reload_command = splitCmd(reloadCmd.value)
  saving.value = true
  try {
    const r = await http.put('/system/settings', c)
    if (r.applied) ElMessage.success('已保存并应用')
    else ElMessageBox.alert(`配置已保存，但服务应用失败：\n${r.error}\n\n原端口：svn ${r.previous_ports.svnserve} / http ${r.previous_ports.http} / https ${r.previous_ports.https}`, '服务应用失败', { type: 'error' })
    load()
  } finally {
    saving.value = false
  }
}
async function loadStatus() {
  ;[status.value, alerts.value] = await Promise.all([http.get('/system/status'), http.get('/alerts')])
}
async function applyServices() {
  await http.post('/system/services/apply')
  ElMessage.success('已应用')
  loadStatus()
}
async function resolveAll() {
  await http.post('/alerts/resolve', { ids: [] })
  loadStatus()
}
async function loadLogs() {
  sysLogs.value = await http.get('/system/logs', { params: { lines: logLines.value, keyword: logKw.value } })
}
watch(tab, (t) => {
  if (t === 'status') loadStatus()
  if (t === 'syslog') loadLogs()
})
onMounted(load)
</script>

<style scoped>
.tabs-panel {
  padding: 0;
  overflow: hidden;
}
.settings-tabs :deep(.el-tabs__header) {
  margin: 0;
  border-bottom: 1px solid var(--line);
  background: #fafbfc;
  padding: 0 20px;
}
.settings-tabs :deep(.el-tabs__item) {
  font-size: 13px;
  color: var(--text-2);
  height: 48px;
}
.settings-tabs :deep(.el-tabs__item.is-active) {
  color: var(--brand);
}
.settings-tabs :deep(.el-tabs__active-bar) {
  background: var(--brand);
}
.settings-tabs :deep(.el-tabs__content) {
  padding: 20px;
}
.toolbar {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 16px;
}
.spacer {
  flex: 1;
}
.output {
  background: #f5f7fa;
  border: 1px solid var(--line);
  padding: 12px;
  border-radius: var(--radius);
  font-size: 11px;
  line-height: 1.6;
  color: var(--text-2);
  overflow-x: auto;
}
.muted {
  color: var(--text-2);
  font-size: 12px;
}
</style>
