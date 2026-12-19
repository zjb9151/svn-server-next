<template>
  <el-card>
    <el-tabs v-model="tab">
      <el-tab-pane label="SVN 账号" name="accounts">
        <div class="toolbar">
          <el-input v-model="keyword" placeholder="搜索用户名/姓名/邮箱" clearable style="width: 240px" prefix-icon="Search" @change="loadAccounts" />
          <span class="spacer" />
          <el-button v-if="isAdmin" type="primary" icon="Plus" @click="openAcc()">新增账号</el-button>
        </div>
        <el-table :data="accounts">
          <el-table-column label="用户名" prop="username" width="140" />
          <el-table-column label="姓名" prop="full_name" width="120" />
          <el-table-column label="邮箱" prop="email" min-width="160" />
          <el-table-column label="分组" min-width="160">
            <template #default="{ row }"><el-tag v-for="g in row.groups" :key="g.id" size="small" style="margin-right: 4px">{{ g.name }}</el-tag></template>
          </el-table-column>
          <el-table-column label="状态" width="80">
            <template #default="{ row }"><el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '启用' : '禁用' }}</el-tag></template>
          </el-table-column>
          <el-table-column label="密码修改时间" width="160"><template #default="{ row }">{{ fmtTime(row.password_at) }}</template></el-table-column>
          <el-table-column label="备注" prop="remark" show-overflow-tooltip />
          <el-table-column label="操作" width="170" v-if="isAdmin">
            <template #default="{ row }">
              <el-button link type="primary" @click="openAcc(row)">编辑</el-button>
              <el-button link type="primary" @click="toggleAcc(row)">{{ row.enabled ? '禁用' : '启用' }}</el-button>
              <el-button link type="danger" @click="removeAcc(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="分组" name="groups">
        <div class="toolbar">
          <span class="spacer" />
          <template v-if="isAdmin">
            <el-button @click="openBatch">批量授权</el-button>
            <el-button type="primary" icon="Plus" @click="openGroup()">新增分组</el-button>
          </template>
        </div>
        <el-table :data="groups">
          <el-table-column label="分组名" prop="name" width="160" />
          <el-table-column label="描述" prop="description" min-width="160" />
          <el-table-column label="成员" min-width="260">
            <template #default="{ row }"><el-tag v-for="m in row.members" :key="m.id" size="small" type="info" style="margin-right: 4px">{{ m.username }}</el-tag></template>
          </el-table-column>
          <el-table-column label="操作" width="130" v-if="isAdmin">
            <template #default="{ row }">
              <el-button link type="primary" @click="openGroup(row)">编辑</el-button>
              <el-button link type="danger" @click="removeGroup(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="平台管理员" name="admins" v-if="isAdmin" lazy>
        <div class="toolbar">
          <span class="muted">Web 管理平台登录账号（与 SVN 账号相互独立）。只读角色仅能查看。</span>
          <span class="spacer" />
          <el-button type="primary" icon="Plus" @click="openAdmin()">新增管理员</el-button>
        </div>
        <el-table :data="admins">
          <el-table-column label="用户名" prop="username" width="160" />
          <el-table-column label="角色" width="100"><template #default="{ row }">{{ row.role === 'admin' ? '管理员' : '只读' }}</template></el-table-column>
          <el-table-column label="状态" width="80"><template #default="{ row }">{{ row.enabled ? '启用' : '禁用' }}</template></el-table-column>
          <el-table-column label="最后登录" min-width="200">
            <template #default="{ row }">{{ fmtTime(row.last_login_at) }} {{ row.last_login_ip }}</template>
          </el-table-column>
          <el-table-column label="操作" width="130">
            <template #default="{ row }">
              <el-button link type="primary" @click="openAdmin(row)">编辑</el-button>
              <el-button link type="danger" @click="removeAdmin(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>
    </el-tabs>
  </el-card>

  <el-dialog v-model="accDlg" :title="acc.id ? '编辑账号' : '新增账号'" width="500px">
    <el-form :model="acc" label-width="80px">
      <el-form-item label="用户名"><el-input v-model="acc.username" :disabled="!!acc.id" /></el-form-item>
      <el-form-item label="密码">
        <el-input v-model="acc.password" type="password" show-password :placeholder="acc.id ? '留空则不修改' : '至少 8 位'" />
      </el-form-item>
      <el-form-item label="姓名"><el-input v-model="acc.full_name" /></el-form-item>
      <el-form-item label="邮箱"><el-input v-model="acc.email" /></el-form-item>
      <el-form-item label="分组">
        <el-select v-model="acc.group_ids" multiple style="width: 100%">
          <el-option v-for="g in groups" :key="g.id" :value="g.id" :label="g.name" />
        </el-select>
      </el-form-item>
      <el-form-item label="启用"><el-switch v-model="acc.enabled" /></el-form-item>
      <el-form-item label="备注"><el-input v-model="acc.remark" /></el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="accDlg = false">取消</el-button>
      <el-button type="primary" @click="saveAcc">保存</el-button>
    </template>
  </el-dialog>

  <el-dialog v-model="grpDlg" :title="grp.id ? '编辑分组' : '新增分组'" width="500px">
    <el-form :model="grp" label-width="80px">
      <el-form-item label="分组名"><el-input v-model="grp.name" /></el-form-item>
      <el-form-item label="描述"><el-input v-model="grp.description" /></el-form-item>
      <el-form-item label="成员">
        <el-select v-model="grp.member_ids" multiple filterable style="width: 100%">
          <el-option v-for="a in accounts" :key="a.id" :value="a.id" :label="a.username + (a.full_name ? ` (${a.full_name})` : '')" />
        </el-select>
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="grpDlg = false">取消</el-button>
      <el-button type="primary" @click="saveGroup">保存</el-button>
    </template>
  </el-dialog>

  <el-dialog v-model="batchDlg" title="批量授权" width="520px">
    <el-form :model="batch" label-width="80px">
      <el-form-item label="分组">
        <el-select v-model="batch.group_ids" multiple style="width: 100%"><el-option v-for="g in groups" :key="g.id" :value="g.id" :label="g.name" /></el-select>
      </el-form-item>
      <el-form-item label="仓库">
        <el-select v-model="batch.repo_ids" multiple filterable style="width: 100%"><el-option v-for="r in repos" :key="r.id" :value="r.id" :label="r.name" /></el-select>
      </el-form-item>
      <el-form-item label="路径"><el-input v-model="batch.path" /></el-form-item>
      <el-form-item label="权限">
        <el-radio-group v-model="batch.access">
          <el-radio value="rw">读写</el-radio><el-radio value="r">只读</el-radio><el-radio value="none">无权限</el-radio>
        </el-radio-group>
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="batchDlg = false">取消</el-button>
      <el-button type="primary" @click="saveBatch">授权</el-button>
    </template>
  </el-dialog>

  <el-dialog v-model="admDlg" :title="adm.id ? '编辑管理员' : '新增管理员'" width="440px">
    <el-form :model="adm" label-width="80px">
      <el-form-item label="用户名"><el-input v-model="adm.username" :disabled="!!adm.id" /></el-form-item>
      <el-form-item label="密码"><el-input v-model="adm.password" type="password" show-password :placeholder="adm.id ? '留空则不修改' : '至少 8 位'" /></el-form-item>
      <el-form-item label="角色">
        <el-radio-group v-model="adm.role"><el-radio value="admin">管理员</el-radio><el-radio value="viewer">只读</el-radio></el-radio-group>
      </el-form-item>
      <el-form-item label="启用"><el-switch v-model="adm.enabled" /></el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="admDlg = false">取消</el-button>
      <el-button type="primary" @click="saveAdmin">保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import http, { fmtTime } from '../api'
