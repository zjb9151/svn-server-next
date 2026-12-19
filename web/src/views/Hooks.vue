<template>
  <div>
    <PageHead title="钩子与规则" sub="管理提交钩子、执行日志、模板库、密钥和告警设置。" />
    
    <div class="panel tabs-panel">
      <el-tabs v-model="tab" class="hooks-tabs">
        <el-tab-pane label="执行日志" name="logs">
          <div class="toolbar">
            <el-select v-model="q.repo_id" clearable placeholder="全部仓库" style="width: 160px" @change="loadLogs(1)">
              <el-option v-for="r in repos" :key="r.id" :value="r.id" :label="r.name" />
            </el-select>
            <el-select v-model="q.hook_type" clearable placeholder="全部钩子" style="width: 180px" @change="loadLogs(1)">
              <el-option v-for="k in kinds" :key="k.type" :value="k.type" />
            </el-select>
            <el-select v-model="q.result" clearable placeholder="全部结果" style="width: 120px" @change="loadLogs(1)">
              <el-option value="success" label="成功" /><el-option value="failed" label="失败" />
            </el-select>
            <el-select v-model="q.dry_run" clearable placeholder="全部类型" style="width: 120px" @change="loadLogs(1)">
              <el-option value="false" label="真实执行" /><el-option value="true" label="试运行" />
            </el-select>
            <el-button icon="Refresh" @click="loadLogs()">刷新</el-button>
          </div>
          <el-table :data="logs" size="small" @row-click="(r) => (logSel = r)" style="cursor: pointer">
            <el-table-column label="时间" width="160"><template #default="{ row }">{{ fmtTime(row.created_at) }}</template></el-table-column>
            <el-table-column label="仓库" prop="repo_name" width="130" />
            <el-table-column label="钩子" prop="hook_type" width="170" />
            <el-table-column label="用户" prop="svn_user" width="100" />
            <el-table-column label="结果" width="130">
              <template #default="{ row }">
                <el-tag size="small" :type="row.exit_code === 0 ? 'success' : 'danger'">{{ row.exit_code === 0 ? '成功' : '退出码 ' + row.exit_code }}</el-tag>
                <el-tag v-if="row.timed_out" size="small" type="warning" style="margin-left: 4px">超时</el-tag>
              </template>
            </el-table-column>
            <el-table-column label="耗时" width="90"><template #default="{ row }">{{ row.duration_ms }} ms</template></el-table-column>
            <el-table-column label="类型" width="90">
              <template #default="{ row }">{{ row.dry_run ? '试运行' : row.builtin ? '内置策略' : '真实' }}</template>
            </el-table-column>
            <el-table-column label="stderr" prop="stderr" show-overflow-tooltip />
          </el-table>
          <el-pagination style="margin-top: 12px" layout="total, prev, pager, next" :total="logTotal" :page-size="20" v-model:current-page="logPage" @current-change="loadLogs" />
        </el-tab-pane>

        <el-tab-pane label="模板库" name="templates">
          <div class="toolbar">
            <span class="muted">平台级模板，所有仓库的钩子编辑页可直接引用</span>
            <span class="spacer" />
            <el-button v-if="isAdmin" type="primary" icon="Plus" @click="openTpl()">新增模板</el-button>
          </div>
          <el-table :data="templates">
            <el-table-column label="名称" prop="name" min-width="160" />
            <el-table-column label="分类" prop="category" width="100" />
            <el-table-column label="适用钩子" prop="hook_types" min-width="160" />
            <el-table-column label="解释器" prop="interpreter" width="100" />
            <el-table-column label="所需密钥" prop="secrets" width="160" />
            <el-table-column label="说明" prop="description" show-overflow-tooltip />
            <el-table-column label="来源" width="80"><template #default="{ row }">{{ row.builtin ? '内置' : '自定义' }}</template></el-table-column>
            <el-table-column label="操作" width="130">
              <template #default="{ row }">
                <el-button link type="primary" @click="openTpl(row)">{{ row.builtin || !isAdmin ? '查看' : '编辑' }}</el-button>
                <el-button v-if="isAdmin && !row.builtin" link type="danger" @click="removeTpl(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="密钥" name="secrets">
          <el-alert type="info" :closable="false" show-icon style="margin-bottom: 12px"
            title="密钥加密存储在独立的 secret 目录，仅在钩子执行时以环境变量 SECRET_<名称> 注入到配置了该密钥的脚本中，页面不回显明文。" />
          <div class="toolbar">
            <span class="spacer" />
            <el-button v-if="isAdmin" type="primary" icon="Plus" @click="openSecret()">新增密钥</el-button>
          </div>
          <el-table :data="secrets">
            <el-table-column label="名称" width="220"><template #default="{ row }"><span class="mono">{{ row.name }}</span></template></el-table-column>
            <el-table-column label="环境变量" width="240"><template #default="{ row }"><span class="mono">SECRET_{{ row.name }}</span></template></el-table-column>
            <el-table-column label="说明" prop="description" />
            <el-table-column label="更新时间" width="170"><template #default="{ row }">{{ fmtTime(row.updated_at) }}</template></el-table-column>
            <el-table-column label="操作" width="130" v-if="isAdmin">
              <template #default="{ row }">
                <el-button link type="primary" @click="openSecret(row)">更新</el-button>
                <el-button link type="danger" @click="removeSecret(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <el-tab-pane label="钩子设置" name="settings">
          <el-form :model="cfg" label-width="160px" :disabled="!isAdmin" style="max-width: 760px">
            <el-divider content-position="left">钩子</el-divider>
            <el-form-item label="默认超时(秒)"><el-input-number v-model="cfg.hooks.default_timeout_seconds" :min="1" :max="3600" /></el-form-item>
            <el-form-item label="输出捕获上限(KB)"><el-input-number v-model="cfg.hooks.max_output_kb" :min="1" :max="10240" /></el-form-item>
            <el-form-item label="新仓库允许修改日志"><el-switch v-model="cfg.hooks.default_allow_revprop_change" /></el-form-item>

            <el-divider content-position="left">告警</el-divider>
            <el-form-item label="告警 Webhook"><el-input v-model="cfg.alert.webhook_url" placeholder="告警以 JSON POST 推送，留空不推送" /></el-form-item>
          </el-form>
          <div v-if="isAdmin" style="margin-top: 16px">
            <el-button type="primary" :loading="savingCfg" @click="saveCfg">保存</el-button>
          </div>
        </el-tab-pane>
      </el-tabs>
    </div>

    <el-drawer v-model="logDrawer" title="执行详情" size="55%">
      <template v-if="logSel">
        <el-descriptions :column="2" border size="small">
          <el-descriptions-item label="仓库">{{ logSel.repo_name }}</el-descriptions-item>
          <el-descriptions-item label="钩子">{{ logSel.hook_type }}</el-descriptions-item>
          <el-descriptions-item label="用户">{{ logSel.svn_user }}</el-descriptions-item>
          <el-descriptions-item label="退出码">{{ logSel.exit_code }}</el-descriptions-item>
          <el-descriptions-item label="耗时">{{ logSel.duration_ms }} ms</el-descriptions-item>
          <el-descriptions-item label="时间">{{ fmtTime(logSel.created_at) }}</el-descriptions-item>
          <el-descriptions-item label="参数" :span="2"><span class="mono">{{ logSel.args }}</span></el-descriptions-item>
        </el-descriptions>
        <template v-if="logSel.stdin"><div class="muted" style="margin-top: 8px">stdin</div><pre class="output">{{ logSel.stdin }}</pre></template>
        <div class="muted" style="margin-top: 8px">stdout</div>
        <pre class="output">{{ logSel.stdout || '(空)' }}</pre>
        <div class="muted">stderr</div>
        <pre class="output">{{ logSel.stderr || '(空)' }}</pre>
      </template>
    </el-drawer>

    <el-dialog v-model="tplDlg" :title="tpl.id ? '模板' : '新增模板'" width="860px">
      <el-form :model="tpl" label-width="80px" :disabled="tpl.builtin || !isAdmin">
        <el-row :gutter="12">
          <el-col :span="12"><el-form-item label="名称"><el-input v-model="tpl.name" /></el-form-item></el-col>
          <el-col :span="12"><el-form-item label="分类"><el-input v-model="tpl.category" placeholder="校验 / 通知 / 同步" /></el-form-item></el-col>
          <el-col :span="12">
            <el-form-item label="适用钩子">
              <el-select v-model="tplTypes" multiple style="width: 100%"><el-option v-for="k in kinds" :key="k.type" :value="k.type" /></el-select>
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="解释器">
              <el-select v-model="tpl.interpreter" style="width: 100%"><el-option v-for="i in interpreters" :key="i" :value="i" /></el-select>
            </el-form-item>
          </el-col>
          <el-col :span="12"><el-form-item label="所需密钥"><el-input v-model="tpl.secrets" placeholder="逗号分隔，如 WECOM_WEBHOOK" /></el-form-item></el-col>
          <el-col :span="12"><el-form-item label="说明"><el-input v-model="tpl.description" /></el-form-item></el-col>
        </el-row>
      </el-form>
      <CodeEditor v-model="tpl.script" :language="tpl.interpreter" height="360px" :readonly="tpl.builtin || !isAdmin" />
      <template #footer>
        <el-button @click="tplDlg = false">关闭</el-button>
        <el-button v-if="isAdmin && !tpl.builtin" type="primary" @click="saveTpl">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="secDlg" :title="sec.exists ? '更新密钥' : '新增密钥'" width="480px">
      <el-form :model="sec" label-width="70px">
        <el-form-item label="名称"><el-input v-model="sec.name" :disabled="sec.exists" placeholder="大写字母/数字/下划线，如 WECOM_WEBHOOK" /></el-form-item>
        <el-form-item label="值"><el-input v-model="sec.value" type="password" show-password placeholder="Webhook 地址或 Token" /></el-form-item>
        <el-form-item label="说明"><el-input v-model="sec.description" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="secDlg = false">取消</el-button>
        <el-button type="primary" @click="saveSecret">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import http, { fmtTime } from '../api'
