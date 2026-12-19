<template>
  <div>
    <el-card shadow="never" class="page-card" header="定时备份">
      <el-form :model="task" inline>
        <el-form-item label="启用"><el-switch v-model="task.enabled" :disabled="!isAdmin" /></el-form-item>
        <el-form-item label="Cron">
          <el-input v-model="task.cron" style="width: 180px" :disabled="!isAdmin" placeholder="0 2 * * *" />
        </el-form-item>
        <el-form-item label="保留份数"><el-input-number v-model="task.keep" :min="1" :max="1000" :disabled="!isAdmin" /></el-form-item>
        <el-form-item v-if="isAdmin"><el-button type="primary" @click="saveTask">保存</el-button></el-form-item>
      </el-form>
      <div class="muted">
        格式：分 时 日 月 周，例如 <code>0 2 * * *</code> 每天 2:00，<code>0 3 * * 0</code> 每周日 3:00。
        <span v-if="nextRun">下次执行：{{ fmtTime(nextRun) }}</span>
        <span v-if="task.last_run_at">；上次执行：{{ fmtTime(task.last_run_at) }}</span>
      </div>
    </el-card>
    <div class="toolbar">
      <el-button icon="Refresh" @click="loadRecords">刷新</el-button>
      <span class="spacer" />
      <el-button v-if="isAdmin" type="primary" :loading="running" @click="runNow">立即备份</el-button>
    </div>
    <BackupTable :records="records" :show-repo="false" @changed="loadRecords" />
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import http, { fmtTime } from '../../api'
import { isAdmin } from '../../store'
import BackupTable from '../../components/BackupTable.vue'

const props = defineProps({ repo: Object })
const task = ref({ cron: '0 2 * * *', enabled: false, keep: 7 })
const nextRun = ref(null)
const records = ref([])
const running = ref(false)

async function loadTask() {
  const d = await http.get(`/repos/${props.repo.id}/backup-task`)
  task.value = d.task
  nextRun.value = d.next_run
}
async function loadRecords() {
  const d = await http.get('/backups', { params: { repo_id: props.repo.id, size: 100 } })
  records.value = d.list
}
async function saveTask() {
  await http.put(`/repos/${props.repo.id}/backup-task`, task.value)
  ElMessage.success('已保存')
  loadTask()
}
async function runNow() {
  running.value = true
  try {
    await http.post(`/repos/${props.repo.id}/backups`)
    ElMessage.success('备份完成')
  } finally {
    running.value = false
    loadRecords()
  }
}
onMounted(() => {
  loadTask()
  loadRecords()
})
</script>
