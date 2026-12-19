<template>
  <div>
    <PageHead title="SVN 账户" sub="管理用于 SVN 客户端连接和提交的独立账户。">
      <el-button v-if="isAdmin" type="primary" icon="Plus" @click="openAcc()">新建账户</el-button>
    </PageHead>

    <div class="notice panel">
      <el-icon style="color: var(--brand); margin-right: 8px"><InfoFilled /></el-icon>
      SVN 账户用于客户端检出、更新和提交，与 Web 管理员账户独立。创建账户和用户组后，再在仓库的「访问权限」中授予读取或读写权限。
    </div>

    <div class="section-title">
      <h3>客户端账户</h3>
      <span class="count-pill">{{ accounts.length }} 个账户</span>
      <span class="spacer" />
      <el-input v-model="keyword" size="small" placeholder="搜索用户名/姓名/邮箱" clearable style="width: 220px" prefix-icon="Search" @change="loadAccounts" />
      <el-button v-if="isAdmin" link type="primary" size="small" @click="openBatch">按仓库批量授权</el-button>
    </div>
    <div class="panel" style="padding: 0; overflow: hidden">
      <el-table :data="accounts">
        <el-table-column label="账户名称" min-width="200">
          <template #default="{ row }">
            <div class="who">
              <span class="avatar">{{ row.username[0].toUpperCase() }}</span>
              <div>
                <b>{{ row.username }}</b>
                <div v-if="row.full_name || row.email" class="muted">{{ [row.full_name, row.email].filter(Boolean).join(' · ') }}</div>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="账户类型" width="130"><template #default><span class="chip brand">SVN 客户端</span></template></el-table-column>
        <el-table-column label="用户组" min-width="160">
          <template #default="{ row }">
            <span v-for="g in row.groups" :key="g.id" class="chip" style="margin-right: 4px">@{{ g.name }}</span>
            <span v-if="!row.groups?.length" class="muted">—</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }"><span class="chip" :class="row.enabled ? 'ok' : ''">{{ row.enabled ? '已启用' : '已停用' }}</span></template>
        </el-table-column>
        <el-table-column label="密码修改时间" width="170"><template #default="{ row }">{{ fmtTime(row.password_at) }}</template></el-table-column>
        <el-table-column label="操作" width="230" align="right" v-if="isAdmin">
          <template #default="{ row }">
            <el-button link type="primary" @click="openAcc(row, true)">修改密码</el-button>
            <el-button link type="primary" @click="openAcc(row)">编辑</el-button>
            <el-button link type="primary" @click="toggleAcc(row)">{{ row.enabled ? '停用' : '启用' }}</el-button>
            <el-button link type="danger" @click="removeAcc(row)">删除账户</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <div class="panel">
      <div class="panel-title">用户组</div>
      <div class="panel-sub">用户组在所有仓库共享。将 SVN 账户加入用户组，便于在各仓库中统一授权。</div>
      <el-button v-if="isAdmin" size="small" icon="Plus" @click="openGroup()">新建用户组</el-button>
      <div v-if="!groups.length" class="empty-box" style="margin-top: 12px">还没有用户组。创建用户组后，可以为一组账户在多个仓库中统一授权。</div>
      <div v-for="g in groups" :key="g.id" class="grp">
        <div class="grp-main">
          <b>@{{ g.name }}</b>
          <span v-if="g.description" class="muted" style="margin-left: 8px">{{ g.description }}</span>
          <div class="members">
            <span v-for="m in g.members" :key="m.id" class="chip">{{ m.username }}</span>
            <span v-if="!g.members?.length" class="muted">暂无成员</span>
          </div>
        </div>
        <template v-if="isAdmin">
          <el-button link type="primary" @click="openGroup(g)">编辑</el-button>
          <el-button link type="danger" @click="removeGroup(g)">删除</el-button>
        </template>
      </div>
    </div>

    <div v-if="isAdmin" class="panel">
      <div class="panel-title">Web 管理员</div>
      <div class="panel-sub">登录本管理平台的账户，与 SVN 账户相互独立。只读角色仅能查看。</div>
      <el-button size="small" icon="Plus" @click="openAdmin()">新建管理员</el-button>
      <el-table :data="admins" size="small" style="margin-top: 12px">
        <el-table-column label="用户名" prop="username" width="160" />
        <el-table-column label="角色" width="100"><template #default="{ row }">{{ row.role === 'admin' ? '管理员' : '只读' }}</template></el-table-column>
        <el-table-column label="状态" width="90"><template #default="{ row }"><span class="chip" :class="row.enabled ? 'ok' : ''">{{ row.enabled ? '已启用' : '已停用' }}</span></template></el-table-column>
        <el-table-column label="最后登录" min-width="200">
          <template #default="{ row }">{{ fmtTime(row.last_login_at) }} {{ row.last_login_ip }}</template>
        </el-table-column>
        <el-table-column label="操作" width="130" align="right">
          <template #default="{ row }">
            <el-button link type="primary" @click="openAdmin(row)">编辑</el-button>
            <el-button link type="danger" @click="removeAdmin(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>

  <el-dialog v-model="accDlg" :title="acc.pwOnly ? `修改密码 · ${acc.username}` : acc.id ? '编辑账户' : '新建账户'" width="500px">
    <el-form :model="acc" label-width="80px">
      <el-form-item v-if="!acc.pwOnly" label="用户名"><el-input v-model="acc.username" :disabled="!!acc.id" /></el-form-item>
      <el-form-item :label="acc.pwOnly ? '新密码' : '密码'">
        <el-input v-model="acc.password" type="password" show-password :placeholder="acc.pwOnly ? '至少 8 位' : acc.id ? '留空则不修改' : '至少 8 位'" />
      </el-form-item>
      <template v-if="!acc.pwOnly">
      <el-form-item label="姓名"><el-input v-model="acc.full_name" /></el-form-item>
      <el-form-item label="邮箱"><el-input v-model="acc.email" /></el-form-item>
      <el-form-item label="分组">
        <el-select v-model="acc.group_ids" multiple style="width: 100%">
          <el-option v-for="g in groups" :key="g.id" :value="g.id" :label="g.name" />
        </el-select>
      </el-form-item>
      <el-form-item label="启用"><el-switch v-model="acc.enabled" /></el-form-item>
      <el-form-item label="备注"><el-input v-model="acc.remark" /></el-form-item>
      </template>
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
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { InfoFilled } from '@element-plus/icons-vue'
import http, { fmtTime } from '../api'
import { isAdmin } from '../store'
import PageHead from '../components/PageHead.vue'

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

