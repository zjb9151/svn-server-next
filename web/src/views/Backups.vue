<template>
  <div>
    <PageHead title="备份管理" sub="维护多个备份路径并指定默认路径，查看全量与增量备份记录，下载备份包，或从成功的备份恢复仓库。" />

    <div class="panel">
      <div class="storage-head">
        <div>
          <div class="panel-title">备份路径</div>
          <div class="panel-sub">支持本地目录、UNC，以及 SMB、FTP、FTPS、SFTP、WebDAV。默认路径用于仓库开启备份时的预填，且不允许删除。已有备份仍按记录中的原路径访问，不会自动迁移。</div>
        </div>
        <el-button v-if="isAdmin" type="primary" @click="openCreate">添加路径</el-button>
      </div>
      <el-table :data="storages" stripe>
        <el-table-column label="名称" min-width="140">
          <template #default="{ row }">
            <span>{{ row.name }}</span>
            <el-tag v-if="row.is_default" size="small" type="success" style="margin-left: 8px">默认</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="协议" width="110">
          <template #default="{ row }">{{ protocolLabel(row.protocol) }}</template>
        </el-table-column>
        <el-table-column prop="display" label="路径" min-width="260" show-overflow-tooltip />
        <el-table-column v-if="isAdmin" label="操作" width="260" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
            <el-button link type="primary" :disabled="row.is_default" @click="setDefault(row)">设为默认</el-button>
            <el-button link type="danger" :disabled="row.is_default" @click="removeStorage(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <div class="panel">
      <div class="toolbar">
        <el-select v-model="repoId" clearable placeholder="全部仓库" style="width: 200px" @change="load(1)">
          <el-option v-for="r in repos" :key="r.id" :value="r.id" :label="r.name" />
        </el-select>
        <el-button icon="Refresh" @click="load()">刷新</el-button>
        <span class="spacer" />
        <span class="muted">成功的备份可下载或恢复；增量恢复会自动装载备份链。定时策略在"仓库详情 → 备份"中配置</span>
      </div>
      <BackupTable :records="list" @changed="load()" />
      <el-pagination style="margin-top: 12px" layout="total, prev, pager, next" :total="total" :page-size="20" v-model:current-page="page" @current-change="load" />
    </div>

    <el-dialog v-model="dlg" :title="editingId ? '编辑备份路径' : '添加备份路径'" width="640px" :close-on-click-modal="false">
      <el-form :model="storage" label-width="108px" class="storage-form">
        <el-form-item label="名称"><el-input v-model="storage.name" placeholder="例如 本地磁盘 / 机房 NAS" /></el-form-item>
        <el-form-item label="协议">
          <el-select v-model="storage.protocol" style="width: 220px" @change="onProtocolChange">
            <el-option label="本地 / UNC" value="local" />
            <el-option label="SMB" value="smb" />
            <el-option label="FTP" value="ftp" />
            <el-option label="FTPS" value="ftps" />
            <el-option label="SFTP" value="sftp" />
            <el-option label="WebDAV" value="webdav" />
          </el-select>
        </el-form-item>
        <template v-if="storage.protocol === 'local'">
          <el-form-item label="备份路径">
            <el-input v-model="storage.path" placeholder="例如 D:\svn-backups 或 \\nas\svn-bak" />
          </el-form-item>
        </template>
        <template v-else-if="storage.protocol === 'webdav'">
          <el-form-item label="地址">
            <el-input v-model="storage.path" placeholder="https://dav.example.com/backups" />
          </el-form-item>
          <el-form-item label="用户名"><el-input v-model="storage.username" placeholder="可选" /></el-form-item>
          <el-form-item label="密码"><el-input v-model="storage.password" type="password" show-password :placeholder="passwordHint" /></el-form-item>
          <el-form-item v-if="isHTTPS" label="证书">
            <el-checkbox v-model="storage.insecure_tls">忽略 TLS 证书校验</el-checkbox>
          </el-form-item>
        </template>
        <template v-else>
          <el-form-item label="主机"><el-input v-model="storage.host" placeholder="例如 nas.local 或 192.168.1.10" /></el-form-item>
          <el-form-item label="端口"><el-input-number v-model="storage.port" :min="1" :max="65535" /></el-form-item>
          <el-form-item v-if="storage.protocol === 'smb'" label="共享名"><el-input v-model="storage.share" placeholder="例如 svn-bak" /></el-form-item>
          <el-form-item v-if="storage.protocol === 'smb'" label="域"><el-input v-model="storage.domain" placeholder="可选" /></el-form-item>
          <el-form-item label="远程目录">
            <el-input v-model="storage.path" :placeholder="storage.protocol === 'smb' ? '共享内的子目录，可留空' : '例如 /backups 或 backups'" />
          </el-form-item>
          <el-form-item label="用户名"><el-input v-model="storage.username" :placeholder="storage.protocol === 'ftp' || storage.protocol === 'ftps' ? '留空则使用匿名' : ''" /></el-form-item>
          <el-form-item label="密码"><el-input v-model="storage.password" type="password" show-password :placeholder="passwordHint" /></el-form-item>
          <el-form-item v-if="storage.protocol === 'ftps'" label="证书">
            <el-checkbox v-model="storage.insecure_tls">忽略 TLS 证书校验</el-checkbox>
          </el-form-item>
        </template>
      </el-form>
      <template #footer>
        <el-button :loading="testing" @click="testStorage">测试连接</el-button>
        <el-button @click="dlg = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveStorage">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import http from '../api'
