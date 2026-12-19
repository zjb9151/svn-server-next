<template>
  <div class="hooks">
    <div class="side">
      <div v-for="g in groupsDef" :key="g.key">
        <div class="group-title">{{ g.label }}</div>
        <div v-for="h in hooks.filter((x) => x.group === g.key)" :key="h.type" class="hook-item" :class="{ active: cur?.type === h.type }" @click="select(h)">
          <span class="mono">{{ h.type }}</span>
          <el-tag v-if="h.config.enabled" size="small" type="success">启用</el-tag>
          <el-tag v-else-if="h.type === 'pre-revprop-change'" size="small" type="info">内置策略</el-tag>
        </div>
      </div>
    </div>

    <div class="main" v-if="cur">
      <div class="toolbar">
        <h3 style="margin: 0" class="mono">{{ cur.type }}</h3>
        <el-tag size="small" :type="cur.blocking ? 'danger' : 'info'">{{ cur.blocking ? '阻断类' : '通知审计类' }}</el-tag>
        <span class="muted">{{ cur.desc }}</span>
      </div>
      <el-alert v-if="cur.type === 'pre-revprop-change' && !form.enabled" type="info" :closable="false" style="margin-bottom: 8px"
        :title="`未启用自定义脚本时使用内置策略：${allowRevprop ? '仅允许修改 svn:log' : '拒绝所有版本属性修改'}（可在仓库设置中开启“允许修改提交日志”）`" />
      <el-form :model="form" inline>
        <el-form-item label="启用"><el-switch v-model="form.enabled" :disabled="!isAdmin" /></el-form-item>
        <el-form-item label="解释器">
          <el-select v-model="form.interpreter" style="width: 130px" :disabled="!isAdmin">
            <el-option v-for="i in interpreters" :key="i" :value="i" />
          </el-select>
        </el-form-item>
        <el-form-item label="超时(秒)"><el-input-number v-model="form.timeout_sec" :min="1" :max="3600" :disabled="!isAdmin" /></el-form-item>
        <el-form-item label="密钥">
          <el-select v-model="secretList" multiple filterable allow-create style="width: 260px" placeholder="注入的密钥名" :disabled="!isAdmin">
            <el-option v-for="s in secrets" :key="s.name" :value="s.name" :label="s.name" />
          </el-select>
        </el-form-item>
      </el-form>
      <div class="toolbar">
        <el-select v-if="isAdmin" placeholder="从模板载入" style="width: 240px" @change="applyTemplate" :model-value="null" filterable>
          <el-option v-for="t in suitableTemplates" :key="t.id" :value="t.id" :label="t.name" />
        </el-select>
        <span class="muted">参数：{{ cur.args.join(' ') }}<template v-if="cur.stdin">；stdin：{{ cur.stdin }}</template>；密钥以环境变量 SECRET_名称 注入</span>
      </div>
      <CodeEditor v-model="form.script" :language="form.interpreter" height="380px" :readonly="!isAdmin" />
      <div class="toolbar" style="margin-top: 10px">
        <template v-if="isAdmin">
          <el-input v-model="form.comment" placeholder="修改说明（记入版本历史）" style="width: 280px" />
          <el-button type="primary" @click="save">保存（v{{ cur.config.version }} → v{{ cur.config.version + 1 }}）</el-button>
          <el-button @click="openDry">试运行</el-button>
        </template>
        <el-button @click="openHistory">版本历史</el-button>
        <el-button @click="$router.push({ path: '/hooks', query: { repo_id: repo.id, hook_type: cur.type } })">执行日志</el-button>
      </div>
    </div>

    <el-dialog v-model="dryDlg" title="试运行（不会真实操作仓库）" width="760px">
      <el-form label-width="120px" size="small">
        <el-form-item v-for="(a, i) in cur.args.slice(1)" :key="a" :label="a"><el-input v-model="dry.args[i]" /></el-form-item>
        <el-form-item v-if="cur.stdin" :label="'stdin'"><el-input v-model="dry.stdin" type="textarea" :rows="3" :placeholder="cur.stdin" /></el-form-item>
      </el-form>
      <el-button type="primary" :loading="dryRunning" @click="runDry">执行</el-button>
      <div v-if="dryRes" style="margin-top: 12px">
        <el-tag :type="dryRes.exit_code === 0 ? 'success' : 'danger'">退出码 {{ dryRes.exit_code }}</el-tag>
        <el-tag v-if="dryRes.timed_out" type="warning" style="margin-left: 6px">超时</el-tag>
        <span class="muted" style="margin-left: 8px">耗时 {{ dryRes.duration_ms }} ms</span>
        <span v-if="cur.blocking" class="muted" style="margin-left: 8px">{{ dryRes.exit_code === 0 ? '→ 操作将被允许' : '→ 操作将被阻断，stderr 返回给客户端' }}</span>
        <div class="muted" style="margin-top: 8px">stdout</div>
        <pre class="output">{{ dryRes.stdout || '(空)' }}</pre>
        <div class="muted">stderr</div>
        <pre class="output">{{ dryRes.stderr || '(空)' }}</pre>
      </div>
    </el-dialog>

    <el-drawer v-model="histDlg" title="版本历史" size="55%">
      <el-table :data="history" size="small" highlight-current-row @current-change="(r) => (histSel = r)">
        <el-table-column label="版本" width="70"><template #default="{ row }">v{{ row.version }}</template></el-table-column>
        <el-table-column label="修改人" prop="created_by" width="100" />
        <el-table-column label="时间" width="160"><template #default="{ row }">{{ fmtTime(row.created_at) }}</template></el-table-column>
        <el-table-column label="说明" prop="comment" show-overflow-tooltip />
        <el-table-column label="操作" width="80" v-if="isAdmin">
          <template #default="{ row }"><el-button link type="warning" @click="rollback(row)">回滚</el-button></template>
        </el-table-column>
      </el-table>
      <div v-if="histSel" style="margin-top: 12px">
        <div class="muted">v{{ histSel.version }}（{{ histSel.interpreter }}）</div>
        <CodeEditor :model-value="histSel.script" :language="histSel.interpreter" height="320px" readonly />
      </div>
    </el-drawer>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import http, { fmtTime } from '../../api'