import { isAdmin } from '../store'
import PageHead from '../components/PageHead.vue'
import CodeEditor from '../components/CodeEditor.vue'

const route = useRoute()
const tab = ref('logs')
const repos = ref([])
const kinds = ref([])
const interpreters = ref([])
const cfg = ref({ hooks: {}, alert: {} })
const savingCfg = ref(false)
const q = reactive({ repo_id: route.query.repo_id ? Number(route.query.repo_id) : null, hook_type: route.query.hook_type || null, result: null, dry_run: null })
const logs = ref([])
const logTotal = ref(0)
const logPage = ref(1)
const logSel = ref(null)
const logDrawer = ref(false)
const templates = ref([])
const tplDlg = ref(false)
const tpl = reactive({})
const tplTypes = ref([])
const secrets = ref([])
const secDlg = ref(false)
const sec = reactive({})

watch(logSel, (v) => (logDrawer.value = !!v))
watch(logDrawer, (v) => !v && (logSel.value = null))

async function loadLogs(p) {
  if (p) logPage.value = p
  const params = { page: logPage.value, size: 20 }
  for (const [k, v] of Object.entries(q)) if (v) params[k] = v
  const d = await http.get('/hook-logs', { params })
  logs.value = d.list
  logTotal.value = d.total
}
const loadTemplates = async () => (templates.value = await http.get('/templates'))
const loadSecrets = async () => (secrets.value = await http.get('/secrets'))

