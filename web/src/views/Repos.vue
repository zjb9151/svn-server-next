<template>
  <div>
    <PageHead title="仓库管理" sub="让每一次修改，都有迹可循。">
      <template v-if="isAdmin">
        <el-button type="primary" icon="Plus" @click="openCreate">新建仓库</el-button>
      </template>
    </PageHead>

    <div class="stats">
      <div class="panel stat">
        <div>
          <div class="stat-k">托管仓库</div>
          <div class="stat-v">{{ list.length }}</div>
        </div>
        <div class="icon-tile"><el-icon><Folder /></el-icon></div>
      </div>
      <div class="panel stat">
        <div>
          <div class="stat-k">SVN 账户</div>
          <div class="stat-v">{{ overview?.accounts ?? '-' }}</div>
        </div>
        <div class="icon-tile green"><el-icon><User /></el-icon></div>
      </div>
      <div class="panel stat">
        <div style="min-width: 0">
          <div class="stat-k">连接协议</div>
          <div v-if="baseProtocols.length" class="stat-v small base-proto">
            <div v-for="(p, i) in baseProtocols" :key="i" class="base-proto-row" :title="p.label + ': ' + p.addr">
              <span class="protocol-dot" :class="`dot-${p.label}`"></span>
              <span class="base-proto-addr mono">{{ p.addr }}</span>
            </div>
          </div>
          <div v-else class="stat-v small"><span>未启用</span></div>
        </div>
        <div class="icon-tile yellow"><el-icon><Link /></el-icon></div>
      </div>
    </div>

    <div class="panel root-bar">
      <div class="root-info">
        <div class="stat-k">仓库存储目录</div>
        <span class="chip mono">{{ reposDir || '-' }}</span>
      </div>
      <div v-if="svnPort" class="port">
        <span class="stat-k">SVN 端口</span>
        <b class="mono">{{ svnPort }}</b>
      </div>
      <span class="spacer" />
      <el-button v-if="isAdmin" plain size="small" @click="$router.push('/settings')">修改存储目录 →</el-button>
    </div>

    <div class="section-title">
      <h3>我的仓库</h3>
      <span class="count-pill">{{ shown.length }} 个仓库</span>
      <span class="spacer" />
      <el-button v-if="isAdmin" size="small" @click="importRepos">扫描已有仓库</el-button>
      <el-input v-model="keyword" size="small" placeholder="搜索仓库名称..." clearable style="width: 200px" />
    </div>

    <div v-loading="loading" class="grid">
      <div v-for="r in shown" :key="r.id" class="panel repo">
        <div class="repo-top">
          <div class="icon-tile"><el-icon><Folder /></el-icon></div>
          <span class="spacer" />
          <el-switch v-if="isAdmin" :model-value="r.enabled" size="small" @change="toggle(r)" />
          <span class="chip" :class="r.enabled ? 'ok' : ''">{{ r.enabled ? '已启用' : '已停用' }}</span>
          <span class="chip">{{ fmtSize(r.size) }}</span>
          <el-tooltip v-if="r.error" :content="r.error"><span class="chip danger">异常</span></el-tooltip>
          <span v-else class="chip">r{{ r.revision }}</span>
        </div>
        <router-link :to="`/repos/${r.id}`" class="repo-name">{{ r.name }}</router-link>
        <div class="repo-desc">{{ r.description || 'SUBVERSION REPOSITORY' }}</div>
        <div class="addr">
          <div v-if="getProtocolLines(r).length" class="repo-proto">
            <div v-for="(p, i) in getProtocolLines(r)" :key="i" class="repo-proto-row" :title="p.url">
              <span class="protocol-dot" :class="`dot-${p.label}`"></span>
              <span class="repo-proto-addr">{{ p.url }}</span>
              <el-icon class="copy-icon" @click="copy(p.url)"><CopyDocument /></el-icon>
            </div>
          </div>
          <span v-else>未开放访问协议</span>
        </div>
        <div class="repo-foot">
          <router-link :to="`/repos/${r.id}`" class="go">浏览仓库 →</router-link>
          <span class="spacer" />
          <template v-if="isAdmin">
            <el-button link @click="$router.push(`/repos/${r.id}/perms`)">访问权限</el-button>
            <el-button link @click="rename(r)">改名</el-button>
            <el-button link type="danger" @click="openDelete(r)">删除</el-button>
          </template>
        </div>
      </div>
      <div v-if="!loading && !shown.length" class="empty-box">{{ keyword ? '没有匹配的仓库。' : '还没有仓库，点击右上角「新建仓库」开始。' }}</div>
    </div>

    <el-dialog v-model="createDlg" title="新建仓库" width="480px">
      <el-form :model="form" label-width="90px">
        <el-form-item label="仓库名称"><el-input v-model="form.name" placeholder="字母、数字、_ . -" /></el-form-item>
        <el-form-item label="描述"><el-input v-model="form.description" /></el-form-item>
        <el-form-item label="标准结构"><el-switch v-model="form.layout" /> <span class="muted" style="margin-left: 8px">创建 trunk / branches / tags</span></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createDlg = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="create">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="scanDlg" title="扫描已有仓库" width="800px" @close="resetScan">
      <div v-if="scanStep === 'select'" style="display: flex; flex-direction: column; gap: 16px">
        <div>
          <label style="display: block; margin-bottom: 8px; font-weight: 500">扫描目录</label>
          <el-input v-model="scanDir" placeholder="仓库所在目录，留空则使用默认目录" :append="scanning ? '扫描中...' : '扫描'">
            <template #append>
              <el-button @click="scanRepos" :loading="scanning" :icon="scanning ? 'Loading' : 'Search'">扫描</el-button>
            </template>
          </el-input>
          <p class="muted" style="margin-top: 8px">默认目录：{{ reposDir }}</p>
        </div>
      </div>

      <div v-if="scanStep === 'results'" style="display: flex; flex-direction: column; gap: 16px">
        <el-alert title="扫描完成" :description="`找到 ${scanResult.found?.length || 0} 个仓库`" type="success" />
        
        <div v-if="scanResult.found?.length">
          <label style="display: block; margin-bottom: 8px; font-weight: 500">发现的仓库 ({{ scanResult.found.length }})</label>
          <el-table :data="scanResult.found" size="small" max-height="320">
            <el-table-column label="名称" prop="name" width="160" />
            <el-table-column label="路径" prop="path" show-overflow-tooltip />
            <el-table-column label="导入方式" width="190">
              <template #default="{ row }">
                <el-select
                  v-if="!isSkipped(row) && row.outside"
                  v-model="modes[row.name]"
                  size="small"
                  :disabled="!!importing"
                >
                  <el-option label="复制到当前仓储目录" value="copy" />
                  <el-option label="维持原有仓储目录" value="keep" />
                </el-select>
                <span v-else-if="isSkipped(row)" class="muted">{{ scanResult.existing.includes(row.name) ? '已存在' : '异常' }}</span>
                <span v-else class="muted">已在存储目录</span>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="80">
              <template #default="{ row }">
                <el-button v-if="!isSkipped(row)" link size="small" @click="renameRepo(row)">改名</el-button>
                <span v-else class="muted">-</span>
              </template>
            </el-table-column>
          </el-table>
        </div>

        <div v-if="hasOutside">
          <el-alert type="info" :show-icon="true">
            <template #title>部分仓库不在当前存储目录</template>
            <div style="font-size: 12px; line-height: 1.7">
              选择「复制到当前仓储目录」会按现有逻辑把仓库复制/移动到 <span class="mono">{{ reposDir }}</span>；
              选择「维持原有仓储目录」只把仓库纳入管理，不移动数据（会在存储目录创建指向原目录的链接）。
            </div>
          </el-alert>
        </div>

        <div v-if="scanResult.existing?.length">
          <el-alert type="info" :description="`已登记的仓库：${scanResult.existing.join('、')}`" />
        </div>

        <div v-if="scanResult.failed?.length">
          <el-alert type="warning" title="导入失败" show-icon>
            <ul style="margin: 8px 0 0 0; padding-left: 20px; font-size: 12px">
              <li v-for="err in scanResult.failed" :key="err.name">
                <b>{{ err.name }}</b>: {{ err.reason }}
              </li>
            </ul>
          </el-alert>
        </div>
      </div>

      <div v-if="scanStep === 'importing'" style="text-align: center; padding: 40px 0">
        <el-progress type="circle" :percentage="Math.round((importProgress / scanResult.found.length) * 100)" />
        <p style="margin-top: 16px; color: var(--text-2)">正在导入: {{ importProgress }} / {{ scanResult.found.length }}</p>
      </div>

      <template #footer>
        <el-button v-if="scanStep === 'select'" @click="scanDlg = false">取消</el-button>
        <template v-if="scanStep === 'results'">
          <el-button @click="scanStep = 'select'">重新扫描</el-button>
          <el-button type="primary" :loading="importing" @click="startImport">导入仓库</el-button>
          <el-button @click="scanDlg = false">关闭</el-button>
        </template>
        <template v-if="scanStep === 'importing'">
          <el-button disabled>导入中...</el-button>
        </template>
      </template>
    </el-dialog>

    <RepoDelete v-model="delDlg" :repo="delRow" @deleted="load" />
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import http, { fmtSize, copyText } from '../api'
import { isAdmin, ui, loadOverview } from '../store'
import PageHead from '../components/PageHead.vue'
import RepoDelete from '../components/RepoDelete.vue'