import { isAdmin } from '../../store'
import CodeEditor from '../../components/CodeEditor.vue'

const props = defineProps({ repo: Object })
const emit = defineEmits(['changed'])
const groupsDef = [
  { key: 'commit', label: 'Commit 提交' },
  { key: 'lock', label: 'Locks 锁管理' },
  { key: 'revprop', label: 'Revision property 版本属性' },
]
const hooks = ref([])
const allowRevprop = ref(false)
const cur = ref(null)
const form = reactive({})
const secretList = ref([])
const interpreters = ref(['bash', 'sh', 'python', 'powershell'])
const templates = ref([])
const secrets = ref([])
const dryDlg = ref(false)
const dry = reactive({ args: [], stdin: '' })
const dryRes = ref(null)
const dryRunning = ref(false)
const histDlg = ref(false)
const history = ref([])
const histSel = ref(null)

const suitableTemplates = computed(() =>
  templates.value.filter((t) => !t.hook_types || t.hook_types.split(',').map((s) => s.trim()).includes(cur.value?.type)),
)

async function load(keepType) {
  const d = await http.get(`/repos/${props.repo.id}/hooks`)
  hooks.value = d.hooks
  allowRevprop.value = d.allow_revprop_change
  const t = keepType || cur.value?.type || 'pre-commit'
  select(hooks.value.find((h) => h.type === t))
}
function select(h) {
  cur.value = h
  const c = h.config
  Object.assign(form, { enabled: c.enabled, interpreter: c.interpreter || 'bash', script: c.script || '', timeout_sec: c.timeout_sec || 30, template_id: c.template_id, comment: '' })
  secretList.value = (c.secrets || '').split(',').filter(Boolean)
  dryRes.value = null
}
function applyTemplate(id) {
  const t = templates.value.find((x) => x.id === id)
  if (!t) return
  form.script = t.script
  form.interpreter = t.interpreter
  form.template_id = t.id
  const need = (t.secrets || '').split(',').map((s) => s.trim()).filter(Boolean)
  secretList.value = [...new Set([...secretList.value, ...need])]
  if (need.length) ElMessage.info(`该模板需要密钥：${need.join('、')}，请确认已在钩子中心 → 密钥中配置`)
}
async function save() {
  if (form.enabled && cur.value.blocking && !form.script.trim()) return ElMessage.error('脚本不能为空')
  await http.put(`/repos/${props.repo.id}/hooks/${cur.value.type}`, { ...form, secrets: secretList.value.join(',') })
  ElMessage.success('已保存')
  load(cur.value.type)
  emit('changed')
}
function openDry() {
  dry.args = cur.value.args.slice(1).map((a) => ({ USER: 'tester', TXN: '1-a', REV: String(props.repo.revision || 1), PROPNAME: 'svn:log', ACTION: 'M', PATH: '/trunk/a.txt', CAPABILITIES: 'mergeinfo', STEAL: '0', BREAK_UNLOCK: '0' })[a] ?? '')
  dry.stdin = ''
  dryRes.value = null
  dryDlg.value = true
}
async function runDry() {
  dryRunning.value = true
  try {
    dryRes.value = await http.post(`/repos/${props.repo.id}/hooks/${cur.value.type}/dry-run`, {
      interpreter: form.interpreter, script: form.script, timeout_sec: form.timeout_sec,
      secrets: secretList.value.join(','), args: dry.args, stdin: dry.stdin,
    })
  } finally {
    dryRunning.value = false
  }
}
async function openHistory() {
  history.value = await http.get(`/repos/${props.repo.id}/hooks/${cur.value.type}/history`)
  histSel.value = null
  histDlg.value = true
}
async function rollback(row) {
  await ElMessageBox.confirm(`回滚到 v${row.version}？将生成一个新版本。`, '回滚', { type: 'warning' })
  await http.post(`/repos/${props.repo.id}/hooks/${cur.value.type}/rollback/${row.id}`)
  ElMessage.success('已回滚')
  histDlg.value = false
  load(cur.value.type)
}
onMounted(async () => {
  const [kinds, tpl, sec] = await Promise.all([http.get('/hook-kinds'), http.get('/templates'), http.get('/secrets')])
  interpreters.value = kinds.interpreters
  templates.value = tpl
  secrets.value = sec
  load()
})
</script>

<style scoped>
.hooks {
  display: flex;
  gap: 16px;
}
.side {
  width: 230px;
  flex-shrink: 0;
  border-right: 1px solid #ebeef5;
  padding-right: 8px;
}
.main {
  flex: 1;
  min-width: 0;
}
.group-title {
  font-size: 12px;
  color: #909399;
  margin: 10px 0 4px;
}
.hook-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 8px;
  border-radius: 4px;
  cursor: pointer;
  font-size: 13px;
}
.hook-item:hover {
  background: #f5f7fa;
}
.hook-item.active {
  background: #ecf5ff;
  color: #409eff;
}
</style>