import { isAdmin } from '../store'

const tab = ref('accounts')
const keyword = ref('')
const accounts = ref([])
const groups = ref([])
const admins = ref([])
const repos = ref([])
const accDlg = ref(false)
const acc = reactive({})
const grpDlg = ref(false)
const grp = reactive({})
const batchDlg = ref(false)
const batch = reactive({})
const admDlg = ref(false)
const adm = reactive({})

const loadAccounts = async () => (accounts.value = await http.get('/accounts', { params: { keyword: keyword.value } }))
const loadGroups = async () => (groups.value = await http.get('/groups'))
const loadAdmins = async () => (admins.value = await http.get('/admins'))

function openAcc(row) {
  Object.assign(acc, row
    ? { id: row.id, username: row.username, password: '', full_name: row.full_name, email: row.email, remark: row.remark, enabled: row.enabled, group_ids: row.groups.map((g) => g.id) }
    : { id: 0, username: '', password: '', full_name: '', email: '', remark: '', enabled: true, group_ids: [] })
  accDlg.value = true
}
async function saveAcc() {
  if (acc.id) await http.put(`/accounts/${acc.id}`, acc)
  else await http.post('/accounts', acc)
  ElMessage.success('已保存，svn:// 与 http(s) 同步生效')
  accDlg.value = false
  loadAccounts()
  loadGroups()
}
async function toggleAcc(row) {
  await http.put(`/accounts/${row.id}`, { username: row.username, full_name: row.full_name, email: row.email, remark: row.remark, enabled: !row.enabled, group_ids: row.groups.map((g) => g.id) })
  loadAccounts()
}
async function removeAcc(row) {
  await ElMessageBox.confirm(`删除账号 ${row.username}？其路径权限也会一并删除。`, '确认', { type: 'warning' })
  await http.delete(`/accounts/${row.id}`)
  loadAccounts()
  loadGroups()
}
function openGroup(row) {
  Object.assign(grp, row
    ? { id: row.id, name: row.name, description: row.description, member_ids: (row.members || []).map((m) => m.id) }
    : { id: 0, name: '', description: '', member_ids: [] })
  grpDlg.value = true
}
async function saveGroup() {
  if (grp.id) await http.put(`/groups/${grp.id}`, grp)
  else await http.post('/groups', grp)
  ElMessage.success('已保存')
  grpDlg.value = false
  loadGroups()
  loadAccounts()
}
async function removeGroup(row) {
  await ElMessageBox.confirm(`删除分组 ${row.name}？其路径权限也会一并删除。`, '确认', { type: 'warning' })
  await http.delete(`/groups/${row.id}`)
  loadGroups()
  loadAccounts()
}
async function openBatch() {
  repos.value = await http.get('/repos')
  Object.assign(batch, { group_ids: [], repo_ids: [], path: '/', access: 'r' })
  batchDlg.value = true
}
async function saveBatch() {
  await http.post('/permissions/batch', batch)
  ElMessage.success('授权完成')
  batchDlg.value = false
}
function openAdmin(row) {
  Object.assign(adm, row ? { id: row.id, username: row.username, password: '', role: row.role, enabled: row.enabled } : { id: 0, username: '', password: '', role: 'admin', enabled: true })
  admDlg.value = true
}
async function saveAdmin() {
  if (adm.id) await http.put(`/admins/${adm.id}`, adm)
  else await http.post('/admins', adm)
  ElMessage.success('已保存')
  admDlg.value = false
  loadAdmins()
}
async function removeAdmin(row) {
  await ElMessageBox.confirm(`删除管理员 ${row.username}？`, '确认', { type: 'warning' })
  await http.delete(`/admins/${row.id}`)
  loadAdmins()
}
watch(tab, (t) => t === 'admins' && loadAdmins())
onMounted(() => {
  loadAccounts()
  loadGroups()
})
</script>