const route = useRoute()
const list = ref([])
const loading = ref(false)
const keyword = ref(route.query.q || '')
const overview = ref(null)
const reposDir = ref('')
const createDlg = ref(false)
const saving = ref(false)
const form = reactive({ name: '', description: '', layout: true })
const delDlg = ref(false)
const delRow = ref(null)
const scanDlg = ref(false)
const scanStep = ref('select') // select | results | importing
const scanDir = ref('')
const scanning = ref(false)
const importing = ref(false)
const scanResult = ref({ found: [], imported: [], existing: [], failed: [] })
const importProgress = ref(0)
const renameMap = ref({}) // map of original name to new name
// How each repository found outside the configured repos_dir should be imported:
// 'copy' moves a copy into repos_dir (the historical behaviour), 'keep' registers it in
// place and only links it into repos_dir.
const modes = reactive({})

const shown = computed(() => {
  const k = keyword.value.trim().toLowerCase()
  return k ? list.value.filter((r) => r.name.toLowerCase().includes(k) || (r.description || '').toLowerCase().includes(k)) : list.value
})
const svnPort = computed(() => ui.services.find((s) => s.name === 'svnserve' && s.enabled)?.ports?.[0]?.port)
// Base URLs of the enabled protocols, each rendered with a coloured dot instead of "svn:"/"http:" text.
const baseProtocols = computed(() => {
  const r = list.value.find((x) => x.svn_url || x.http_url || x.https_url)
  if (!r) return []
  const out = []
  for (const [label, url] of [
    ['svn', r.svn_url],
    ['http', r.http_url],
    ['https', r.https_url],
  ]) {
    if (url) out.push({ label, addr: url.slice(0, url.length - r.name.length - 1) })
  }
  return out
})

