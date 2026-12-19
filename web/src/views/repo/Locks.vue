<template>
  <div>
    <div class="toolbar">
      <el-button icon="Refresh" @click="load">刷新</el-button>
      <span class="spacer" />
      <template v-if="isAdmin">
        <el-button :disabled="!selected.length" @click="unlock(selected, false)">解锁选中</el-button>
        <el-button type="danger" :disabled="!selected.length" @click="unlock(selected, true)">强制解锁选中</el-button>
        <el-button type="primary" icon="Lock" @click="openLock">加锁</el-button>
      </template>
    </div>
    <el-table :data="list" v-loading="loading" @selection-change="(s) => (selected = s.map((x) => x.path))">
      <el-table-column type="selection" width="40" v-if="isAdmin" />
      <el-table-column label="路径" prop="path" min-width="240" />
      <el-table-column label="锁定者" prop="owner" width="120" />
      <el-table-column label="锁定时间" prop="created" width="200" />
      <el-table-column label="过期时间" width="120"><template #default="{ row }">{{ row.expires || '永不' }}</template></el-table-column>
      <el-table-column label="备注" prop="comment" show-overflow-tooltip />
      <el-table-column label="操作" width="160" v-if="isAdmin">
        <template #default="{ row }">
          <el-button link type="primary" @click="unlock([row.path], false)">解锁</el-button>
          <el-button link type="danger" @click="unlock([row.path], true)">强制解锁</el-button>
        </template>
      </el-table-column>
    </el-table>
    <p class="muted">锁定、解锁操作均记录在审计日志（分类 lock）中。</p>

    <el-dialog v-model="dlg" title="加锁" width="460px">
      <el-form :model="form" label-width="80px">
        <el-form-item label="文件路径"><el-input v-model="form.path" placeholder="/trunk/design.psd" /></el-form-item>
        <el-form-item label="锁定者"><el-input v-model="form.owner" placeholder="SVN 用户名" /></el-form-item>
        <el-form-item label="备注"><el-input v-model="form.comment" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dlg = false">取消</el-button>
        <el-button type="primary" @click="lock">加锁</el-button>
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
const selected = ref([])
const dlg = ref(false)
const form = reactive({ path: '', owner: '', comment: '' })

async function load() {
  loading.value = true
  try {
    list.value = await http.get(`/repos/${props.repo.id}/locks`)
  } finally {
    loading.value = false
  }
}
function openLock() {
  Object.assign(form, { path: '', owner: '', comment: '' })
  dlg.value = true
}
async function lock() {
  await http.post(`/repos/${props.repo.id}/locks`, form)
  ElMessage.success('已加锁')
  dlg.value = false
  load()
}
async function unlock(paths, force) {
  if (force) await ElMessageBox.confirm('强制解锁会使锁持有者的锁令牌失效，确定继续？', '强制解锁', { type: 'warning' })
  await http.post(`/repos/${props.repo.id}/locks/unlock`, { paths, force })
  ElMessage.success('已解锁')
  load()
}
onMounted(load)
</script>
