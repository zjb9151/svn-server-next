<template>
  <div v-if="cfg">
    <div class="page-head">
      <div>
        <div class="eyebrow">系统管理</div>
        <h1>系统设置</h1>
        <div class="sub">配置 SVN 协议、服务、运行组件、证书和系统日志。</div>
      </div>
    </div>

    <div class="panel tabs-panel">
      <el-tabs v-model="tab" class="settings-tabs">
        <el-tab-pane label="协议与服务" name="proto">
          <el-form :model="cfg" label-width="170px" :disabled="!isAdmin" style="max-width: 760px">
          <el-divider content-position="left">全局设置</el-divider>
          <el-form-item label="监听地址">
            <el-input v-model="cfg.network.listen_host" placeholder="0.0.0.0" />
            <span class="muted" style="display: block; margin-top: 4px">
              svn:// 与 http(s):// 共用此绑定地址：<b>0.0.0.0</b> 监听全部网卡（默认），
              <b>127.0.0.1</b> 仅本机可访问。
            </span>
          </el-form-item>
          <el-form-item label="站点域名">
            <el-input v-model="cfg.apache.server_name" placeholder="例如 svn.example.com，留空使用 localhost" />
            <span class="muted" style="display: block; margin-top: 4px">svn:// 与 http(s):// 共用此域名：同时用于 Apache ServerName、检出地址和 SVN 认证域（Realm）；留空或 localhost 时检出地址自动取当前访问地址</span>
          </el-form-item>

          <el-divider content-position="left">svn:// 协议（svnserve）</el-divider>
          <el-form-item label="启用 svn://"><el-switch v-model="cfg.svnserve.enabled" /></el-form-item>
          <el-form-item label="端口"><el-input-number v-model="cfg.svnserve.port" :min="1" :max="65535" /></el-form-item>

          <el-divider content-position="left">http(s):// 协议（Apache mod_dav_svn）</el-divider>
          <el-form-item label="启用 HTTP"><el-switch v-model="cfg.apache.http_enabled" /></el-form-item>
          <el-form-item label="HTTP 端口"><el-input-number v-model="cfg.apache.http_port" :min="1" :max="65535" /></el-form-item>
          <el-form-item label="启用 HTTPS"><el-switch v-model="cfg.apache.https_enabled" /></el-form-item>
          <template v-if="cfg.apache.https_enabled">
            <el-form-item label="SSL 证书" required>
              <el-select v-model="cfg.apache.ssl_cert_id" placeholder="选择证书" clearable>
                <el-option v-for="cert in certs" :key="cert.id" :label="`${cert.name || cert.domains} (${cert.status})`" :value="cert.id" />
              </el-select>
              <span class="muted" style="display: block; margin-top: 4px">需先在证书管理中创建并绑定证书</span>
            </el-form-item>
            <el-form-item label="支持协议版本">
              <el-checkbox-group v-model="cfg.apache.ssl_protocols">
                <el-checkbox label="TLS 1.3" value="TLSv1.3" />
                <el-checkbox label="TLS 1.2" value="TLSv1.2" />
                <el-checkbox label="TLS 1.1" value="TLSv1.1" />
                <el-checkbox label="TLS 1.0" value="TLSv1.0" />
              </el-checkbox-group>
            </el-form-item>
            <el-form-item label="加密算法">
              <el-input v-model="cfg.apache.ssl_ciphers" type="textarea" :rows="3" placeholder="OpenSSL 格式的加密套件列表，留空使用系统默认" />
            </el-form-item>
          </template>
          <el-form-item label="HTTPS 端口"><el-input-number v-model="cfg.apache.https_port" :min="1" :max="65535" /></el-form-item>
          <el-form-item label="HTTP 强制跳转 HTTPS"><el-switch v-model="cfg.apache.force_https" /></el-form-item>
          <el-form-item label="访问路径前缀"><el-input v-model="cfg.apache.location_path" placeholder="/svn" /></el-form-item>
          <el-form-item label="Apache 运行模式">
            <el-radio-group v-model="cfg.apache.mode">
              <el-radio value="managed">托管（由本程序启动独立 httpd 进程）</el-radio>
              <el-radio value="external">外部（生成 include 配置并调用重载命令）</el-radio>
            </el-radio-group>
            <span class="muted" style="display: block; margin-top: 4px">组件路径与在线安装请前往「运行组件」页签</span>
          </el-form-item>
          <template v-if="cfg.apache.mode === 'external'">
            <el-form-item label="httpd 可执行文件"><el-input v-model="cfg.apache.binary" /></el-form-item>
            <el-form-item label="Include 文件"><el-input v-model="cfg.apache.include_file" placeholder="/etc/apache2/conf-enabled/svn-server-next.conf" /></el-form-item>
            <el-form-item label="配置检测命令"><el-input v-model="testCmd" placeholder="apachectl -t" /></el-form-item>
            <el-form-item label="重载命令"><el-input v-model="reloadCmd" placeholder="systemctl reload apache2" /></el-form-item>
          </template>
          <el-divider content-position="left">仓库存储目录（修改后需重启生效）</el-divider>
          <el-form-item label="仓库存储目录"><el-input v-model="cfg.storage.repos_dir" placeholder="例如: D:\svn-repos" /></el-form-item>
          <el-form-item label="备份目录"><el-input v-model="cfg.storage.backup_dir" placeholder="例如: D:\svn-backups" /></el-form-item>
          <p class="muted" style="margin-top: 8px; font-size: 12px">仓库存储目录：所有 SVN 仓库数据的根目录。修改后需重启服务。默认本地备份目录可在此填写；多个备份路径及默认路径请到「仓库备份」页设置，保存后立即生效。</p>
        </el-form>
      </el-tab-pane>

      <el-tab-pane label="运行组件" name="components">
        <el-alert type="info" :closable="false" show-icon style="margin-bottom: 16px">
          <template #title>本程序不内置 Subversion 与 Apache 组件</template>
          <div style="font-size: 12px; line-height: 1.7">
            请在下方指定本地已安装的组件路径（Subversion 为包含 svnadmin/svnserve 的 bin 目录，Apache 为安装根目录），
            也可点击「在线安装」自动下载并安装到该目录；检测到新版时可点击「在线更新」升级到最新版本，
            不再需要时可点击「卸载」删除已安装的程序文件（仓库数据与配置保留）。
          </div>
          <div v-if="isLinux" style="font-size: 12px; line-height: 1.7; margin-top: 6px">
            Linux 上的在线安装会把组件<b>独立安装到上面填写的目录</b>：程序从软件源下载安装包并解包到该目录，
            不写入 /usr、/etc，也不需要 root 权限；留空时安装到 <span class="mono">数据目录/runtime/&lt;组件&gt;</span>。
            目标目录必须可写，且不能位于 /usr、/etc、/bin、/lib、/var 等系统目录（这类路径会自动改用上面的默认目录）。
          </div>
        </el-alert>

        <div class="toolbar">
          <el-button icon="Refresh" :loading="checking" @click="checkUpdates">检查最新版本</el-button>
          <span class="muted" v-if="lastChecked">上次检查：{{ fmtTime(lastChecked) }}</span>
        </div>

        <div v-for="c in components" :id="'comp-' + c.component" :key="c.component" class="comp-card">
          <div class="comp-head">
            <div class="comp-title">
              <span class="comp-name">{{ c.label }}</span>
              <el-tag v-if="c.installed" type="success" size="small">已安装 {{ c.local_version }}</el-tag>
              <el-tag v-else type="danger" size="small">未安装</el-tag>
              <el-tag v-if="c.update_available" type="warning" size="small">发现新版 {{ c.latest_version }}</el-tag>
              <el-tag v-else-if="c.installed && c.latest_version" type="info" size="small">已是最新</el-tag>
            </div>
            <div class="comp-actions">
              <el-button size="small" :loading="checking" @click="checkUpdates">重新检测</el-button>
	              <el-button
                v-if="!c.installed"
                size="small"
                type="primary"
                :loading="busy[c.component] || !!c.task?.running"
                :disabled="!isAdmin"
                @click="startTask(c, 'install')"
              >在线安装</el-button>
              <el-button
                v-else-if="c.update_available"
                size="small"
                type="warning"
                :loading="busy[c.component] || !!c.task?.running"
                :disabled="!isAdmin"
                @click="startTask(c, 'update')"
              >在线更新到 {{ c.latest_version }}</el-button>
              <el-popconfirm
                v-if="c.installed && c.uninstallable"
                width="300"
                :title="`确定卸载 ${c.label}？将停止相关服务并删除已安装的程序文件，仓库数据不受影响。`"
                confirm-button-text="卸载"
                cancel-button-text="取消"
                @confirm="startTask(c, 'uninstall')"
              >
                <template #reference>
                  <el-button
                    size="small"
                    type="danger"
                    plain
                    :loading="busy[c.component] || !!c.task?.running"
                    :disabled="!isAdmin"
                  >卸载</el-button>
                </template>
              </el-popconfirm>
            </div>
          </div>

          <el-form label-width="130px" size="small" style="margin-top: 12px">
            <el-form-item :label="c.component === 'svn' ? 'Subversion 目录' : 'Apache 根目录'">
              <el-input
                :model-value="pathOf(c.component)"
                :disabled="!isAdmin"
                :placeholder="c.component === 'svn'
                  ? (isLinux ? '例如: /opt/svn-server/svn（留空则用数据目录/runtime/svn）' : '例如: D:\\svn-server-next\\data\\runtime\\svn')
                  : (isLinux ? '例如: /opt/svn-server/apache（留空则用数据目录/runtime/apache）' : '例如: D:\\svn-server-next\\data\\runtime\\apache')"
                clearable
                @update:model-value="setPath(c.component, $event)"
              />
              <span class="muted" style="display: block; margin-top: 4px">
                {{ c.component === 'svn'
                  ? '填写包含 svnadmin、svnserve、svnlook 等可执行文件的目录，也可直接粘贴可执行文件路径（自动识别目录）。留空使用 PATH。'
                  : '填写 Apache 安装根目录（包含 bin、modules 子目录），也可直接粘贴 httpd 可执行文件路径（自动识别根目录）。' }}
              </span>
              <span v-if="isLinux" class="muted" style="display: block; margin-top: 2px">
                在线安装会把组件解包到这个目录（不需要 root）；留空时安装到数据目录下的 runtime 子目录。
              </span>
            </el-form-item>
            <el-form-item v-if="c.component === 'apache' && cfg.apache.binary" label="httpd 程序">
              <span class="mono" style="font-size: 12px">{{ cfg.apache.binary }}</span>
            </el-form-item>
            <el-form-item v-if="c.component === 'apache'" label="Apache 模块">
              <span class="muted" style="font-size: 12px">已自动检测 {{ (cfg.apache.modules || []).length }} 个模块</span>
            </el-form-item>
          </el-form>

          <div class="comp-meta">
            <span>安装路径：<span class="mono">{{ c.path || '-' }}</span></span>
            <span v-if="c.local_version">本地版本：<b>{{ c.local_version }}</b></span>
            <span v-if="c.latest_version">最新版本：<b>{{ c.latest_version }}</b></span>
            <span v-if="c.download_size">安装包：{{ fmtSize(c.download_size) }}</span>
            <span v-if="c.installed && !c.uninstallable" class="muted">该组件来自系统 PATH 或外部部署，不受本程序管理，无法在线卸载</span>
          </div>
          <div v-if="c.local_error" class="comp-err">本地检测：{{ c.local_error }}</div>
          <div v-if="c.check_error" class="comp-err">在线检测：{{ c.check_error }}</div>

          <div v-if="c.task" class="comp-task">
            <el-progress
              :percentage="c.task.percent || 0"
              :status="c.task.phase === 'error' ? 'exception' : c.task.phase === 'done' ? 'success' : undefined"
              :stroke-width="10"
            />
            <div class="task-msg" :class="{ err: c.task.phase === 'error' }">{{ c.task.message }}</div>
          </div>
        </div>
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
          <el-descriptions-item label="Web 管理监听">{{ cfg.server.listen }}</el-descriptions-item>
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
        <div v-if="autostart" class="autostart-box">
          <div class="autostart-main">
            <div class="autostart-title">
              <span>开机自启</span>
              <el-tag :type="autostart.enabled ? 'success' : 'info'" size="small">{{ autostart.enabled ? '已开启' : '未开启' }}</el-tag>
            </div>
            <div class="muted">
              {{ autostart.supported
                ? `将 ${autostart.name}（Web 管理服务）注册为${autostart.mechanism}，${autostart.detail}`
                : `当前系统不支持设置开机自启：${autostart.detail}` }}
            </div>
            <div v-if="autostart.supported" class="muted" style="margin-top: 2px">
              位置：<span class="mono">{{ autostart.location }}</span>
            </div>
            <div v-if="autostart.error" class="autostart-err">{{ autostart.error }}</div>
          </div>
          <el-switch
            :model-value="autostart.enabled"
            :loading="autostartBusy"
            :disabled="!isAdmin || !autostart.supported"
            active-text="开启"
            inactive-text="关闭"
            @change="toggleAutostart"
          />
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
        <h4 style="display: flex; align-items: center; gap: 8px">
          未处理告警
          <el-tag v-if="alerts.length" size="small" type="danger" round>{{ alerts.length }}</el-tag>
          <span class="spacer" />
          <template v-if="isAdmin && alerts.length">
            <el-button size="small" @click="readAll">全部标记已读</el-button>
            <el-button size="small" type="primary" @click="resolveAll">全部标记已处理</el-button>
          </template>
        </h4>
        <el-table :data="alerts" size="small" empty-text="暂无未处理告警" @row-click="openAlertDetail" row-class-name="alert-click-row">
          <el-table-column label="时间" width="150"><template #default="{ row }">{{ fmtTime(row.created_at) }}</template></el-table-column>
          <el-table-column label="级别" width="76"><template #default="{ row }"><el-tag size="small" :type="row.level === 'error' ? 'danger' : 'warning'">{{ row.level === 'error' ? '错误' : '警告' }}</el-tag></template></el-table-column>
          <el-table-column label="来源" prop="source" width="96" />
          <el-table-column label="内容" prop="message" show-overflow-tooltip />
          <el-table-column label="读取状态" width="80">
            <template #default="{ row }">
              <span v-if="row.read" class="chip">已读</span>
              <span v-else class="chip brand">未读</span>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="150">
            <template #default="{ row }">
              <el-button link type="primary" size="small" @click.stop="openAlertDetail(row)">查看</el-button>
              <el-button v-if="isAdmin && !row.read" link type="primary" size="small" @click.stop="markAlertRead(row)">已读</el-button>
              <el-button v-if="isAdmin" link type="success" size="small" @click.stop="resolveAlert(row)">已处理</el-button>
            </template>
          </el-table-column>
        </el-table>
        <el-dialog v-model="alertDlg" title="告警详情" width="600px" append-to-body>
          <template v-if="alertDetail">
            <el-descriptions :column="2" border size="small">
              <el-descriptions-item label="级别">
                <el-tag size="small" :type="alertDetail.level === 'error' ? 'danger' : 'warning'">{{ alertDetail.level === 'error' ? '错误' : '警告' }}</el-tag>
              </el-descriptions-item>
              <el-descriptions-item label="来源">{{ alertDetail.source || '-' }}</el-descriptions-item>
              <el-descriptions-item label="发生时间">{{ fmtTime(alertDetail.created_at) }}</el-descriptions-item>
              <el-descriptions-item label="读取状态">
                <span class="chip" :class="alertDetail.read ? '' : 'brand'">{{ alertDetail.read ? '已读' : '未读' }}</span>
              </el-descriptions-item>
              <el-descriptions-item label="已读时间">{{ fmtTime(alertDetail.read_at) }}</el-descriptions-item>
              <el-descriptions-item label="处理时间">{{ fmtTime(alertDetail.resolved_at) }}</el-descriptions-item>
              <el-descriptions-item label="处理人" :span="2">{{ alertDetail.resolved_by || '-' }}</el-descriptions-item>
            </el-descriptions>
            <pre class="output" style="margin-top: 12px">{{ alertDetail.message }}</pre>
          </template>
          <template #footer>
            <el-button @click="alertDlg = false">关闭</el-button>
            <el-button v-if="isAdmin && alertDetail && !alertDetail.read" @click="markAlertRead(alertDetail)">标记已读</el-button>
            <el-button v-if="isAdmin && alertDetail" type="primary" @click="resolveAlert(alertDetail)">标记已处理</el-button>
          </template>
        </el-dialog>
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

    <div v-if="isAdmin && ['proto', 'log', 'components'].includes(tab)" style="margin-top: 16px">
      <el-button type="primary" :loading="saving" @click="save">保存并应用</el-button>
      <el-button @click="load">重置</el-button>
    </div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import http, { fmtTime, fmtSize } from '../api'