function openTpl(row) {
  Object.assign(tpl, row ? { ...row } : { id: 0, name: '', category: '', hook_types: '', description: '', interpreter: 'bash', script: '#!/bin/bash\n', secrets: '', builtin: false })
  tplTypes.value = (tpl.hook_types || '').split(',').map((s) => s.trim()).filter(Boolean)
  tplDlg.value = true
}
async function saveTpl() {
  const body = { ...tpl, hook_types: tplTypes.value.join(',') }
  if (tpl.id) await http.put(`/templates/${tpl.id}`, body)
  else await http.post('/templates', body)
  ElMessage.success('已保存')
  tplDlg.value = false
  loadTemplates()
}
async function removeTpl(row) {
  await ElMessageBox.confirm(`删除模板 ${row.name}？已引用该模板的钩子脚本不受影响。`, '确认', { type: 'warning' })
  await http.delete(`/templates/${row.id}`)
  loadTemplates()
}
function openSecret(row) {
  Object.assign(sec, row ? { name: row.name, description: row.description, value: '', exists: true } : { name: '', description: '', value: '', exists: false })
  secDlg.value = true
}
async function saveSecret() {
  await http.put(`/secrets/${encodeURIComponent(sec.name)}`, { value: sec.value, description: sec.description })
  ElMessage.success('已保存')
  secDlg.value = false
  loadSecrets()
}
async function removeSecret(row) {
  await ElMessageBox.confirm(`删除密钥 ${row.name}？引用该密钥的钩子将无法读取到它。`, '确认', { type: 'warning' })
  await http.delete(`/secrets/${encodeURIComponent(row.name)}`)
  loadSecrets()
}

async function loadConfig() {
  try {
    const d = await http.get('/system/settings')
    cfg.value = d.config
  } catch (e) {
    ElMessage.error('加载配置失败: ' + e.message)
  }
}

async function saveCfg() {
  savingCfg.value = true
  try {
    await http.put('/system/settings', { config: cfg.value })
    ElMessage.success('已保存')
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    savingCfg.value = false
  }
}

onMounted(async () => {
  const [r, k] = await Promise.all([http.get('/repos'), http.get('/hook-kinds')])
  repos.value = r
  kinds.value = k.kinds
  interpreters.value = k.interpreters
  loadLogs()
  loadTemplates()
  loadSecrets()
  loadConfig()
})
</script>

<style scoped>
.tabs-panel {
  padding: 0;
  overflow: hidden;
}
.hooks-tabs :deep(.el-tabs__header) {
  margin: 0;
  border-bottom: 1px solid var(--line);
  background: #fafbfc;
  padding: 0 20px;
}
.hooks-tabs :deep(.el-tabs__item) {
  font-size: 13px;
  color: var(--text-2);
  height: 48px;
}
.hooks-tabs :deep(.el-tabs__item.is-active) {
  color: var(--brand);
}
.hooks-tabs :deep(.el-tabs__active-bar) {
  background: var(--brand);
}
.hooks-tabs :deep(.el-tabs__content) {
  padding: 20px;
}
.toolbar {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 16px;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--line);
}
.spacer {
  flex: 1;
}
.muted {
  color: var(--text-2);
  font-size: 12px;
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
.mono {
  font-family: Consolas, 'JetBrains Mono', Menlo, monospace;
  font-size: 12px;
}
</style>