// Full checkout URL of every enabled protocol; it already includes the repository name.
const getProtocolLines = (r) => {
  const protocols = []
  if (r.svn_url) protocols.push({ label: 'svn', url: r.svn_url })
  if (r.http_url) protocols.push({ label: 'http', url: r.http_url })
  if (r.https_url) protocols.push({ label: 'https', url: r.https_url })
  return protocols
}

// A scanned repository is skipped when it is already registered or failed validation.
const isSkipped = (row) =>
  scanResult.value.existing.includes(row.name) || scanResult.value.failed.some((x) => x.name === row.name)

// Whether the scan found repositories outside the configured repos_dir, which need a
// copy-or-keep decision before they can be imported.
const hasOutside = computed(() =>
  (scanResult.value.found || []).some((r) => r.outside && !isSkipped(r)),
)

async function load() {
  loading.value = true
  try {
    list.value = await http.get('/repos')
    ui.repoCount = list.value.length
  } finally {
    loading.value = false
  }
}
function openCreate() {
  Object.assign(form, { name: '', description: '', layout: true })
  createDlg.value = true
}
async function create() {
  saving.value = true
  try {
    await http.post('/repos', form)
    ElMessage.success('仓库已创建')
    createDlg.value = false
    load()
  } finally {
    saving.value = false
  }
}
async function importRepos() {
  scanDlg.value = true
  scanStep.value = 'select'
  scanDir.value = ''
  scanResult.value = { found: [], imported: [], existing: [], failed: [] }
  renameMap.value = {}
  for (const k of Object.keys(modes)) delete modes[k]
}

async function scanRepos() {
  scanning.value = true
  try {
    scanResult.value = await http.post('/repos/scan', { dir: scanDir.value.trim() || '' })
    for (const k of Object.keys(modes)) delete modes[k]
    // Repositories outside repos_dir default to copying, matching the previous behaviour.
    for (const r of scanResult.value.found || []) modes[r.name] = 'copy'
    scanStep.value = 'results'
  } finally {
    scanning.value = false
  }
}

async function renameRepo(repo) {
  const { value } = await ElMessageBox.prompt('新的仓库名称', `重命名 "${repo.name}"`, { 
    inputValue: renameMap.value[repo.name] || repo.name 
  })
  if (!value) return
  renameMap.value[repo.name] = value
}

async function startImport() {
  // Filter out existing and failed repos
  const toImport = scanResult.value.found.filter(r => 
    !scanResult.value.existing.includes(r.name) && 
    !scanResult.value.failed.some(x => x.name === r.name)
  )
  
  if (!toImport.length) {
    ElMessage.warning('没有可导入的仓库')
    return
  }

  scanStep.value = 'importing'
  importing.value = true
  importProgress.value = 0
  
  try {
    for (const repo of toImport) {
      const newName = renameMap.value[repo.name] || repo.name
      // Repositories outside repos_dir either move a copy into <repos_dir>/<newName>
      // (default) or stay in place and are only linked into repos_dir when the admin
      // chose "保留原目录".
      await http.post('/repos', {
        name: newName,
        description: '',
        layout: false,
        path: repo.path,
        keep_in_place: repo.outside && modes[repo.name] === 'keep',
      })
      importProgress.value++
    }
    ElMessage.success(`已导入 ${importProgress.value} 个仓库`)
    scanDlg.value = false
    load()
  } catch (err) {
    ElMessageBox.alert(err.message || '导入失败', '错误')
  } finally {
    importing.value = false
  }
}