import { isAdmin } from '../store'

const route = useRoute()
const tab = ref('proto')
const cfg = ref(null)
const configFile = ref('')
const modules = ref('')
const testCmd = ref('')
const reloadCmd = ref('')
const saving = ref(false)
const status = ref(null)
const alerts = ref([])
const alertDlg = ref(false)
const alertDetail = ref(null)
const autostart = ref(null)
const autostartBusy = ref(false)
const sysLogs = ref([])
const logKw = ref('')
const logLines = ref(500)
const certs = ref([])

const components = ref([])
const busy = ref({})
const checking = ref(false)
const lastChecked = ref(null)
const serverOS = ref('')
const isLinux = computed(() => serverOS.value && serverOS.value !== 'windows')
let pollTimer = null

// pathOf binds the path field of a component to the matching configuration entry.
function pathOf(name) {
  if (!cfg.value) return ''
  if (name === 'svn') return cfg.value.svn.bin_dir
  return cfg.value.apache.server_root
}
function setPath(name, value) {
  if (!cfg.value) return
  if (name === 'svn') cfg.value.svn.bin_dir = value
  else cfg.value.apache.server_root = value
}

async function load() {
  const d = await http.get('/system/settings')
  cfg.value = d.config
  configFile.value = d.config_file
  serverOS.value = d.os || ''
  modules.value = (d.config.apache.modules || []).map((m) => `${m.name} ${m.file}`).join('\n')
  testCmd.value = (d.config.apache.test_command || []).join(' ')
  reloadCmd.value = (d.config.apache.reload_command || []).join(' ')
  components.value = d.components || []

  // Load certificates for HTTPS selection
  try {
    certs.value = await http.get('/certs')
  } catch (e) {
    certs.value = []
  }
}