function openAcc(row, pwOnly = false) {
  Object.assign(acc, row
    ? { id: row.id, username: row.username, password: '', full_name: row.full_name, email: row.email, remark: row.remark, enabled: row.enabled, group_ids: row.groups.map((g) => g.id), pwOnly }
    : { pwOnly: false, id: 0, username: '', password: '', full_name: '', email: '', remark: '', enabled: true, group_ids: [] })
  accDlg.value = true
}
async function saveAcc() {
  if (acc.pwOnly && !acc.password) return ElMessage.warning('请输入新密码')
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
onMounted(() => {
  loadAccounts()
  loadGroups()
  if (isAdmin.value) loadAdmins()
})
</script>

<style scoped>
.notice {
  background: var(--brand-soft);
  border: 1px solid var(--brand-2);
  color: var(--text);
  border-radius: var(--radius);
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin-bottom: 16px;
}
.spacer {
  flex: 1;
}
.who {
  display: flex;
  align-items: center;
  gap: 10px;
}
.avatar {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  background: var(--brand-soft);
  color: var(--brand-2);
  display: flex;
  align-items: center;
  justify-content: center;
  font-weight: 700;
  font-size: 13px;
  flex-shrink: 0;
}
.who b {
  color: var(--text);
  font-weight: 600;
}
.grp {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 14px 0;
  border-bottom: 1px solid var(--line);
}
.grp:first-of-type {
  margin-top: 12px;
  border-top: 1px solid var(--line);
}
.grp:last-of-type {
  border-bottom: none;
}
.grp-main {
  flex: 1;
}
.grp-main b {
  font-weight: 700;
  color: var(--text);
}
.members {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: 8px;
}
.members .chip {
  font-size: 12px;
}
.muted {
  color: var(--text-2);
  font-size: 12px;
}
.panel-title {
  font-size: 14px;
  font-weight: 700;
  color: var(--text);
  margin-bottom: 8px;
}
.panel-sub {
  font-size: 12px;
  color: var(--text-2);
  margin-bottom: 12px;
}
.empty-box {
  padding: 32px;
  text-align: center;
  color: var(--text-2);
  font-size: 12px;
}
</style>