function resetScan() {
  scanStep.value = 'select'
  scanDir.value = ''
  scanResult.value = { found: [], imported: [], existing: [], failed: [] }
  renameMap.value = {}
  for (const k of Object.keys(modes)) delete modes[k]
  importProgress.value = 0
}
async function toggle(row) {
  await http.put(`/repos/${row.id}`, { enabled: !row.enabled })
  load()
}
async function rename(row) {
  const { value } = await ElMessageBox.prompt('新的仓库名称（检出地址会随之改变）', '重命名仓库', { inputValue: row.name })
  if (!value || value === row.name) return
  await http.post(`/repos/${row.id}/rename`, { name: value })
  ElMessage.success('已重命名')
  load()
}
function openDelete(row) {
  delRow.value = row
  delDlg.value = true
}
async function copy(t) {
  if (await copyText(t)) ElMessage.success('已复制')
  else ElMessage.error('复制失败，请手动选择地址复制')
}
onMounted(async () => {
  load()
  if (route.query.create && isAdmin.value) openCreate()
  overview.value = await loadOverview()
  if (isAdmin.value) {
    const s = await http.get('/system/settings', { silent: true }).catch(() => null)
    reposDir.value = s?.config?.storage?.repos_dir || ''
  }
})
</script>

<style scoped>
.stats {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 16px;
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
}
.stat-v.small {
  font-size: 15px;
  line-height: 1.6;
}
.base-proto {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.base-proto-row {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}
.base-proto-row .protocol-dot {
  width: 8px;
  height: 8px;
  flex: 0 0 auto;
}
.base-proto-addr {
  font-size: 13px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.icon-tile.green {
  background: #e6f8ee;
  color: #18a35c;
  border-color: #c4ebd5;
}
.icon-tile.yellow {
  background: #fff6dc;
  color: #d39b00;
  border-color: #f6e4a8;
}
.root-bar {
  display: flex;
  align-items: center;
  gap: 20px;
  border-left: 3px solid var(--brand);
  padding: 14px 20px;
}
.root-info {
  min-width: 0;
  flex: 0 1 auto;
}
.root-bar .stat-k {
  margin-bottom: 4px;
}
.addr {
  display: block;
  margin: 8px 0 12px;
  padding: 8px 10px;
}
.repo-proto {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}
.repo-proto-row {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  line-height: 1.6;
}
.repo-proto-row .protocol-dot {
  width: 8px;
  height: 8px;
  flex: 0 0 8px;
  overflow: visible;
}
.repo-proto-addr {
  flex: 1;
  min-width: 0;
  font-family: Consolas, 'JetBrains Mono', Menlo, monospace;
  font-size: 12px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.copy-icon {
  cursor: pointer;
  color: var(--text-2);
  transition: color 0.2s;
}
.copy-icon:hover {
  color: var(--brand);
}
.protocol-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}
.protocol-dot.dot-svn {
  background: #0a86cf;
}
.protocol-dot.dot-http {
  background: #18a35c;
}
.protocol-dot.dot-https {
  background: #d39b00;
}
.port {
  display: inline-flex;
  align-items: baseline;
  gap: 8px;
  text-align: left;
  flex-shrink: 0;
  white-space: nowrap;
  padding-left: 20px;
  border-left: 1px solid var(--line);
}
.port .stat-k {
  margin-bottom: 0;
}

.spacer {
  flex: 1;
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  gap: 16px;
  min-height: 80px;
}
.repo {
  margin: 0;
  transition: box-shadow 0.2s, transform 0.2s;
}
.repo:hover {
  box-shadow: 0 10px 28px rgba(15, 50, 80, 0.1);
  transform: translateY(-2px);
}
.repo-top {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 14px;
}
.repo-name {
  display: block;
  font-size: 17px;
  font-weight: 700;
  color: var(--text);
}
.repo-desc {
  font-size: 10px;
  letter-spacing: 0.6px;
  color: #8a97a5;
  margin: 4px 0 14px;
  text-transform: uppercase;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.repo-foot {
  display: flex;
  align-items: center;
  margin-top: 16px;
  font-size: 12px;
}
.repo-foot .el-button {
  font-size: 12px;
  color: var(--text-2);
}
.repo-foot .el-button--danger {
  color: #e5484d;
}
.go {
  font-weight: 600;
  font-size: 12px;
}
</style>