async function loadComponents() {
  components.value = await http.get('/system/components')
  const running = components.value.some((c) => c.task && c.task.running)
  if (running) startPoll()
  else stopPoll()
  const checked = components.value.map((c) => c.latest_version).filter(Boolean)
  if (checked.length) lastChecked.value = new Date()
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
    await load()
    await loadComponents()
  } finally {
    saving.value = false
  }
}

async function checkUpdates() {
  checking.value = true
  try {
    await http.post('/system/components/refresh', { svn_path: pathOf('svn') || '', apache_path: pathOf('apache') || '' })
    await load()
    await loadComponents()
    const updates = components.value.filter((c) => c.update_available)
    if (updates.length) ElMessage.success(`发现 ${updates.length} 个组件有新版本`)
    else ElMessage.success('已是最新版本')
  } finally {
    checking.value = false
  }
}

async function startTask(comp, action) {
  busy.value[comp.component] = true
  try {
    const body = action === 'uninstall' ? { action } : { action, path: pathOf(comp.component) || '' }
    await http.post(`/system/components/${comp.component}/install`, body)
    const msg = {
      install: `开始在线安装 ${comp.label}`,
      update: `开始在线更新 ${comp.label}`,
      uninstall: `开始卸载 ${comp.label}`,
    }
    ElMessage.info(msg[action])
    startPoll()
  } finally {
    busy.value[comp.component] = false
  }
}

