<template>
  <el-card>
    <div class="toolbar">
      <el-input v-model="keyword" placeholder="搜索仓库" clearable style="width: 240px" prefix-icon="Search" @change="load" />
      <span class="spacer" />
      <template v-if="isAdmin">
        <el-button @click="importRepos">导入已有仓库</el-button>
        <el-button type="primary" icon="Plus" @click="openCreate">新建仓库</el-button>
      </template>
    </div>
    <el-table :data="list" v-loading="loading">
      <el-table-column label="仓库名称" min-width="160">
        <template #default="{ row }">
          <router-link :to="`/repos/${row.id}`" style="font-weight: 500">{{ row.name }}</router-link>
          <div class="muted">{{ row.description }}</div>
        </template>
      </el-table-column>
      <el-table-column label="最新版本" width="100">
        <template #default="{ row }">
          <span v-if="!row.error">r{{ row.revision }}</span>
          <el-tooltip v-else :content="row.error"><el-tag type="danger" size="small">异常</el-tag></el-tooltip>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="90">
        <template #default="{ row }"><el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '启用' : '禁用' }}</el-tag></template>
      </el-table-column>
      <el-table-column label="检出地址" min-width="320">
        <template #default="{ row }">
          <div v-for="u in [row.svn_url, row.http_url, row.https_url].filter(Boolean)" :key="u" class="mono">
            {{ u }} <el-icon class="copy" @click="copy(u)"><CopyDocument /></el-icon>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="创建时间" width="170">
        <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="200" v-if="isAdmin">
        <template #default="{ row }">
          <el-button link type="primary" @click="$router.push(`/repos/${row.id}`)">详情</el-button>
          <el-button link type="primary" @click="toggle(row)">{{ row.enabled ? '禁用' : '启用' }}</el-button>
          <el-button link type="primary" @click="rename(row)">重命名</el-button>
          <el-button link type="danger" @click="openDelete(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>
  </el-card>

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

  <el-dialog v-model="delDlg" title="删除仓库" width="480px">
    <el-alert type="error" :closable="false" show-icon title="删除后仓库数据将被永久移除，无法恢复！" />
    <p>请输入仓库名称 <b>{{ delRow?.name }}</b> 确认：</p>
    <el-input v-model="delConfirm" />
    <el-checkbox v-model="delBackups" style="margin-top: 8px">同时删除该仓库的全部备份</el-checkbox>
    <template #footer>
      <el-button @click="delDlg = false">取消</el-button>
      <el-button type="danger" :disabled="delConfirm !== delRow?.name" @click="doDelete">确认删除</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import http, { fmtTime } from '../api'
import { isAdmin } from '../store'

const list = ref([])
const loading = ref(false)
const keyword = ref('')
const createDlg = ref(false)
const saving = ref(false)
const form = reactive({ name: '', description: '', layout: true })
const delDlg = ref(false)
const delRow = ref(null)
const delConfirm = ref('')
const delBackups = ref(false)

async function load() {
  loading.value = true
  try {
    list.value = await http.get('/repos', { params: { keyword: keyword.value } })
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
  const names = await http.post('/repos/import')
  ElMessage.success(names?.length ? `已导入：${names.join('、')}` : '没有发现未登记的仓库')
  load()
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
  delConfirm.value = ''
  delBackups.value = false
  delDlg.value = true
}
async function doDelete() {
  await http.delete(`/repos/${delRow.value.id}`, { data: { confirm: delConfirm.value, delete_backups: delBackups.value } })
  ElMessage.success('已删除')
  delDlg.value = false
  load()
}
function copy(t) {
  navigator.clipboard?.writeText(t)
  ElMessage.success('已复制')
}
onMounted(load)
</script>

<style scoped>
.copy {
  cursor: pointer;
  color: #409eff;
  vertical-align: middle;
}
</style>