import { isAdmin } from '../store'
import PageHead from '../components/PageHead.vue'
import BackupTable from '../components/BackupTable.vue'

const repos = ref([])
const repoId = ref(null)
const list = ref([])
const total = ref(0)
const page = ref(1)
const storages = ref([])
const dlg = ref(false)
const editingId = ref(0)
const testing = ref(false)
const saving = ref(false)
const storage = reactive(emptyStorage())

const passwordHint = computed(() => (storage.has_password ? '留空则保持原密码' : ''))
const isHTTPS = computed(() => String(storage.path || '').startsWith('https://'))

function emptyStorage() {
  return {
    name: '',
    protocol: 'local',
    path: '',
    host: '',
    port: 0,
    share: '',
    domain: '',
    username: '',
    password: '',
    has_password: false,
    insecure_tls: false,
  }
}

function protocolLabel(protocol) {
  return { local: '本地 / UNC', smb: 'SMB', ftp: 'FTP', ftps: 'FTPS', sftp: 'SFTP', webdav: 'WebDAV' }[protocol] || protocol
}

function defaultPort(protocol) {
  return { smb: 445, ftp: 21, ftps: 21, sftp: 22, webdav: 80, local: 0 }[protocol] || 0
}

function onProtocolChange() {
  storage.port = defaultPort(storage.protocol)
  storage.password = ''
  storage.path = ''
  storage.host = ''
  storage.share = ''
  storage.domain = ''
  storage.username = ''
  storage.insecure_tls = false
}

function applyStorage(d) {
  Object.assign(storage, emptyStorage(), {
    name: d.name || '',
    protocol: d.protocol || 'local',
    path: d.path || '',
    host: d.host || '',
    port: d.port || defaultPort(d.protocol || 'local'),
    share: d.share || '',
    domain: d.domain || '',
    username: d.username || '',
    has_password: !!d.has_password,
    insecure_tls: !!d.insecure_tls,
  })
}

function payload() {
  return {
    id: editingId.value || undefined,
    name: storage.name,
    protocol: storage.protocol,
    path: storage.path,
    host: storage.host,
    port: storage.port,
    share: storage.share,
    domain: storage.domain,
    username: storage.username,
    password: storage.password,
    insecure_tls: storage.insecure_tls,
  }
}

async function loadStorages() {
  const d = await http.get('/backups/storage')
  storages.value = d.list || []
}

function openCreate() {
  editingId.value = 0
  applyStorage(emptyStorage())
  dlg.value = true
}

function openEdit(row) {
  editingId.value = row.id
  applyStorage(row)
  dlg.value = true
}

async function testStorage() {
  testing.value = true
  try {
    await http.post('/backups/storage/test', payload())
    ElMessage.success('备份路径可用')
  } finally {
    testing.value = false
  }
}

async function saveStorage() {
  saving.value = true
  try {
    if (editingId.value) await http.put(`/backups/storage/${editingId.value}`, payload())
    else await http.post('/backups/storage', payload())
    ElMessage.success('备份路径已保存')
    dlg.value = false
    await loadStorages()
  } finally {
    saving.value = false
  }
}

async function setDefault(row) {
  await http.post(`/backups/storage/${row.id}/default`)
  ElMessage.success('已设为默认路径')
  await loadStorages()
}

async function removeStorage(row) {
  if (row.is_default) return
  await ElMessageBox.confirm(`删除备份路径「${row.name}」后，使用该路径的仓库备份将失败并停止。默认路径不能删除。`, '删除备份路径', { type: 'warning' })
  await http.delete(`/backups/storage/${row.id}`)
  ElMessage.success('备份路径已删除')
  await loadStorages()
}

async function load(p) {
  if (p) page.value = p
  const d = await http.get('/backups', { params: { repo_id: repoId.value || undefined, page: page.value, size: 20 } })
  list.value = d.list
  total.value = d.total
}
onMounted(async () => {
  repos.value = await http.get('/repos')
  await loadStorages()
  load()
})
</script>

<style scoped>
.storage-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}
.storage-form {
  max-width: 760px;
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
</style>
