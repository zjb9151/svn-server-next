<template>
  <el-card>
    <div class="toolbar">
      <el-button icon="Refresh" @click="load">刷新</el-button>
      <span class="spacer" />
      <template v-if="isAdmin">
        <el-button @click="openAcme">申请证书 (ACME)</el-button>
        <el-button type="primary" icon="Upload" @click="openUpload()">上传证书</el-button>
      </template>
    </div>
    <el-table :data="list">
      <el-table-column label="名称" prop="name" min-width="140" />
      <el-table-column label="域名" min-width="200">
        <template #default="{ row }"><el-tag v-for="d in (row.domains || '').split(',').filter(Boolean)" :key="d" size="small" style="margin: 2px">{{ d }}</el-tag></template>
      </el-table-column>
      <el-table-column label="来源" width="90"><template #default="{ row }">{{ row.source === 'acme' ? 'ACME' : '上传' }}</template></el-table-column>
      <el-table-column label="颁发者" prop="issuer" min-width="160" show-overflow-tooltip />
      <el-table-column label="到期时间" width="170">
        <template #default="{ row }">{{ row.status === 'pending' ? '-' : fmtTime(row.not_after) }}</template>
      </el-table-column>
      <el-table-column label="状态" width="110">
        <template #default="{ row }">
          <el-tooltip :disabled="!row.message" :content="row.message">
            <el-tag size="small" :type="statusType[row.status]">{{ statusLabel[row.status] || row.status }}</el-tag>
          </el-tooltip>
        </template>
      </el-table-column>
      <el-table-column label="自动续期" width="90"><template #default="{ row }">{{ row.source === 'acme' ? (row.auto_renew ? '是' : '否') : '-' }}</template></el-table-column>
      <el-table-column label="HTTPS 站点" width="100">
        <template #default="{ row }"><el-tag v-if="row.bound" type="success" size="small">已绑定</el-tag></template>
      </el-table-column>
      <el-table-column label="操作" width="260" v-if="isAdmin">
        <template #default="{ row }">
          <el-button link type="primary" @click="bind(row, !row.bound)">{{ row.bound ? '解绑' : '绑定' }}</el-button>
          <el-button v-if="row.source === 'acme'" link type="primary" @click="renew(row)">续期</el-button>
          <el-button v-if="row.source === 'acme'" link type="primary" @click="toggleAuto(row)">{{ row.auto_renew ? '关闭自动续期' : '开启自动续期' }}</el-button>
          <el-button v-else link type="primary" @click="openUpload(row)">替换</el-button>
          <el-button link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>
    <p class="muted">
      证书在到期前 {{ acme.alert_before_days }} 天告警；ACME 证书在到期前 {{ acme.renew_before_days }} 天自动续期。
      绑定证书后需在“系统设置 → 协议”中开启 HTTPS；可同时开启“HTTP 强制跳转 HTTPS”。
    </p>
  </el-card>

  <el-dialog v-model="upDlg" :title="up.id ? '替换证书' : '上传证书'" width="680px">
    <el-form :model="up" label-width="90px">
      <el-form-item label="名称"><el-input v-model="up.name" placeholder="默认使用第一个域名" /></el-form-item>
      <el-form-item label="证书 (PEM)">
        <el-input v-model="up.cert" type="textarea" :rows="7" class="mono" placeholder="-----BEGIN CERTIFICATE-----（包含中间证书链）" @blur="preview" />
        <el-upload :auto-upload="false" :show-file-list="false" accept=".pem,.crt,.cer" :on-change="(f) => readFile(f, 'cert')"><el-button size="small" link type="primary">从文件读取</el-button></el-upload>
      </el-form-item>
      <el-form-item label="私钥 (PEM)">
        <el-input v-model="up.key" type="textarea" :rows="5" class="mono" placeholder="-----BEGIN PRIVATE KEY-----" />
        <el-upload :auto-upload="false" :show-file-list="false" accept=".pem,.key" :on-change="(f) => readFile(f, 'key')"><el-button size="small" link type="primary">从文件读取</el-button></el-upload>
      </el-form-item>
    </el-form>
    <el-descriptions v-if="info" :column="2" border size="small" title="证书预览">
      <el-descriptions-item label="域名" :span="2">{{ info.domains.join(', ') }}</el-descriptions-item>
      <el-descriptions-item label="颁发者" :span="2">{{ info.issuer }}</el-descriptions-item>
      <el-descriptions-item label="生效">{{ fmtTime(info.not_before) }}</el-descriptions-item>
      <el-descriptions-item label="到期">{{ fmtTime(info.not_after) }}</el-descriptions-item>
      <el-descriptions-item label="签名算法">{{ info.sig_alg }}</el-descriptions-item>
      <el-descriptions-item label="证书链">{{ info.chain_len }} 张</el-descriptions-item>
    </el-descriptions>
    <template #footer>
      <el-button @click="upDlg = false">取消</el-button>
      <el-button type="primary" @click="upload">保存</el-button>
    </template>
  </el-dialog>

  <el-dialog v-model="acmeDlg" title="申请 Let's Encrypt 证书" width="520px">
    <el-alert type="info" :closable="false" style="margin-bottom: 12px"
      title="使用 HTTP-01 验证：需启用 HTTP 协议并监听 80 端口，且域名已解析到本机。离线环境请使用手动上传。" />
    <el-form :model="acmeForm" label-width="80px">
      <el-form-item label="名称"><el-input v-model="acmeForm.name" placeholder="默认使用第一个域名" /></el-form-item>
      <el-form-item label="域名"><el-input v-model="acmeForm.domains" type="textarea" :rows="3" placeholder="每行一个域名，不支持通配符" /></el-form-item>
      <el-form-item label="自动续期"><el-switch v-model="acmeForm.auto_renew" /></el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="acmeDlg = false">取消</el-button>
      <el-button type="primary" @click="requestAcme">申请</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import http, { fmtTime } from '../api'