function startPoll() {
  if (pollTimer) return
  pollTimer = setInterval(async () => {
    try {
      const list = await http.get('/system/components')
      components.value = list
      const running = list.some((c) => c.task && c.task.running)
      if (!running) {
        stopPoll()
        const failed = list.find((c) => c.task && c.task.phase === 'error')
        if (failed) ElMessage.error(`${failed.label}: ${failed.task.error || failed.task.message}`)
        else {
          const done = list.find((c) => c.task && c.task.phase === 'done')
          if (done) ElMessage.success(done.task.action === 'uninstall' ? `${done.label} 已卸载` : `${done.label} 处理完成`)
        }
        // Refresh configuration (paths may have been filled in) and service status.
        await load()
      }
    } catch (e) {
      stopPoll()
    }
  }, 1500)
}

function stopPoll() {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

async function loadStatus() {
  ;[status.value, alerts.value, autostart.value] = await Promise.all([
    http.get('/system/status'),
    http.get('/alerts'),
    http.get('/system/autostart'),
  ])
}
async function toggleAutostart(on) {
  autostartBusy.value = true
  try {
    autostart.value = await http.post('/system/autostart', { enabled: on })
    ElMessage.success(on ? '已开启开机自启' : '已关闭开机自启')
  } catch (e) {
    autostart.value = { ...(autostart.value || {}), enabled: !on, error: e.response?.data?.message || String(e) }
  } finally {
    autostartBusy.value = false
  }
}
async function applyServices() {
  await http.post('/system/services/apply')
  ElMessage.success('已应用')
  loadStatus()
}
async function resolveAll() {
  await http.post('/alerts/resolve', { ids: [] })
  ElMessage.success('已全部标记为已处理')
  await loadStatus()
}
async function readAll() {
  await http.post('/alerts/read', { ids: [] })
  ElMessage.success('已全部标记为已读')
  await loadStatus()
}
function openAlertDetail(row) {
  alertDetail.value = row
  alertDlg.value = true
}
async function markAlertRead(row) {
  await http.post(`/alerts/${row.id}/read`, {})
  ElMessage.success('已标记为已读')
  await loadStatus()
  if (alertDlg.value && alertDetail.value?.id === row.id) {
    alertDetail.value = (await http.get(`/alerts/${row.id}`).catch(() => null)) || alertDetail.value
  }
}
async function resolveAlert(row) {
  await http.post(`/alerts/${row.id}/resolve`, {})
  ElMessage.success('已标记为已处理')
  await loadStatus()
  alertDlg.value = false
}
async function loadLogs() {
  sysLogs.value = await http.get('/system/logs', { params: { lines: logLines.value, keyword: logKw.value } })
}
watch(tab, (t) => {
  if (t === 'status') loadStatus()
  if (t === 'syslog') loadLogs()
  if (t === 'components') loadComponents()
})
onMounted(async () => {
  const q = route.query.tab
  if (q && ['proto', 'components', 'log', 'status', 'syslog'].includes(q)) tab.value = q
  await load()
  if (tab.value === 'components') await loadComponents()
  if (route.query.focus) {
    setTimeout(() => document.getElementById('comp-' + route.query.focus)?.scrollIntoView({ behavior: 'smooth', block: 'center' }), 300)
  }
})
onBeforeUnmount(stopPoll)
</script>

<style scoped>
.tabs-panel {
  padding: 0;
  overflow: hidden;
}
.autostart-box {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 14px 18px;
  margin-bottom: 16px;
  background: #fafcfe;
}
.autostart-main {
  min-width: 0;
}
.autostart-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 14px;
  font-weight: 700;
  margin-bottom: 6px;
}
.autostart-err {
  margin-top: 6px;
  font-size: 12px;
  color: #d03050;
  word-break: break-all;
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
.comp-card {
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 16px 18px;
  margin-bottom: 16px;
  background: #fff;
}
.comp-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.comp-title {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.comp-name {
  font-size: 15px;
  font-weight: 700;
  margin-right: 4px;
}
.comp-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.comp-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  font-size: 12px;
  color: var(--text-2);
  margin-top: 4px;
}
.comp-err {
  margin-top: 8px;
  font-size: 12px;
  color: #d03050;
  word-break: break-all;
}
.comp-task {
  margin-top: 12px;
}
.task-msg {
  font-size: 12px;
  color: var(--text-2);
  margin-top: 6px;
}
.task-msg.err {
  color: #d03050;
}
</style>
