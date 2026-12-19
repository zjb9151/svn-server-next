<template>
  <div>
    <el-alert type="info" :closable="false" show-icon style="margin-bottom: 12px"
      title="权限按路径继承，子路径配置覆盖父路径；svn:// 与 http(s) 使用同一套规则。权限文件由平台自动生成，请勿手动修改。" />
    <div class="toolbar">
      <span class="spacer" />
      <el-button v-if="isAdmin" type="primary" icon="Plus" @click="openAdd()">添加权限</el-button>
    </div>
    <el-table :data="list" v-loading="loading" row-key="id">
      <el-table-column label="路径" prop="path" min-width="200">
        <template #default="{ row }"><span class="mono">{{ row.path }}</span></template>
      </el-table-column>
      <el-table-column label="对象" min-width="160">
        <template #default="{ row }">
          <el-tag size="small" :type="row.subject_type === 'group' ? 'warning' : row.subject_type === 'all' ? 'info' : ''">
            {{ subjectLabel[row.subject_type] }}
          </el-tag>
          <span style="margin-left: 6px">{{ row.subject_type === 'all' ? '所有已认证用户 (*)' : row.subject_name }}</span>
        </template>
      </el-table-column>
      <el-table-column label="权限" width="120">
        <template #default="{ row }"><el-tag size="small" :type="accessType[row.access]">{{ accessLabel[row.access] }}</el-tag></template>
      </el-table-column>
      <el-table-column label="操作" width="140" v-if="isAdmin">
        <template #default="{ row }">
          <el-button link type="primary" @click="openAdd(row)">修改</el-button>
          <el-button link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="dlg" title="路径权限" width="480px">
      <el-form :model="form" label-width="80px">
        <el-form-item label="路径"><el-input v-model="form.path" placeholder="/ 或 /trunk/docs" :disabled="!!form.id" /></el-form-item>
        <el-form-item label="对象类型">
          <el-radio-group v-model="form.subject_type" :disabled="!!form.id">
            <el-radio value="user">账号</el-radio>
            <el-radio value="group">分组</el-radio>
            <el-radio value="all">所有人</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="对象" v-if="form.subject_type !== 'all'">
          <el-select v-model="form.subject_id" filterable style="width: 100%" :disabled="!!form.id">
            <el-option v-for="o in form.subject_type === 'user' ? accounts : groups" :key="o.id" :value="o.id" :label="o.username || o.name" />
          </el-select>
        </el-form-item>
        <el-form-item label="权限">
          <el-radio-group v-model="form.access">
            <el-radio value="rw">读写</el-radio>
            <el-radio value="r">只读</el-radio>
            <el-radio value="none">无权限</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dlg = false">取消</el-button>
        <el-button type="primary" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import http from '../../api'
import { isAdmin } from '../../store'

const props = defineProps({ repo: Object })
const list = ref([])
const loading = ref(false)
const accounts = ref([])
const groups = ref([])
const dlg = ref(false)
const form = reactive({})
const subjectLabel = { user: '账号', group: '分组', all: '全部' }
const accessLabel = { rw: '读写', r: '只读', none: '无权限' }
const accessType = { rw: 'success', r: '', none: 'danger' }

async function load() {
  loading.value = true
  try {
    list.value = await http.get(`/repos/${props.repo.id}/permissions`)
  } finally {
    loading.value = false
  }
}
async function openAdd(row) {
  if (!accounts.value.length) {
    ;[accounts.value, groups.value] = await Promise.all([http.get('/accounts'), http.get('/groups')])
  }
  Object.assign(form, row
    ? { id: row.id, path: row.path, subject_type: row.subject_type, subject_id: row.subject_id, access: row.access }
    : { id: 0, path: '/', subject_type: 'group', subject_id: null, access: 'rw' })
  dlg.value = true
}
async function save() {
  await http.post(`/repos/${props.repo.id}/permissions`, { ...form, subject_id: form.subject_type === 'all' ? 0 : form.subject_id })
  ElMessage.success('已保存，权限文件已同步')
  dlg.value = false
  load()
}
async function remove(row) {
  await ElMessageBox.confirm(`删除 ${row.path} 上 ${row.subject_name || '*'} 的权限？`, '确认', { type: 'warning' })
  await http.delete(`/repos/${props.repo.id}/permissions/${row.id}`)
  load()
}
onMounted(load)
</script>