import { isAdmin } from '../store'

const list = ref([])
const acme = ref({})
const statusLabel = { valid: '有效', expiring: '即将过期', expired: '已过期', pending: '申请中', error: '失败' }
const statusType = { valid: 'success', expiring: 'warning', expired: 'danger', pending: 'info', error: 'danger' }
const upDlg = ref(false)
const up = reactive({})
const info = ref(null)
const acmeDlg = ref(false)
const acmeForm = reactive({})
let timer

async function load() {
  list.value = await http.get('/certs')
  clearTimeout(timer)
  if (list.value.some((c) => c.status === 'pending')) timer = setTimeout(load, 5000)
}
function openUpload(row) {
  Object.assign(up, { id: row?.id || 0, name: row?.name || '', cert: '', key: '' })
  info.value = null
  upDlg.value = true
}
function readFile(f, field) {
  const r = new FileReader()
  r.onload = () => {
    up[field] = r.result
    if (field === 'cert') preview()
  }
  r.readAsText(f.raw)
}
async function preview() {
  if (!up.cert.trim()) return (info.value = null)
  info.value = await http.post('/certs/preview', { cert: up.cert }).catch(() => null)
}
async function upload() {
  await http.post('/certs/upload', up)
  ElMessage.success('证书已保存')
  upDlg.value = false
  load()
}
function openAcme() {
  Object.assign(acmeForm, { name: '', domains: '', auto_renew: true })
  acmeDlg.value = true
}
async function requestAcme() {
  const domains = acmeForm.domains.split(/[\s,]+/).filter(Boolean)
  await http.post('/certs/acme', { name: acmeForm.name, domains, auto_renew: acmeForm.auto_renew })
  ElMessage.success('已提交申请，签发通常需要 1 分钟左右')
  acmeDlg.value = false
  load()
}
async function bind(row, b) {
  await http.post(`/certs/${row.id}/bind`, { bind: b })
  ElMessage.success(b ? '已绑定到 HTTPS 站点' : '已解绑')
  load()
}
async function renew(row) {
  await http.post(`/certs/${row.id}/renew`)
  ElMessage.success('已开始续期')
  load()
}
async function toggleAuto(row) {
  await http.put(`/certs/${row.id}`, { name: row.name, auto_renew: !row.auto_renew })
  load()
}
async function remove(row) {
  await ElMessageBox.confirm(`删除证书 ${row.name}？`, '确认', { type: 'warning' })
  await http.delete(`/certs/${row.id}`)
  load()
}
onMounted(async () => {
  load()
  acme.value = (await http.get('/system/settings')).config.acme
})
onBeforeUnmount(() => clearTimeout(timer))
</script>
